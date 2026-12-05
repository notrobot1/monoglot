// Package powershell registers the powershell front-end.
package powershell

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/powershell"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for powershell.
var Spec = &tsconv.Spec{
	Name:     "powershell",
	Language: grammar.Language,
	Wrappers: []tsconv.Wrapper{{Prefix: "class " + tsconv.SnippetClass + " {\n", Suffix: "\n}\n"}},
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "powershell",
		Aliases:    []string{"ps", "pwsh", "ps1"},
		Extensions: []string{".ps1", ".psm1", ".psd1"},
		Filenames:  nil,
		Shebangs:   []string{"pwsh", "powershell"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "statement_list", "script_block_body", "statement_block", "script_block", "named_block_list", "named_block":
		return c.BodyOf(c.Kids(n)), true
	case "param_block", "attribute_list", "class_attribute":
		return nil, true
	case "function_statement":
		f := &core.Func{Name: c.Text(c.KidOf(n, "function_name"))}
		for _, sp := range findAll(c, n, "script_parameter") {
			if v := c.KidOf(sp, "variable"); v != nil {
				f.Params = append(f.Params, c.Ident(c.Text(v)).(*core.Ident).Name)
			}
		}
		if b := c.KidOf(n, "script_block"); b != nil {
			f.Body = c.Body(b)
		}
		return []core.Stmt{f}, true
	case "pipeline":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Stmt(ks[0]), true
		}
		return tsconv.ExprStmt(c.Expr(n)), true
	case "command":
		name := c.Text(c.F(n, "command_name"))
		args := cmdArgs(c, n)
		switch strings.ToLower(name) {
		case "import-module", "using", ".", "add-type", "using-module":
			var out []core.Stmt
			for _, a := range args {
				out = append(out, &core.Import{Name: litOrName(a)})
			}
			return out, true
		case "throw":
			var x core.Expr
			if len(args) > 0 {
				x = args[0]
			}
			return []core.Stmt{&core.Throw{X: x}}, true
		}
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{name}, Args: args}}}, true
	case "assignment_expression":
		left := c.KidOf(n, "left_assignment_expression")
		op := strings.TrimSpace(c.Text(c.KidOf(n, "assignement_operator", "assignment_operator")))
		return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(left)}, op, c.Expr(c.F(n, "value")))}, true
	case "foreach_statement":
		v := c.KidOf(n, "variable")
		it := c.KidOf(n, "pipeline")
		return []core.Stmt{&core.For{Vars: []string{c.Ident(c.Text(v)).(*core.Ident).Name}, Iter: c.Expr(it), Body: c.Body(c.KidOf(n, "statement_block"))}}, true
	case "if_statement":
		res := &core.If{Branches: []core.Branch{{Cond: c.Expr(c.F(n, "condition")), Body: c.Body(c.KidOf(n, "statement_block"))}}}
		for _, ei := range findAll(c, n, "elseif_clause") {
			res.Branches = append(res.Branches, core.Branch{Cond: c.Expr(c.F(ei, "condition")), Body: c.Body(c.KidOf(ei, "statement_block"))})
		}
		if el := c.KidOf(n, "else_clause"); el != nil {
			res.Else = c.Body(c.KidOf(el, "statement_block"))
		}
		return []core.Stmt{res}, true
	case "while_statement":
		return []core.Stmt{&core.While{Cond: c.Expr(c.F(n, "condition")), Body: c.Body(c.KidOf(n, "statement_block"))}}, true
	case "do_statement":
		return []core.Stmt{&core.While{Cond: c.Expr(c.F(n, "condition")), Body: c.Body(c.KidOf(n, "statement_block")), Do: true}}, true
	case "for_statement":
		var out []core.Stmt
		if i := c.F(n, "for_initializer"); i != nil {
			out = append(out, c.Stmt(i)...)
		}
		var cond core.Expr = core.Bool("true")
		if cd := c.F(n, "for_condition"); cd != nil {
			cond = c.Expr(cd)
		}
		body := c.Body(c.KidOf(n, "statement_block"))
		if it := c.F(n, "for_iterator"); it != nil {
			body = append(body, c.Stmt(it)...)
		}
		return append(out, &core.While{Cond: cond, Body: body}), true
	case "for_initializer", "for_iterator", "for_condition":
		return c.BodyOf(c.Kids(n)), true
	case "flow_control_statement":
		t := strings.ToLower(strings.TrimSpace(c.Text(n)))
		var x core.Expr
		if p := c.KidOf(n, "pipeline"); p != nil {
			x = c.Expr(p)
		}
		switch {
		case strings.HasPrefix(t, "return"), strings.HasPrefix(t, "exit"):
			return []core.Stmt{&core.Return{X: x}}, true
		case strings.HasPrefix(t, "continue"):
			return []core.Stmt{&core.Continue{}}, true
		case strings.HasPrefix(t, "break"):
			return []core.Stmt{&core.Break{}}, true
		case strings.HasPrefix(t, "throw"):
			return []core.Stmt{&core.Throw{X: x}}, true
		}
	case "switch_statement":
		s := &core.Switch{}
		if cond := c.KidOf(n, "switch_condition"); cond != nil {
			s.Subject = c.Expr(cond)
		}
		for _, cl := range findAll(c, n, "switch_clause") {
			cond := c.KidOf(cl, "switch_clause_condition")
			body := c.Body(c.KidOf(cl, "statement_block"))
			if cond != nil && strings.EqualFold(strings.TrimSpace(c.Text(cond)), "default") {
				s.HasDef = true
				s.Default = body
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: []core.Expr{c.Expr(cond)}, Body: body})
		}
		return []core.Stmt{s}, true
	case "try_statement":
		t := &core.Try{Body: c.Body(c.KidOf(n, "statement_block"))}
		for _, cc := range findAll(c, n, "catch_clause") {
			t.Catches = append(t.Catches, core.Catch{Body: c.Body(c.KidOf(cc, "statement_block"))})
		}
		if f := c.KidOf(n, "finally_clause"); f != nil {
			t.HasFinally = true
			t.Finally = c.Body(c.KidOf(f, "statement_block"))
		}
		return []core.Stmt{t}, true
	case "class_statement":
		cl := &core.Class{Name: c.Text(c.KidOf(n, "simple_name"))}
		for _, m := range c.Kids(n) {
			switch m.Kind() {
			case "class_property_definition":
				if v := c.KidOf(m, "variable"); v != nil {
					cl.Body = append(cl.Body, &core.Field{Name: c.Ident(c.Text(v)).(*core.Ident).Name})
				}
			case "class_method_definition":
				f := &core.Func{Name: c.Text(c.KidOf(m, "simple_name"))}
				for _, p := range findAll(c, m, "class_method_parameter") {
					if v := c.KidOf(p, "variable"); v != nil {
						f.Params = append(f.Params, c.Ident(c.Text(v)).(*core.Ident).Name)
					}
				}
				f.Body = c.Body(c.KidOf(m, "script_block"))
				cl.Body = append(cl.Body, f)
			}
		}
		return []core.Stmt{cl}, true
	}
	return nil, false
}

