// Package elixir registers the Elixir front-end.
package elixir

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/elixir"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for elixir.
var Spec = &tsconv.Spec{
	Name:     "elixir",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
	Ops:      map[string]string{"<>": "+", "++": "+", "--": "-", "!==": "!=", "===": "=="},
}

func init() {
	core.Register(core.Language{
		Name:       "elixir",
		Aliases:    []string{"ex", "exs"},
		Extensions: []string{".ex", ".exs"},
		Shebangs:   []string{"elixir"},
		Parser:     Spec,
	})
}

func target(c *tsconv.Conv, n *tsconv.Node) string {
	if t := c.F(n, "target"); t != nil && t.Kind() == "identifier" {
		return c.Text(t)
	}
	return ""
}

func argNodes(c *tsconv.Conv, n *tsconv.Node) []*tsconv.Node {
	if a := c.KidOf(n, "arguments"); a != nil {
		return c.Kids(a)
	}
	return nil
}

// doParts returns the statements of the do block and of each else/rescue
// block. Keyword forms ("do: expr, else: expr") are supported too.
func doParts(c *tsconv.Conv, n *tsconv.Node) (do []*tsconv.Node, blocks map[string][]*tsconv.Node, ok bool) {
	blocks = map[string][]*tsconv.Node{}
	if db := c.KidOf(n, "do_block"); db != nil {
		for _, k := range c.Kids(db) {
			switch k.Kind() {
			case "else_block", "rescue_block", "catch_block", "after_block":
				blocks[strings.TrimSuffix(k.Kind(), "_block")] = c.Kids(k)
			default:
				do = append(do, k)
			}
		}
		return do, blocks, true
	}
	for _, a := range argNodes(c, n) {
		if a.Kind() == "keywords" {
			for _, p := range c.KidsOf(a, "pair") {
				key := strings.TrimSuffix(strings.TrimSpace(c.Text(c.F(p, "key"))), ":")
				v := c.F(p, "value")
				if key == "do" {
					do = []*tsconv.Node{v}
					ok = true
				} else {
					blocks[key] = []*tsconv.Node{v}
				}
			}
		}
	}
	return do, blocks, ok
}

func nonKeywordArgs(c *tsconv.Conv, n *tsconv.Node) []*tsconv.Node {
	var out []*tsconv.Node
	for _, a := range argNodes(c, n) {
		if a.Kind() != "keywords" {
			out = append(out, a)
		}
	}
	return out
}

