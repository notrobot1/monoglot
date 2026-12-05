// Package ruby registers the ruby front-end.
package ruby

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-ruby/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for ruby.
var Spec = &tsconv.Spec{
	Name:     "ruby",
	Language: grammar.Language,
	Wrappers: nil,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "ruby",
		Aliases:    []string{"rb"},
		Extensions: []string{".rb", ".rake", ".gemspec", ".ru"},
		Filenames:  []string{"Gemfile", "Rakefile", "Podfile"},
		Shebangs:   []string{"ruby"},
		Parser:     Spec,
	})
}

func bodyNodes(c *tsconv.Conv, n *tsconv.Node) []*tsconv.Node {
	if n == nil {
		return nil
	}
	switch n.Kind() {
	case "body_statement", "then", "else", "do", "begin_block", "block_body":
		return c.Kids(n)
	}
	return []*tsconv.Node{n}
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "method", "singleton_method":
		f := &core.Func{Name: c.Text(c.F(n, "name")), Params: c.Params(c.F(n, "parameters"))}
		f.Body = c.TailBody(bodyNodes(c, c.F(n, "body")))
		return []core.Stmt{f}, true
	case "class", "singleton_class":
		cl := &core.Class{Name: c.Text(c.F(n, "name"))}
		if b := c.F(n, "body"); b != nil {
			cl.Body = c.ClassBody(b)
		}
		return []core.Stmt{cl}, true
	case "module":
		return c.Body(c.F(n, "body")), true
	case "body_statement", "then", "do", "else", "begin_block":
		return c.BodyOf(c.Kids(n)), true
	case "call":
		name := c.Text(c.F(n, "method"))
		if c.F(n, "receiver") == nil {
			args := c.Args(c.F(n, "arguments"))
			switch name {
			case "require", "require_relative", "load", "include", "extend", "using":
				var out []core.Stmt
				for _, a := range args {
					out = append(out, &core.Import{Name: litOrName(a)})
				}
				return out, true
			case "attr_reader", "attr_accessor", "attr_writer":
				var out []core.Stmt
				for _, a := range args {
					out = append(out, &core.Field{Name: strings.TrimPrefix(litOrName(a), ":")})
				}
				return out, true
			case "raise", "fail":
				var x core.Expr
				if len(args) > 0 {
					x = args[0]
				}
				return []core.Stmt{&core.Throw{X: x}}, true
			}
		}
	case "for":
		var it core.Expr
		if v := c.F(n, "value"); v != nil {
			it = c.ValueOfKids(v)
		}
		return []core.Stmt{&core.For{Vars: c.PatternNames(c.F(n, "pattern")), Iter: it, Body: c.Body(c.F(n, "body"))}}, true
	case "unless", "unless_modifier":
		cond := &core.Unary{Op: "NOT", X: c.Expr(c.F(n, "condition"))}
		var body []core.Stmt
		if n.Kind() == "unless_modifier" {
			body = c.Stmt(c.F(n, "body"))
		} else {
			body = c.Body(c.F(n, "consequence"))
		}
		res := &core.If{Branches: []core.Branch{{Cond: cond, Body: body}}}
		if a := c.F(n, "alternative"); a != nil {
			res.Else = c.Body(a)
		}
		return []core.Stmt{res}, true
	case "if_modifier":
		return []core.Stmt{&core.If{Branches: []core.Branch{{Cond: c.Expr(c.F(n, "condition")), Body: c.Stmt(c.F(n, "body"))}}}}, true
	case "while_modifier", "until_modifier":
		cond := c.Expr(c.F(n, "condition"))
		if n.Kind() == "until_modifier" {
			cond = &core.Unary{Op: "NOT", X: cond}
		}
		return []core.Stmt{&core.While{Cond: cond, Body: c.Stmt(c.F(n, "body"))}}, true
	case "until":
		return []core.Stmt{&core.While{Cond: &core.Unary{Op: "NOT", X: c.Expr(c.F(n, "condition"))}, Body: c.Body(c.F(n, "body"))}}, true
	case "next", "redo":
		return []core.Stmt{&core.Continue{}}, true
	case "break":
		return []core.Stmt{&core.Break{}}, true
	case "return":
		return []core.Stmt{&core.Return{X: c.ValueOfKids(n)}}, true
	case "case":
		s := &core.Switch{Subject: c.Expr(c.F(n, "value"))}
		for _, w := range c.KidsOf(n, "when") {
			var vals []core.Expr
			for _, p := range c.FAll(w, "pattern") {
				vals = append(vals, c.Expr(p))
			}
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: c.Body(c.F(w, "body"))})
		}
		if e := c.KidOf(n, "else"); e != nil {
			s.HasDef = true
			s.Default = c.Body(e)
		}
		return []core.Stmt{s}, true
	case "begin":
		t := &core.Try{}
		var body []*tsconv.Node
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "rescue":
				v := ""
				if ev := c.KidOf(k, "exception_variable"); ev != nil {
					v = c.FirstIdentText(ev)
				}
				t.Catches = append(t.Catches, core.Catch{Var: v, Body: c.Body(c.F(k, "body"))})
			case "ensure":
				t.HasFinally = true
				t.Finally = c.BodyOf(c.Kids(k))
			case "else":
			default:
				body = append(body, k)
			}
		}
		t.Body = c.BodyOf(body)
		if len(t.Catches) == 0 && !t.HasFinally {
			return t.Body, true
		}
		return []core.Stmt{t}, true
	}
	return nil, false
}

