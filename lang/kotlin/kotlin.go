// Package kotlin registers the kotlin front-end.
package kotlin

import (
	"strings"

	grammar "github.com/tree-sitter-grammars/tree-sitter-kotlin/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for kotlin.
var Spec = &tsconv.Spec{
	Name:     "kotlin",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "fun "+tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  false,
}

func init() {
	core.Register(core.Language{
		Name:       "kotlin",
		Aliases:    []string{"kt", "kts"},
		Extensions: []string{".kt", ".kts"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "property_declaration":
		var names []string
		var val core.Expr
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "variable_declaration", "multi_variable_declaration":
				names = append(names, c.PatternNames(k)...)
			case "modifiers", "user_type", "nullable_type", "type_constraints", "getter", "setter", "property_delegate", "type_parameters":
			default:
				val = c.Expr(k)
			}
		}
		return []core.Stmt{&core.VarInit{Names: names, Value: val}}, true
	case "if_expression":
		return []core.Stmt{ifStmt(c, n)}, true
	case "identifier":
		switch c.Text(n) {
		case "continue":
			return []core.Stmt{&core.Continue{}}, true
		case "break":
			return []core.Stmt{&core.Break{}}, true
		}
	case "jump_expression":
		t := strings.TrimSpace(c.Text(n))
		switch {
		case strings.HasPrefix(t, "continue"):
			return []core.Stmt{&core.Continue{}}, true
		case strings.HasPrefix(t, "break"):
			return []core.Stmt{&core.Break{}}, true
		case strings.HasPrefix(t, "throw"):
			return []core.Stmt{&core.Throw{X: c.ValueOfKids(n)}}, true
		case strings.HasPrefix(t, "return"):
			return []core.Stmt{&core.Return{X: c.ValueOfKids(n)}}, true
		}
	case "for_statement":
		var vars []string
		var iter core.Expr
		var body []core.Stmt
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "variable_declaration", "multi_variable_declaration":
				vars = c.PatternNames(k)
			case "block", "control_structure_body":
				body = c.Body(k)
			default:
				if iter == nil {
					iter = c.Expr(k)
				} else {
					body = append(body, c.Stmt(k)...)
				}
			}
		}
		return []core.Stmt{&core.For{Vars: vars, Iter: iter, Body: body}}, true
	case "class_declaration", "object_declaration":
		cl := &core.Class{Name: c.Text(c.F(n, "name"))}
		if cl.Name == "" {
			cl.Name = c.FirstIdentText(n)
		}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "primary_constructor":
				for _, p := range c.Find2Params(k) {
					cl.Body = append(cl.Body, &core.Field{Name: p})
				}
			case "class_body", "enum_class_body":
				cl.Body = append(cl.Body, c.ClassBody(k)...)
			}
		}
		return []core.Stmt{cl}, true
	case "when_expression":
		return []core.Stmt{when(c, n)}, true
	case "package_header":
		return nil, true
	case "function_declaration":
		f := &core.Func{Name: c.Text(c.F(n, "name"))}
		if f.Name == "" {
			f.Name = c.FirstIdentText(n)
		}
		if ps := c.KidOf(n, "function_value_parameters"); ps != nil {
			f.Params = c.Params(ps)
		}
		if b := c.KidOf(n, "function_body"); b != nil {
			if strings.HasPrefix(strings.TrimSpace(c.Text(b)), "=") {
				ks := c.Kids(b)
				if len(ks) > 0 {
					sts := c.Stmt(ks[0])
					if len(sts) == 1 {
						switch sts[0].(type) {
						case *core.Switch, *core.If:
							f.Body = core.Tailify(sts)
						}
					}
					if f.Body == nil {
						f.Body = []core.Stmt{&core.Return{X: c.Expr(ks[0])}}
					}
				}
			} else {
				f.Body = c.Body(b)
			}
		}
		return []core.Stmt{f}, true
	}
	return nil, false
}

func ifStmt(c *tsconv.Conv, n *tsconv.Node) *core.If {
	res := &core.If{Branches: []core.Branch{{Cond: c.Cond(c.F(n, "condition"))}}}
	var parts []*tsconv.Node
	cond := c.F(n, "condition")
	for _, k := range c.Kids(n) {
		if cond != nil && k.Id() == cond.Id() {
			continue
		}
		parts = append(parts, k)
	}
	if len(parts) > 0 {
		res.Branches[0].Body = c.Body(parts[0])
	}
	if len(parts) > 1 {
		e := parts[1]
		if e.Kind() == "if_expression" {
			sub := ifStmt(c, e)
			res.Branches = append(res.Branches, sub.Branches...)
			res.Else = sub.Else
		} else {
			res.Else = c.Body(e)
		}
	}
	return res
}