func head(c *tsconv.Conv, h *tsconv.Node) (string, []string) {
	if h == nil {
		return "", nil
	}
	// def f(a, b) when guard
	if h.Kind() == "binary_operator" && c.Op(h) == "when" {
		h = c.F(h, "left")
	}
	if h.Kind() == "call" {
		name := c.Text(c.F(h, "target"))
		var ps []string
		for _, a := range argNodes(c, h) {
			ps = append(ps, c.PatternNames(a)...)
		}
		return name, ps
	}
	return c.Text(h), nil
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "call":
		switch target(c, n) {
		case "defmodule", "defprotocol", "defimpl", "defexception", "defstruct":
			args := nonKeywordArgs(c, n)
			cl := &core.Class{}
			if len(args) > 0 {
				cl.Name = c.Text(args[0])
			}
			do, _, _ := doParts(c, n)
			if target(c, n) == "defstruct" {
				return nil, true
			}
			// modules are namespaces: their functions are emitted at top
			// level, like in every other language
			return c.BodyOf(do), true
		case "def", "defp", "defmacro", "defmacrop", "defguard", "defdelegate":
			args := nonKeywordArgs(c, n)
			f := &core.Func{}
			if len(args) > 0 {
				f.Name, f.Params = head(c, args[0])
			}
			do, _, _ := doParts(c, n)
			f.Body = c.TailBody(do)
			return []core.Stmt{f}, true
		case "import", "alias", "require", "use":
			var out []core.Stmt
			for _, a := range nonKeywordArgs(c, n) {
				out = append(out, &core.Import{Name: c.Text(a)})
			}
			return out, true
		case "if", "unless":
			args := nonKeywordArgs(c, n)
			if len(args) == 0 {
				return nil, false
			}
			cond := c.Expr(args[0])
			if target(c, n) == "unless" {
				cond = &core.Unary{Op: "NOT", X: cond}
			}
			do, blocks, _ := doParts(c, n)
			res := &core.If{Branches: []core.Branch{{Cond: cond, Body: c.BodyOf(do)}}}
			res.Else = c.BodyOf(blocks["else"])
			return []core.Stmt{res}, true
		case "cond":
			do, _, _ := doParts(c, n)
			res := &core.If{}
			for _, sc := range do {
				if sc.Kind() != "stab_clause" {
					continue
				}
				cond := c.F(sc, "left")
				body := bodyOf(c, c.F(sc, "right"))
				ce := argsExpr(c, cond)
				if l, ok := ce.(*core.Lit); ok && l.Kind == core.LitBool && strings.EqualFold(l.Value, "true") {
					res.Else = body
					continue
				}
				res.Branches = append(res.Branches, core.Branch{Cond: ce, Body: body})
			}
			return []core.Stmt{res}, true
		case "case", "with", "receive":
			args := nonKeywordArgs(c, n)
			s := &core.Switch{}
			if len(args) > 0 {
				s.Subject = c.Expr(args[0])
			}
			do, _, _ := doParts(c, n)
			for _, sc := range do {
				if sc.Kind() != "stab_clause" {
					continue
				}
				pat := argsExpr(c, c.F(sc, "left"))
				body := bodyOf(c, c.F(sc, "right"))
				if id, ok := pat.(*core.Ident); ok && id.Name == "_" {
					s.HasDef = true
					s.Default = body
					continue
				}
				s.Cases = append(s.Cases, core.Case{Values: []core.Expr{pat}, Body: body})
			}
			return []core.Stmt{s}, true
		case "for":
			var vars []string
			var iter core.Expr
			var filters []core.Expr
			for _, a := range nonKeywordArgs(c, n) {
				if a.Kind() == "binary_operator" && c.Op(a) == "<-" {
					if iter == nil {
						vars = c.PatternNames(c.F(a, "left"))
						iter = c.Expr(c.F(a, "right"))
					}
					continue
				}
				filters = append(filters, c.Expr(a))
			}
			do, _, _ := doParts(c, n)
			body := c.BodyOf(do)
			for i := len(filters) - 1; i >= 0; i-- {
				body = []core.Stmt{&core.If{Branches: []core.Branch{{Cond: filters[i], Body: body}}}}
			}
			return []core.Stmt{&core.For{Vars: vars, Iter: iter, Body: body}}, true
		case "try":
			do, blocks, _ := doParts(c, n)
			t := &core.Try{Body: c.BodyOf(do)}
			for _, key := range []string{"rescue", "catch"} {
				for _, sc := range blocks[key] {
					v := ""
					if l := c.F(sc, "left"); l != nil {
						if ns := c.PatternNames(l); len(ns) > 0 {
							v = ns[0]
						}
					}
					t.Catches = append(t.Catches, core.Catch{Var: v, Body: bodyOf(c, c.F(sc, "right"))})
				}
			}
			if a, ok := blocks["after"]; ok {
				t.HasFinally = true
				t.Finally = c.BodyOf(a)
			}
			return []core.Stmt{t}, true
		case "raise", "throw", "exit":
			args := nonKeywordArgs(c, n)
			var x core.Expr
			if len(args) > 0 {
				x = c.Expr(args[0])
			}
			return []core.Stmt{&core.Throw{X: x}}, true
		case "@", "doc", "moduledoc", "spec", "type", "typep", "callback", "impl":
			return nil, true
		}
	case "unary_operator":
		if c.Op(n) == "@" {
			// module attributes: @name value
			ks := c.Kids(n)
			if len(ks) == 1 && ks[0].Kind() == "call" {
				name := c.Text(c.F(ks[0], "target"))
				switch name {
				case "doc", "moduledoc", "spec", "type", "typep", "callback", "impl", "behaviour", "derive":
					return nil, true
				}
				args := nonKeywordArgs(c, ks[0])
				var v core.Expr
				if len(args) > 0 {
					v = c.Expr(args[0])
				}
				return []core.Stmt{&core.VarInit{Names: []string{name}, Value: v}}, true
			}
		}
	case "binary_operator":
		if c.Op(n) == "=" {
			return []core.Stmt{&core.Assign{Targets: c.Targets(c.F(n, "left")), Value: c.Expr(c.F(n, "right"))}}, true
		}
	case "block":
		return c.BodyOf(c.Kids(n)), true
	}
	return nil, false
}

func bodyOf(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	if n == nil {
		return nil
	}
	if n.Kind() == "body" {
		return c.BodyOf(c.Kids(n))
	}
	return c.Stmt(n)
}

