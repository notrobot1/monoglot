// Package ocaml registers the OCaml front-end.
package ocaml

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-ocaml/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for ocaml.
var Spec = &tsconv.Spec{
	Name:     "ocaml",
	Language: grammar.LanguageOCaml,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr, Params: params},
}

func init() {
	core.Register(core.Language{
		Name:       "ocaml",
		Aliases:    []string{"ml"},
		Extensions: []string{".ml", ".mli"},
		Shebangs:   []string{"ocaml"},
		Parser:     Spec,
	})
}

func params(c *tsconv.Conv, n *tsconv.Node) ([]string, bool) {
	return nil, false
}

func paramNames(c *tsconv.Conv, n *tsconv.Node) []string {
	var out []string
	for _, p := range c.KidsOf(n, "parameter") {
		pat := c.F(p, "pattern")
		if pat == nil {
			if id := c.Find(p, "value_pattern", "label_name", "value_name"); id != nil {
				out = append(out, c.Text(id))
			}
			continue
		}
		if pat.Kind() == "unit" {
			continue
		}
		out = append(out, c.PatternNames(pat)...)
	}
	return out
}

func binding(c *tsconv.Conv, b *tsconv.Node, top bool) []core.Stmt {
	pat := c.F(b, "pattern")
	body := c.F(b, "body")
	ps := paramNames(c, b)
	if len(ps) > 0 || (body != nil && body.Kind() == "fun_expression" && top) {
		f := &core.Func{Name: c.Text(pat), Params: ps}
		if len(ps) == 0 && body.Kind() == "fun_expression" {
			f.Params = paramNames(c, body)
			body = c.F(body, "body")
		}
		f.Body = block(c, body, true)
		return []core.Stmt{f}
	}
	if pat != nil && (pat.Kind() == "unit" || c.Text(pat) == "_") {
		return block(c, body, false)
	}
	return []core.Stmt{&core.VarInit{Names: c.PatternNames(pat), Value: c.Expr(body)}}
}