func when(c *tsconv.Conv, n *tsconv.Node) core.Stmt {
	s := &core.Switch{}
	if sub := c.KidOf(n, "when_subject"); sub != nil {
		s.Subject = c.ValueOfKids(sub)
	}
	for _, e := range c.KidsOf(n, "when_entry") {
		var vals []core.Expr
		var body []core.Stmt
		def := strings.HasPrefix(strings.TrimSpace(c.Text(e)), "else")
		conds := c.FAll(e, "condition")
		for _, k := range c.Kids(e) {
			isCond := false
			for _, cn := range conds {
				if cn.Id() == k.Id() {
					isCond = true
				}
			}
			if k.Kind() == "when_condition" || isCond {
				if k.Kind() == "when_condition" {
					vals = append(vals, c.ValueOfKids(k))
				} else {
					vals = append(vals, c.Expr(k))
				}
				continue
			}
			sts := c.Body(k)
			if len(sts) == 0 {
				sts = core.ExprStmtOf(c.Expr(k))
				if len(sts) == 0 {
					sts = []core.Stmt{&core.ExprStmt{X: c.Expr(k)}}
				}
			}
			body = append(body, sts...)
		}
		if def {
			s.HasDef = true
			s.Default = body
		} else {
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: body})
		}
	}
	if s.Subject == nil {
		// when { c1 -> a; else -> b }  ==  if / elif / else
		res := &core.If{Else: s.Default}
		for _, cs := range s.Cases {
			var cond core.Expr
			if len(cs.Values) > 0 {
				cond = cs.Values[0]
			}
			res.Branches = append(res.Branches, core.Branch{Cond: cond, Body: cs.Body})
		}
		if len(res.Branches) > 0 {
			return res
		}
	}
	return s
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "navigation_expression":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Member{X: c.Expr(ks[0]), Field: strings.TrimLeft(c.Text(ks[1]), ".?")}, true
		}
	case "call_expression":
		ks := c.Kids(n)
		if len(ks) == 0 {
			return nil, false
		}
		var args []core.Expr
		for _, k := range ks[1:] {
			switch k.Kind() {
			case "value_arguments":
				for _, a := range c.Kids(k) {
					args = append(args, c.ValueOfKids(a))
				}
			case "annotated_lambda", "lambda_literal":
				args = append(args, c.Expr(k))
			case "call_suffix":
				for _, x := range c.Kids(k) {
					if x.Kind() == "value_arguments" {
						for _, a := range c.Kids(x) {
							args = append(args, c.ValueOfKids(a))
						}
					} else if x.Kind() == "annotated_lambda" || x.Kind() == "lambda_literal" {
						args = append(args, c.Expr(x))
					}
				}
			}
		}
		if ks[0].Kind() == "call_expression" && len(args) > 0 {
			if inner, ok := c.Expr(ks[0]).(*core.Call); ok {
				inner.Args = append(inner.Args, args...)
				return inner, true
			}
		}
		return core.MakeCall(c.Callee(ks[0]), args), true
	case "annotated_lambda":
		if l := c.KidOf(n, "lambda_literal"); l != nil {
			return c.Expr(l), true
		}
	case "lambda_literal":
		l := &core.Lambda{}
		var stmts []*tsconv.Node
		for _, k := range c.Kids(n) {
			if k.Kind() == "lambda_parameters" {
				for _, p := range c.Kids(k) {
					l.Params = append(l.Params, c.PatternNames(p)...)
				}
				continue
			}
			stmts = append(stmts, k)
		}
		if len(l.Params) == 0 && strings.Contains(c.Text(n), "it") {
			l.Params = []string{"it"}
		}
		if len(stmts) == 1 && stmts[0].Kind() == "statements" {
			stmts = c.Kids(stmts[0])
		}
		l.Body = c.TailBody(stmts)
		return l, true
	case "string_literal", "character_literal", "multiline_string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "if_expression":
		return c.Ternary(n), true
	case "when_expression":
		return &core.Lambda{Body: core.Tailify([]core.Stmt{when(c, n)})}, true
	case "this_expression", "super_expression":
		return &core.Self{}, true
	case "elvis_expression":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Binary{Op: "??", L: c.Expr(ks[0]), R: c.Expr(ks[1])}, true
		}
	case "range_expression":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Binary{Op: "..", L: c.Expr(ks[0]), R: c.Expr(ks[1])}, true
		}
	}
	return nil, false
}