func argsExpr(c *tsconv.Conv, n *tsconv.Node) core.Expr {
	if n == nil {
		return nil
	}
	if n.Kind() == "arguments" {
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0])
		}
		return &core.List{Items: c.Exprs(ks)}
	}
	return c.Expr(n)
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "call":
		t := c.F(n, "target")
		hasArgs := c.KidOf(n, "arguments") != nil
		if t != nil && t.Kind() == "dot" && !hasArgs && !strings.HasSuffix(strings.TrimSpace(c.Text(n)), ")") {
			// row.active : map field access
			l, r := c.F(t, "left"), c.F(t, "right")
			if l != nil && l.Kind() != "alias" {
				return &core.Member{X: c.Expr(l), Field: c.Text(r)}, true
			}
		}
		var args []core.Expr
		for _, a := range argNodes(c, n) {
			if a.Kind() == "keywords" {
				for _, p := range c.KidsOf(a, "pair") {
					args = append(args, c.Expr(c.F(p, "value")))
				}
				continue
			}
			args = append(args, c.Expr(a))
		}
		if db := c.KidOf(n, "do_block"); db != nil {
			args = append(args, &core.Lambda{Body: c.BodyOf(c.Kids(db))})
		}
		return core.MakeCall(callee(c, t), args), true
	case "dot":
		return &core.Member{X: c.Expr(c.F(n, "left")), Field: c.Text(c.F(n, "right"))}, true
	case "alias":
		parts := strings.Split(c.Text(n), ".")
		var e core.Expr = core.Var(parts[0])
		for _, p := range parts[1:] {
			e = &core.Member{X: e, Field: p}
		}
		return e, true
	case "binary_operator":
		op := c.Op(n)
		l, r := c.F(n, "left"), c.F(n, "right")
		switch op {
		case "|>":
			re := c.Expr(r)
			if call, ok := re.(*core.Call); ok {
				call.Args = append([]core.Expr{c.Expr(l)}, call.Args...)
				return call, true
			}
			if id, ok := re.(*core.Ident); ok {
				return &core.Call{Name: []string{id.Name}, Args: []core.Expr{c.Expr(l)}}, true
			}
			return re, true
		case "=":
			return &core.Binary{Op: ":=", L: c.Expr(l), R: c.Expr(r)}, true
		case "when", "::", "\\\\":
			return c.Expr(l), true
		}
		if s, ok := c.Spec.Ops[op]; ok {
			op = s
		}
		return &core.Binary{Op: core.NormOp(op), L: c.Expr(l), R: c.Expr(r)}, true
	case "anonymous_function":
		l := &core.Lambda{}
		for _, sc := range c.KidsOf(n, "stab_clause") {
			if a := c.F(sc, "left"); a != nil {
				for _, x := range c.Kids(a) {
					l.Params = append(l.Params, c.PatternNames(x)...)
				}
			}
			if r := c.F(sc, "right"); r != nil {
				l.Body = c.TailBody(c.Kids(r))
			}
			break
		}
		return l, true
	case "string", "charlist", "sigil", "atom", "quoted_atom", "char":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "integer", "float":
		return core.Num(c.Text(n)), true
	case "boolean":
		return core.Bool(c.Text(n)), true
	case "nil":
		return core.Nil(), true
	case "map", "struct":
		m := &core.Map{}
		if mc := c.KidOf(n, "map_content"); mc != nil {
			for _, k := range c.Kids(mc) {
				if k.Kind() == "keywords" {
					for _, p := range c.KidsOf(k, "pair") {
						m.Pairs = append(m.Pairs, core.Pair{K: core.Var(strings.TrimSuffix(strings.TrimSpace(c.Text(c.F(p, "key"))), ":")), V: c.Expr(c.F(p, "value"))})
					}
				} else if k.Kind() == "binary_operator" {
					m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(c.F(k, "left")), V: c.Expr(c.F(k, "right"))})
				}
			}
		}
		return m, true
	case "list", "tuple", "keywords":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "unary_operator":
		op := c.Op(n)
		ks := c.Kids(n)
		if len(ks) == 1 {
			if op == "&" || op == "^" || op == "@" {
				return c.Expr(ks[0]), true
			}
			return &core.Unary{Op: core.NormOp(op), X: c.Expr(ks[0])}, true
		}
	case "access_call":
		return &core.Index{X: c.Expr(c.F(n, "target")), I: c.Expr(c.F(n, "key"))}, true
	case "block":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	}
	return nil, false
}

func callee(c *tsconv.Conv, t *tsconv.Node) core.Expr {
	if t == nil {
		return core.Var("call")
	}
	if t.Kind() == "dot" {
		return &core.Member{X: c.Expr(c.F(t, "left")), Field: c.Text(c.F(t, "right"))}
	}
	return c.Callee(t)
}