// block converts an expression used as a sequence of statements; when tail
// is set the final value is returned.
func block(c *tsconv.Conv, n *tsconv.Node, tail bool) []core.Stmt {
	if n == nil {
		return nil
	}
	switch n.Kind() {
	case "let_expression":
		var out []core.Stmt
		if vd := c.KidOf(n, "value_definition"); vd != nil {
			for _, b := range c.KidsOf(vd, "let_binding") {
				out = append(out, binding(c, b, false)...)
			}
		}
		return append(out, block(c, c.F(n, "body"), tail)...)
	case "sequence_expression":
		ks := c.Kids(n)
		var out []core.Stmt
		for i, k := range ks {
			out = append(out, block(c, k, tail && i == len(ks)-1)...)
		}
		return out
	case "parenthesized_expression":
		if ks := c.Kids(n); len(ks) == 1 {
			return block(c, ks[0], tail)
		}
	case "if_expression":
		res := &core.If{}
		cond := c.Expr(c.F(n, "condition"))
		var then []core.Stmt
		if tc := c.KidOf(n, "then_clause"); tc != nil {
			then = block(c, c.F(tc, "expression"), tail)
		}
		res.Branches = []core.Branch{{Cond: cond, Body: then}}
		if ec := c.KidOf(n, "else_clause"); ec != nil {
			e := c.F(ec, "expression")
			if e != nil && e.Kind() == "if_expression" {
				sub := block(c, e, tail)
				if len(sub) == 1 {
					if si, ok := sub[0].(*core.If); ok {
						res.Branches = append(res.Branches, si.Branches...)
						res.Else = si.Else
						return []core.Stmt{res}
					}
				}
			}
			res.Else = block(c, e, tail)
		}
		return []core.Stmt{res}
	case "match_expression", "function_expression", "try_expression":
		s := &core.Switch{}
		if n.Kind() == "match_expression" {
			ks := c.Kids(n)
			if len(ks) > 0 && ks[0].Kind() != "match_case" {
				s.Subject = c.Expr(ks[0])
			}
		}
		for _, mc := range c.KidsOf(n, "match_case") {
			pat := c.F(mc, "pattern")
			body := block(c, c.F(mc, "body"), tail)
			if pat != nil && c.Text(pat) == "_" {
				s.HasDef = true
				s.Default = body
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: []core.Expr{c.Expr(pat)}, Body: body})
		}
		if n.Kind() == "try_expression" {
			t := &core.Try{Body: block(c, c.F(n, "body"), tail)}
			if len(c.Kids(n)) > 0 {
				t.Body = block(c, c.Kids(n)[0], tail)
			}
			t.Catches = []core.Catch{{Body: []core.Stmt{s}}}
			return []core.Stmt{t}
		}
		return []core.Stmt{s}
	case "unit":
		return nil
	case "for_expression":
		name := c.Text(c.F(n, "name"))
		from, to := c.Expr(c.F(n, "from")), c.Expr(c.F(n, "to"))
		var body []core.Stmt
		if dc := c.KidOf(n, "do_clause"); dc != nil {
			for _, k := range c.Kids(dc) {
				body = append(body, block(c, k, false)...)
			}
		}
		return []core.Stmt{&core.For{Vars: []string{name}, Iter: &core.Binary{Op: "..", L: from, R: to}, Body: body}}
	case "while_expression":
		var body []core.Stmt
		if dc := c.KidOf(n, "do_clause"); dc != nil {
			for _, k := range c.Kids(dc) {
				body = append(body, block(c, k, false)...)
			}
		}
		return []core.Stmt{&core.While{Cond: c.Expr(c.F(n, "condition")), Body: body}}
	case "infix_expression":
		op := c.Op(n)
		if op == ":=" || op == "<-" {
			return []core.Stmt{&core.Assign{Targets: []core.Expr{c.Expr(c.F(n, "left"))}, Value: c.Expr(c.F(n, "right"))}}
		}
	case "application_expression":
		if f := c.F(n, "function"); f != nil && (c.Text(f) == "raise" || c.Text(f) == "failwith" || c.Text(f) == "invalid_arg") {
			return []core.Stmt{&core.Throw{X: c.Expr(c.F(n, "argument"))}}
		}
	}
	e := c.Expr(n)
	if tail {
		return []core.Stmt{&core.Return{X: e}}
	}
	return core.ExprStmtOf(e)
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "value_definition":
		var out []core.Stmt
		for _, b := range c.KidsOf(n, "let_binding") {
			out = append(out, binding(c, b, true)...)
		}
		return out, true
	case "open_module", "include_module":
		return []core.Stmt{&core.Import{Name: c.Text(c.F(n, "module"))}}, true
	case "type_definition":
		var out []core.Stmt
		for _, tb := range c.KidsOf(n, "type_binding") {
			cl := &core.Class{Name: c.Text(c.F(tb, "name"))}
			body := c.F(tb, "body")
			if body == nil {
				continue
			}
			for _, fd := range c.KidsOf(body, "field_declaration", "constructor_declaration") {
				cl.Body = append(cl.Body, &core.Field{Name: c.FirstIdentText(fd)})
				if cl.Body[len(cl.Body)-1].(*core.Field).Name == "" {
					if k := c.Kids(fd); len(k) > 0 {
						cl.Body[len(cl.Body)-1] = &core.Field{Name: c.Text(k[0])}
					}
				}
			}
			out = append(out, cl)
		}
		return out, true
	case "module_definition":
		var out []core.Stmt
		for _, mb := range c.KidsOf(n, "module_binding") {
			if s := c.Find(mb, "structure"); s != nil {
				out = append(out, c.BodyOf(c.Kids(s))...)
			}
		}
		return out, true
	case "expression_item":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, block(c, k, false)...)
		}
		return out, true
	case "class_definition":
		var out []core.Stmt
		for _, b := range c.KidsOf(n, "class_binding") {
			cl := &core.Class{Name: c.Text(c.F(b, "name"))}
			if o := c.Find(b, "object_expression"); o != nil {
				for _, m := range c.Kids(o) {
					switch m.Kind() {
					case "method_definition":
						f := &core.Func{Name: c.Text(c.F(m, "name")), Params: paramNames(c, m), Body: block(c, c.F(m, "body"), true)}
						cl.Body = append(cl.Body, f)
					case "instance_variable_definition":
						cl.Body = append(cl.Body, &core.VarInit{Names: []string{c.Text(c.F(m, "name"))}, Value: c.Expr(c.F(m, "body"))})
					}
				}
			}
			out = append(out, cl)
		}
		return out, true
	case "comment", "attribute", "item_attribute", "floating_attribute", "external", "type_annotation", "module_type_definition", "exception_definition":
		return nil, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "value_path", "module_path", "constructor_path", "field_path":
		ks := c.Kids(n)
		var parts []string
		for _, k := range ks {
			if k.Kind() == "module_path" || k.Kind() == "extended_module_path" {
				parts = append(parts, strings.Split(c.Text(k), ".")...)
				continue
			}
			parts = append(parts, c.Text(k))
		}
		if len(parts) == 0 {
			parts = []string{c.Text(n)}
		}
		if len(parts) == 1 {
			switch parts[0] {
			case "true", "false":
				return core.Bool(parts[0]), true
			case "None", "[]":
				return core.Nil(), true
			}
		}
		var e core.Expr = core.Var(parts[0])
		for _, p := range parts[1:] {
			e = &core.Member{X: e, Field: p}
		}
		return e, true
	case "value_name", "value_pattern", "field_name":
		return core.Var(c.Text(n)), true
	case "application_expression":
		fn := c.F(n, "function")
		args := c.Exprs(c.FAll(n, "argument"))
		if c.Text(fn) == "ref" && len(args) == 1 {
			return args[0], true
		}
		var as []core.Expr
		for _, a := range args {
			if l, ok := a.(*core.Lit); ok && l.Kind == core.LitNil && l.Value == "unit" {
				continue
			}
			as = append(as, a)
		}
		return core.MakeCall(c.Callee(fn), as), true
	case "labeled_argument":
		if ks := c.Kids(n); len(ks) > 0 {
			return c.Expr(ks[len(ks)-1]), true
		}
	case "field_get_expression":
		return &core.Member{X: c.Expr(c.F(n, "record")), Field: c.Text(c.F(n, "field"))}, true
	case "prefix_expression":
		op := c.Op(n)
		x := c.Expr(c.F(n, "expression"))
		if op == "!" {
			return x, true // dereference
		}
		return &core.Unary{Op: core.NormOp(op), X: x}, true
	case "sign_expression":
		return &core.Unary{Op: c.Op(n), X: c.Expr(c.F(n, "expression"))}, true
	case "fun_expression":
		return &core.Lambda{Params: paramNames(c, n), Body: block(c, c.F(n, "body"), true)}, true
	case "if_expression":
		var a, b core.Expr
		if tc := c.KidOf(n, "then_clause"); tc != nil {
			a = c.Expr(c.F(tc, "expression"))
		}
		if ec := c.KidOf(n, "else_clause"); ec != nil {
			b = c.Expr(c.F(ec, "expression"))
		}
		return &core.Ternary{C: c.Expr(c.F(n, "condition")), A: a, B: b}, true
	case "let_expression", "sequence_expression", "match_expression":
		return &core.Lambda{Body: block(c, n, true)}, true
	case "unit":
		return &core.Lit{Kind: core.LitNil, Value: "unit"}, true
	case "list_expression", "array_expression", "tuple_expression", "cons_expression":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "record_expression":
		m := &core.Map{}
		for _, f := range c.KidsOf(n, "field_expression") {
			m.Pairs = append(m.Pairs, core.Pair{K: core.Var(c.Text(c.F(f, "name"))), V: c.Expr(c.F(f, "body"))})
		}
		return m, true
	case "string", "character", "quoted_string":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "number", "signed_number":
		return core.Num(c.Text(n)), true
	case "boolean":
		return core.Bool(c.Text(n)), true
	case "typed_expression", "coercion_expression":
		if ks := c.Kids(n); len(ks) > 0 {
			return c.Expr(ks[0]), true
		}
	}
	return nil, false
}
