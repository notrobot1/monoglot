// Package golang registers the Go front-end.
package golang

import (
	tsgo "github.com/tree-sitter/tree-sitter-go/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for Go.
var Spec = &tsconv.Spec{
	Name:     "go",
	Language: tsgo.Language,
	Wrappers: []tsconv.Wrapper{{Prefix: "package p\n", Suffix: ""}, {Prefix: "package p\nfunc " + tsconv.SnippetFunc + "() {\n", Suffix: "\n}\n"}},
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "go",
		Aliases:    []string{"golang"},
		Extensions: []string{".go"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "type_declaration":
		var out []core.Stmt
		for _, spec := range c.KidsOf(n, "type_spec", "type_alias") {
			name := c.Text(c.F(spec, "name"))
			t := c.F(spec, "type")
			cl := &core.Class{Name: name}
			if t != nil {
				switch t.Kind() {
				case "struct_type":
					for _, fl := range c.KidsOf(t, "field_declaration_list") {
						for _, f := range c.KidsOf(fl, "field_declaration") {
							names := c.FAll(f, "name")
							if len(names) == 0 {
								cl.Body = append(cl.Body, &core.Field{Name: tsconv.TypeName(c.Text(c.F(f, "type")))})
							}
							for _, nm := range names {
								cl.Body = append(cl.Body, &core.Field{Name: c.Text(nm)})
							}
						}
					}
				case "interface_type":
					for _, m := range c.KidsOf(t, "method_elem", "method_spec") {
						cl.Body = append(cl.Body, &core.Func{Name: c.Text(c.F(m, "name")), Params: c.Params(c.F(m, "parameters"))})
					}
				default:
					// type alias / named type: not a class
					continue
				}
			}
			out = append(out, cl)
		}
		return out, true
	case "var_declaration", "const_declaration":
		var out []core.Stmt
		var specs []*tsconv.Node
		for _, ch := range c.Kids(n) {
			if ch.Kind() == "var_spec" || ch.Kind() == "const_spec" {
				specs = append(specs, ch)
			} else if ch.Kind() == "var_spec_list" || ch.Kind() == "const_spec_list" {
				specs = append(specs, c.KidsOf(ch, "var_spec", "const_spec")...)
			}
		}
		for _, s := range specs {
			var names []string
			for _, nm := range c.FAll(s, "name") {
				names = append(names, c.Text(nm))
			}
			out = append(out, &core.VarInit{Names: names, Value: c.Values(c.F(s, "value"))})
		}
		return out, true
	case "for_statement":
		// for {}, for cond {}, for init; cond; post {}, for k, v := range x {}
		body := c.LoopBody(n)
		if rc := c.KidOf(n, "range_clause"); rc != nil {
			return []core.Stmt{&core.For{Vars: c.PatternNames(c.F(rc, "left")), Iter: c.Expr(c.F(rc, "right")), Body: body}}, true
		}
		if fc := c.KidOf(n, "for_clause"); fc != nil {
			return c.For(n), true
		}
		for _, ch := range c.Kids(n) {
			if ch.Kind() != "block" {
				return []core.Stmt{&core.While{Cond: c.Expr(ch), Body: body}}, true
			}
		}
		return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: body}}, true
	case "if_statement":
		// if init; cond {} -> init then IF
		if init := c.F(n, "initializer"); init != nil {
			pre := c.Stmt(init)
			return append(pre, c.If(n)), true
		}
	case "expression_switch_statement", "type_switch_statement", "select_statement":
		var pre []core.Stmt
		if init := c.F(n, "initializer"); init != nil {
			pre = c.Stmt(init)
		}
		s := &core.Switch{}
		if v := c.F(n, "value"); v != nil {
			s.Subject = c.Expr(v)
		}
		if n.Kind() == "type_switch_statement" {
			if v := c.F(n, "value"); v != nil {
				s.Subject = c.Expr(v)
			}
		}
		for _, cs := range c.Kids(n) {
			switch cs.Kind() {
			case "type_case":
				var vals []core.Expr
				var body []*tsconv.Node
				types := c.FAll(cs, "type")
				for _, x := range c.Kids(cs) {
					isType := false
					for _, t := range types {
						if t.Id() == x.Id() {
							isType = true
						}
					}
					if !isType {
						body = append(body, x)
					}
				}
				for _, t := range types {
					vals = append(vals, &core.Ident{Name: c.Text(t), Role: core.RoleType})
				}
				s.Cases = append(s.Cases, core.Case{Values: vals, Body: c.BodyOf(body)})
			case "expression_case", "communication_case":
				var vals []core.Expr
				var body []*tsconv.Node
				valNode := c.F(cs, "value", "type", "communication")
				for _, x := range c.Kids(cs) {
					if valNode != nil && x.StartByte() >= valNode.StartByte() && x.EndByte() <= valNode.EndByte() {
						continue
					}
					body = append(body, x)
				}
				if valNode != nil {
					if valNode.Kind() == "expression_list" {
						vals = c.Exprs(c.Kids(valNode))
					} else {
						vals = []core.Expr{c.Expr(valNode)}
					}
				}
				for _, t := range c.FAll(cs, "type")[min(1, len(c.FAll(cs, "type"))):] {
					vals = append(vals, &core.Ident{Name: c.Text(t), Role: core.RoleType})
				}
				s.Cases = append(s.Cases, core.Case{Values: vals, Body: c.BodyOf(body)})
			case "default_case":
				s.HasDef = true
				s.Default = c.BodyOf(c.Kids(cs))
			}
		}
		return append(pre, s), true
	case "method_declaration":
		f := c.Func(n)
		return []core.Stmt{f}, true
	case "send_statement":
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{"send"}, Args: []core.Expr{c.Expr(c.F(n, "channel")), c.Expr(c.F(n, "value"))}}}}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "composite_literal":
		t := c.F(n, "type")
		body := c.F(n, "body")
		var items []core.Expr
		var pairs []core.Pair
		keyed := false
		for _, el := range c.Kids(body) {
			if el.Kind() == "keyed_element" {
				keyed = true
				ks := c.Kids(el)
				if len(ks) == 2 {
					pairs = append(pairs, core.Pair{K: c.Expr(ks[0]), V: c.Expr(ks[1])})
				}
				continue
			}
			items = append(items, c.Expr(el))
		}
		if t != nil && (t.Kind() == "slice_type" || t.Kind() == "array_type" || t.Kind() == "implicit_length_array_type") {
			return &core.List{Items: items}, true
		}
		if t != nil && t.Kind() == "map_type" {
			return &core.Map{Pairs: pairs}, true
		}
		var args []core.Expr
		if keyed {
			for _, p := range pairs {
				args = append(args, p.V)
			}
		} else {
			args = items
		}
		return &core.Call{Name: []string{tsconv.TypeName(c.Text(t))}, Args: args, New: true}, true
	case "literal_element":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	case "unary_expression":
		op := c.Op(n)
		if op == "<-" {
			return &core.Call{Name: []string{"receive"}, Args: []core.Expr{c.Expr(c.F(n, "operand"))}}, true
		}
	case "slice_expression":
		var lo, hi core.Expr = core.Num("0"), &core.Opaque{}
		if x := c.F(n, "start"); x != nil {
			lo = c.Expr(x)
		}
		if x := c.F(n, "end"); x != nil {
			hi = c.Expr(x)
		} else {
			hi = core.Var("len")
		}
		return &core.Index{X: c.Expr(c.F(n, "operand")), I: &core.Binary{Op: "..", L: lo, R: hi}}, true
	case "receive_statement":
		return c.Expr(c.F(n, "right")), true
	case "send_statement":
		return &core.Call{Name: []string{"send"}, Args: []core.Expr{c.Expr(c.F(n, "channel")), c.Expr(c.F(n, "value"))}}, true
	case "iota":
		return core.Num("iota"), true
	}
	return nil, false
}
