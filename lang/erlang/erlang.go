// Package erlang registers the Erlang front-end.
package erlang

import (
	grammar "github.com/notrobot1/monoglot/internal/grammars/erlang"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for erlang.
var Spec = &tsconv.Spec{
	Name:     "erlang",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
	Ops:      map[string]string{"++": "+", "--": "-", "!": "SEND"},
}

func init() {
	core.Register(core.Language{
		Name:       "erlang",
		Aliases:    []string{"erl"},
		Extensions: []string{".erl", ".hrl", ".escript"},
		Filenames:  []string{"rebar.config"},
		Shebangs:   []string{"escript"},
		Parser:     Spec,
	})
}

func clauseBody(c *tsconv.Conv, n *tsconv.Node) []*tsconv.Node {
	if n == nil {
		return nil
	}
	return c.FAll(n, "exprs")
}

func argNames(c *tsconv.Conv, args *tsconv.Node) []string {
	var out []string
	for _, a := range c.FAll(args, "args") {
		out = append(out, c.PatternNames(a)...)
	}
	return out
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "fun_decl":
		var out []core.Stmt
		for _, cl := range c.FAll(n, "clause") {
			f := &core.Func{Name: c.Text(c.F(cl, "name")), Params: argNames(c, c.F(cl, "args"))}
			body := clauseBody(c, c.F(cl, "body"))
			if g := c.F(cl, "guard"); g != nil {
				f.Body = []core.Stmt{&core.If{Branches: []core.Branch{{Cond: c.Expr(g), Body: c.TailBody(body)}}}}
			} else {
				f.Body = c.TailBody(body)
			}
			out = append(out, f)
		}
		return out, true
	case "module_attribute", "export_attribute", "behaviour_attribute", "spec", "type_alias", "opaque", "callback", "wild_attribute", "export_type_attribute", "file_attribute", "pp_define", "pp_include", "pp_include_lib", "deprecated_attribute", "compile_options_attribute", "optional_callbacks_attribute":
		if n.Kind() == "pp_include" || n.Kind() == "pp_include_lib" {
			return []core.Stmt{&core.Import{Name: tsconv.Unquote(c.Text(c.F(n, "file")))}}, true
		}
		return nil, true
	case "import_attribute":
		return []core.Stmt{&core.Import{Name: c.Text(c.F(n, "module"))}}, true
	case "record_decl":
		cl := &core.Class{Name: c.Text(c.F(n, "name"))}
		for _, f := range c.FAll(n, "fields") {
			cl.Body = append(cl.Body, &core.Field{Name: c.Text(c.F(f, "name"))})
		}
		return []core.Stmt{cl}, true
	case "match_expr":
		return []core.Stmt{&core.Assign{Targets: []core.Expr{c.Expr(c.F(n, "lhs"))}, Value: c.Expr(c.F(n, "rhs"))}}, true
	case "case_expr", "receive_expr":
		s := &core.Switch{Subject: c.Expr(c.F(n, "expr"))}
		for _, cr := range c.FAll(n, "clauses") {
			pat := c.F(cr, "pat")
			body := c.BodyOf(clauseBody(c, c.F(cr, "body")))
			if pat != nil && c.Text(pat) == "_" {
				s.HasDef = true
				s.Default = body
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: []core.Expr{c.Expr(pat)}, Body: body})
		}
		return []core.Stmt{s}, true
	case "if_expr":
		res := &core.If{}
		for _, cl := range c.FAll(n, "clauses") {
			g := c.F(cl, "guard")
			body := c.BodyOf(clauseBody(c, c.F(cl, "body")))
			if g != nil && c.Text(g) == "true" {
				res.Else = body
				continue
			}
			res.Branches = append(res.Branches, core.Branch{Cond: c.Expr(g), Body: body})
		}
		return []core.Stmt{res}, true
	case "try_expr":
		t := &core.Try{Body: c.BodyOf(c.FAll(n, "exprs"))}
		for _, cl := range c.FAll(n, "catch_clauses") {
			t.Catches = append(t.Catches, core.Catch{Body: c.BodyOf(clauseBody(c, c.F(cl, "body")))})
		}
		if a := c.F(n, "after"); a != nil {
			t.HasFinally = true
			t.Finally = c.BodyOf(c.Kids(a))
		}
		return []core.Stmt{t}, true
	case "block_expr":
		return c.BodyOf(c.FAll(n, "exprs")), true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "var":
		return core.Var(c.Text(n)), true
	case "atom":
		switch c.Text(n) {
		case "true", "false":
			return core.Bool(c.Text(n)), true
		case "undefined", "nil":
			return core.Nil(), true
		}
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "string", "char":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "integer", "float":
		return core.Num(c.Text(n)), true
	case "remote":
		mod := c.Text(c.F(n, "module"))
		fn := c.F(n, "fun")
		if fn != nil && fn.Kind() == "call" {
			return &core.Call{Name: []string{mod, c.Text(c.F(fn, "expr"))}, Args: args(c, c.F(fn, "args"))}, true
		}
		return core.Var(mod + c.Text(fn)), true
	case "call":
		e := c.F(n, "expr")
		return core.MakeCall(c.Callee(e), args(c, c.F(n, "args"))), true
	case "match_expr":
		return &core.Binary{Op: ":=", L: c.Expr(c.F(n, "lhs")), R: c.Expr(c.F(n, "rhs"))}, true
	case "record_field_expr":
		return &core.Member{X: c.Expr(c.F(n, "expr")), Field: c.Text(c.F(c.F(n, "field"), "name"))}, true
	case "record_expr", "record_update_expr":
		var as []core.Expr
		for _, f := range c.FAll(n, "fields") {
			as = append(as, c.Expr(c.F(f, "expr")))
		}
		return &core.Call{Name: []string{c.Text(c.F(c.F(n, "name"), "name"))}, Args: as, New: true}, true
	case "anonymous_fun":
		l := &core.Lambda{}
		for _, cl := range c.FAll(n, "clauses") {
			l.Params = argNames(c, c.F(cl, "args"))
			l.Body = c.TailBody(clauseBody(c, c.F(cl, "body")))
			break
		}
		return l, true
	case "binary_op_expr":
		op := c.Op(n)
		if s, ok := c.Spec.Ops[op]; ok {
			op = s
		}
		return &core.Binary{Op: core.NormOp(op), L: c.Expr(c.F(n, "lhs")), R: c.Expr(c.F(n, "rhs"))}, true
	case "unary_op_expr":
		return &core.Unary{Op: core.NormOp(c.Op(n)), X: c.Expr(c.F(n, "operand"))}, true
	case "list", "tuple", "list_comprehension", "binary":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "map_expr":
		m := &core.Map{}
		for _, f := range c.Kids(n) {
			ks := c.Kids(f)
			if len(ks) == 2 {
				m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(ks[0]), V: c.Expr(ks[1])})
			}
		}
		return m, true
	case "paren_expr", "block_expr":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	}
	return nil, false
}

func args(c *tsconv.Conv, n *tsconv.Node) []core.Expr {
	if n == nil {
		return nil
	}
	return c.Exprs(c.FAll(n, "args"))
}