func findAll(c *tsconv.Conv, n *tsconv.Node, kind string) []*tsconv.Node {
	var out []*tsconv.Node
	var walk func(x *tsconv.Node)
	walk = func(x *tsconv.Node) {
		for _, k := range c.Kids(x) {
			if k.Kind() == kind {
				out = append(out, k)
				continue
			}
			if k.Kind() == "script_block" || k.Kind() == "statement_block" {
				continue
			}
			walk(k)
		}
	}
	walk(n)
	return out
}

func litOrName(e core.Expr) string {
	switch x := e.(type) {
	case *core.Lit:
		return x.Value
	case *core.Ident:
		return x.Name
	}
	return ""
}

func cmdArgs(c *tsconv.Conv, n *tsconv.Node) []core.Expr {
	var out []core.Expr
	els := c.F(n, "command_elements")
	if els == nil {
		return nil
	}
	for _, k := range c.Kids(els) {
		switch k.Kind() {
		case "command_argument_sep", "command_parameter":
			continue
		case "generic_token":
			out = append(out, core.Str(c.Text(k)))
		default:
			out = append(out, c.Expr(k))
		}
	}
	return out
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	k := n.Kind()
	switch k {
	case "variable":
		return c.Ident(c.Text(n)), true
	case "member_access":
		ks := c.Kids(n)
		if len(ks) >= 2 {
			return &core.Member{X: c.Expr(ks[0]), Field: c.Text(ks[len(ks)-1])}, true
		}
	case "invokation_expression":
		ks := c.Kids(n)
		var recv, name *tsconv.Node
		var args []core.Expr
		for _, x := range ks {
			switch x.Kind() {
			case "member_name":
				name = x
			case "argument_list":
				if l := c.F(x, "argument_expression_list"); l != nil {
					args = c.Exprs(c.Kids(l))
				}
			default:
				if recv == nil {
					recv = x
				}
			}
		}
		if name == nil {
			return core.MakeCall(c.Expr(recv), args), true
		}
		return core.MakeCall(&core.Member{X: c.Expr(recv), Field: c.Text(name)}, args), true
	case "expandable_string_literal", "verbatim_string_characters", "expandable_here_string_literal", "verbatim_here_string_characters", "string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "integer_literal", "real_literal", "decimal_integer_literal", "hexadecimal_integer_literal":
		return core.Num(c.Text(n)), true
	case "pipeline":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		var acc core.Expr
		for _, x := range ks {
			e := c.Expr(x)
			if call, ok := e.(*core.Call); ok && acc != nil {
				call.Args = append([]core.Expr{acc}, call.Args...)
			}
			acc = e
		}
		return acc, true
	case "command":
		return &core.Call{Name: []string{c.Text(c.F(n, "command_name"))}, Args: cmdArgs(c, n)}, true
	case "array_expression", "array_literal_expression":
		ks := c.Kids(n)
		if len(ks) == 1 && k == "array_literal_expression" {
			return c.Expr(ks[0]), true
		}
		return &core.List{Items: c.Exprs(ks)}, true
	case "hash_literal_expression":
		m := &core.Map{}
		for _, e := range findAll(c, n, "hash_entry") {
			ks := c.Kids(e)
			if len(ks) == 2 {
				m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(ks[0]), V: c.Expr(ks[1])})
			}
		}
		return m, true
	case "parenthesized_expression", "sub_expression":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	case "script_block_expression":
		return &core.Lambda{Body: c.Body(c.KidOf(n, "script_block"))}, true
	case "type_literal", "cast_expression":
		ks := c.Kids(n)
		if k == "cast_expression" && len(ks) > 1 {
			return c.Expr(ks[len(ks)-1]), true
		}
		return &core.Ident{Name: c.Text(n), Role: core.RoleType}, true
	case "unary_expression", "expression_with_unary_operator":
		ks := c.Kids(n)
		if len(ks) == 1 {
			op := ""
			for _, ch := range c.All(n) {
				if !ch.IsNamed() {
					op = ch.Kind()
					break
				}
			}
			if op != "" && op != "(" {
				if op == "++" || op == "--" {
					return c.Expr(ks[0]), true
				}
				return &core.Unary{Op: core.NormOp(op), X: c.Expr(ks[0])}, true
			}
			return c.Expr(ks[0]), true
		}
	}
	if strings.HasSuffix(k, "_expression") || strings.HasSuffix(k, "_argument_expression") {
		return fold(c, n), true
	}
	return nil, false
}

// fold handles the precedence-level nodes: operand (op operand)*.
func fold(c *tsconv.Conv, n *tsconv.Node) core.Expr {
	var operands []core.Expr
	var ops []string
	for _, ch := range c.All(n) {
		if ch.IsNamed() {
			if strings.HasSuffix(ch.Kind(), "_operator") {
				ops = append(ops, strings.TrimSpace(c.Text(ch)))
				continue
			}
			operands = append(operands, c.Expr(ch))
			continue
		}
		t := ch.Kind()
		if t == "(" || t == ")" || t == "," {
			continue
		}
		ops = append(ops, t)
	}
	if len(operands) == 0 {
		return &core.Opaque{}
	}
	e := operands[0]
	for i := 1; i < len(operands); i++ {
		op := ","
		if i-1 < len(ops) {
			op = core.NormOp(ops[i-1])
		}
		if op == "," {
			if l, ok := e.(*core.List); ok {
				l.Items = append(l.Items, operands[i])
				continue
			}
			e = &core.List{Items: []core.Expr{e, operands[i]}}
			continue
		}
		e = &core.Binary{Op: op, L: e, R: operands[i]}
	}
	return e
}