func litOrName(e core.Expr) string {
	switch x := e.(type) {
	case *core.Lit:
		return x.Value
	case *core.Ident:
		return x.Name
	}
	return core.IdentName(e)
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "call":
		recv := c.F(n, "receiver")
		name := c.Text(c.F(n, "method"))
		argsN := c.F(n, "arguments")
		block := c.F(n, "block")
		if recv != nil && argsN == nil && block == nil {
			// obj.attr: attribute reader
			if name == "new" {
				return &core.Call{Name: []string{tsconv.TypeName(c.Text(recv))}, New: true}, true
			}
			return &core.Member{X: c.Expr(recv), Field: name}, true
		}
		args := c.Args(argsN)
		if block != nil {
			args = append(args, c.Expr(block))
		}
		if recv != nil && name == "new" {
			return &core.Call{Name: []string{tsconv.TypeName(c.Text(recv))}, Args: args, New: true}, true
		}
		var callee core.Expr = core.Var(name)
		if recv != nil {
			callee = &core.Member{X: c.Expr(recv), Field: name}
		}
		return core.MakeCall(callee, args), true
	case "do_block", "block":
		l := &core.Lambda{}
		if p := c.KidOf(n, "block_parameters"); p != nil {
			l.Params = c.Params(p)
		}
		var nodes []*tsconv.Node
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "block_parameters":
			case "body_statement", "block_body":
				nodes = append(nodes, c.Kids(k)...)
			default:
				nodes = append(nodes, k)
			}
		}
		l.Body = c.TailBody(nodes)
		return l, true
	case "lambda":
		l := &core.Lambda{}
		if p := c.F(n, "parameters"); p != nil {
			l.Params = c.Params(p)
		}
		if b := c.F(n, "body"); b != nil {
			if lb, ok := c.Expr(b).(*core.Lambda); ok {
				l.Body = lb.Body
			}
		}
		return l, true
	case "string", "simple_symbol", "delimited_symbol", "hash_key_symbol", "heredoc_body", "character", "regex":
		return core.Str(strings.TrimPrefix(tsconv.Unquote(c.Text(n)), ":")), true
	case "integer", "float", "rational", "complex":
		return core.Num(c.Text(n)), true
	case "identifier", "instance_variable", "class_variable", "global_variable", "constant":
		return c.Ident(c.Text(n)), true
	case "scope_resolution":
		return &core.Member{X: c.Expr(c.F(n, "scope")), Field: c.Text(c.F(n, "name"))}, true
	case "element_reference":
		ks := c.Kids(n)
		if len(ks) >= 2 {
			return &core.Index{X: c.Expr(ks[0]), I: c.Expr(ks[1])}, true
		}
	case "conditional":
		return &core.Ternary{C: c.Expr(c.F(n, "condition")), A: c.Expr(c.F(n, "consequence")), B: c.Expr(c.F(n, "alternative"))}, true
	case "range":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Binary{Op: "..", L: c.Expr(ks[0]), R: c.Expr(ks[1])}, true
		}
	case "self":
		return &core.Self{}, true
	}
	return nil, false
}
