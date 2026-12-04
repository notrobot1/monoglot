// Package fortran registers the Fortran front-end.
package fortran

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/fortran"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for fortran.
var Spec = &tsconv.Spec{
	Name:     "fortran",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Ops:      map[string]string{"//": "+"},
}

func init() {
	core.Register(core.Language{
		Name:       "fortran",
		Aliases:    []string{"f90"},
		Extensions: []string{".f", ".f90", ".f95", ".f03", ".f08", ".for", ".ftn", ".f77", ".fpp"},
		Parser:     Spec,
	})
}

// arrays returns the set of names declared as variables in the file, so
// that name(i) can be told apart from a function call.
func arrays(c *tsconv.Conv, n *tsconv.Node) map[string]bool {
	if c.Data == nil {
		c.Data = map[string]any{}
	}
	if m, ok := c.Data["vars"].(map[string]bool); ok {
		return m
	}
	m := map[string]bool{}
	root := n
	for root.Parent() != nil {
		root = root.Parent()
	}
	var walk func(x *tsconv.Node)
	walk = func(x *tsconv.Node) {
		for _, k := range c.Kids(x) {
			if k.Kind() == "variable_declaration" {
				for _, d := range c.FAll(k, "declarator") {
					m[strings.ToLower(c.DeclName(d))] = true
				}
				continue
			}
			walk(k)
		}
	}
	walk(root)
	c.Data["vars"] = m
	return m
}

func isProc(k string) bool {
	return k == "function" || k == "subroutine" || k == "program" || k == "module_procedure"
}

func proc(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	f := &core.Func{}
	var body []*tsconv.Node
	result := ""
	for _, k := range c.Kids(n) {
		switch k.Kind() {
		case "function_statement", "subroutine_statement", "program_statement", "module_procedure_statement":
			f.Name = c.Text(c.F(k, "name"))
			if p := c.F(k, "parameters"); p != nil {
				for _, x := range c.Kids(p) {
					f.Params = append(f.Params, c.Text(x))
				}
			}
			if r := c.KidOf(k, "function_result"); r != nil {
				result = c.FirstIdentText(r)
			}
		case "end_function_statement", "end_subroutine_statement", "end_program_statement", "end_module_procedure_statement":
		default:
			body = append(body, k)
		}
	}
	params := map[string]bool{}
	for _, p := range f.Params {
		params[strings.ToLower(p)] = true
	}
	var out []core.Stmt
	for _, s := range c.BodyOf(body) {
		if v, ok := s.(*core.VarInit); ok && v.Value == nil {
			var keep []string
			for _, nm := range v.Names {
				if !params[strings.ToLower(nm)] && !strings.EqualFold(nm, f.Name) {
					keep = append(keep, nm)
				}
			}
			if len(keep) == 0 {
				continue
			}
			v.Names = keep
		}
		out = append(out, s)
	}
	// result assignment at the end -> RETURN
	if n.Kind() == "function" && len(out) > 0 {
		if a, ok := out[len(out)-1].(*core.Assign); ok && len(a.Targets) == 1 {
			nm := core.IdentName(a.Targets[0])
			if strings.EqualFold(nm, f.Name) || (result != "" && strings.EqualFold(nm, result)) {
				out[len(out)-1] = &core.Return{X: a.Value}
			}
		}
	}
	f.Body = out
	return []core.Stmt{f}
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	k := n.Kind()
	switch {
	case isProc(k):
		return proc(c, n), true
	case k == "module" || k == "internal_procedures" || k == "submodule":
		var out []core.Stmt
		for _, x := range c.Kids(n) {
			switch x.Kind() {
			case "module_statement", "end_module_statement", "contains_statement", "submodule_statement", "end_submodule_statement", "implicit_statement":
				continue
			}
			out = append(out, c.Stmt(x)...)
		}
		return out, true
	case k == "implicit_statement" || k == "contains_statement" || k == "private_statement" || k == "public_statement" || k == "format_statement" || k == "include_statement" && false:
		return nil, true
	case k == "variable_declaration":
		var names []string
		var val core.Expr
		for _, d := range c.FAll(n, "declarator") {
			if d.Kind() == "init_declarator" {
				return []core.Stmt{&core.VarInit{Names: []string{c.DeclName(c.F(d, "left"))}, Value: c.Expr(c.F(d, "right"))}}, true
			}
			names = append(names, c.DeclName(d))
		}
		return []core.Stmt{&core.VarInit{Names: names, Value: val}}, true
	case k == "derived_type_definition":
		cl := &core.Class{}
		if st := c.KidOf(n, "derived_type_statement"); st != nil {
			cl.Name = c.FirstIdentText(st)
			if nm := c.KidOf(st, "type_name"); nm != nil {
				cl.Name = c.Text(nm)
			}
		}
		for _, vd := range c.KidsOf(n, "variable_declaration") {
			for _, d := range c.FAll(vd, "declarator") {
				cl.Body = append(cl.Body, &core.Field{Name: c.DeclName(d)})
			}
		}
		return []core.Stmt{cl}, true
	case k == "assignment_statement":
		return []core.Stmt{&core.Assign{Targets: []core.Expr{c.Expr(c.F(n, "left"))}, Value: c.Expr(c.F(n, "right"))}}, true
	case k == "do_loop" || k == "do_loop_statement":
		ds := c.KidOf(n, "do_statement")
		var body []*tsconv.Node
		for _, x := range c.Kids(n) {
			if x.Kind() == "do_statement" || x.Kind() == "end_do_loop_statement" || x.Kind() == "block_label_start_expression" {
				continue
			}
			body = append(body, x)
		}
		b := c.BodyOf(body)
		if ds != nil {
			if lc := c.KidOf(ds, "loop_control_expression"); lc != nil {
				ks := c.Kids(lc)
				if len(ks) >= 3 {
					return []core.Stmt{&core.For{Vars: []string{c.Text(ks[0])}, Iter: &core.Binary{Op: "..", L: c.Expr(ks[1]), R: c.Expr(ks[2])}, Body: b}}, true
				}
			}
			if wl := c.KidOf(ds, "while_statement"); wl != nil {
				return []core.Stmt{&core.While{Cond: c.Cond(c.KidOf(wl, "parenthesized_expression")), Body: b}}, true
			}
		}
		return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: b}}, true
	case k == "if_statement":
		res := &core.If{}
		var cond *tsconv.Node
		var body []*tsconv.Node
		for _, x := range c.Kids(n) {
			switch x.Kind() {
			case "parenthesized_expression":
				if cond == nil {
					cond = x
					continue
				}
				body = append(body, x)
			case "elseif_clause":
				var eb []*tsconv.Node
				var ec *tsconv.Node
				for _, y := range c.Kids(x) {
					if y.Kind() == "parenthesized_expression" && ec == nil {
						ec = y
						continue
					}
					eb = append(eb, y)
				}
				res.Branches = append(res.Branches, core.Branch{Cond: c.Cond(ec), Body: c.BodyOf(eb)})
			case "else_clause":
				res.Else = c.BodyOf(c.Kids(x))
			case "end_if_statement", "block_label_start_expression":
			default:
				body = append(body, x)
			}
		}
		res.Branches = append([]core.Branch{{Cond: c.Cond(cond), Body: c.BodyOf(body)}}, res.Branches...)
		return []core.Stmt{res}, true
	case k == "keyword_statement" || k == "stop_statement":
		t := strings.ToLower(strings.TrimSpace(c.Text(n)))
		switch {
		case strings.HasPrefix(t, "cycle"):
			return []core.Stmt{&core.Continue{}}, true
		case strings.HasPrefix(t, "exit"):
			return []core.Stmt{&core.Break{}}, true
		case strings.HasPrefix(t, "return"):
			return []core.Stmt{&core.Return{}}, true
		case strings.HasPrefix(t, "stop"), strings.HasPrefix(t, "error stop"):
			return []core.Stmt{&core.Keyword{Word: "STOP"}}, true
		case strings.HasPrefix(t, "continue"):
			return nil, true
		}
	case k == "print_statement" || k == "write_statement" || k == "read_statement":
		var args []core.Expr
		if l := c.KidOf(n, "output_item_list", "input_item_list"); l != nil {
			args = c.Exprs(c.Kids(l))
		}
		name := strings.TrimSuffix(k, "_statement")
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{name}, Args: args}}}, true
	case k == "subroutine_call":
		sub := c.F(n, "subroutine")
		var args []core.Expr
		if al := c.KidOf(n, "argument_list"); al != nil {
			args = c.Args(al)
		}
		if sub == nil {
			sub = c.KidOf(n, "identifier")
		}
		return []core.Stmt{&core.ExprStmt{X: core.MakeCall(c.Callee(sub), args)}}, true
	case k == "select_case_statement":
		s := &core.Switch{}
		if sc := c.KidOf(n, "selector"); sc != nil {
			s.Subject = c.Cond(c.KidOf(sc, "parenthesized_expression", "selector"))
			if s.Subject == nil {
				s.Subject = c.Expr(sc)
			}
		}
		for _, cs := range c.KidsOf(n, "case_statement") {
			var vals []core.Expr
			var body []*tsconv.Node
			def := false
			for _, y := range c.Kids(cs) {
				switch y.Kind() {
				case "case_value_range_list":
					vals = append(vals, c.Exprs(c.Kids(y))...)
				case "default":
					def = true
				default:
					body = append(body, y)
				}
			}
			if strings.Contains(strings.ToLower(c.Text(cs)), "default") && len(vals) == 0 {
				def = true
			}
			if def {
				s.HasDef = true
				s.Default = c.BodyOf(body)
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: c.BodyOf(body)})
		}
		return []core.Stmt{s}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "call_expression":
		ks := c.Kids(n)
		if len(ks) == 0 {
			return nil, false
		}
		var args []core.Expr
		for _, al := range c.KidsOf(n, "argument_list") {
			args = append(args, c.Args(al)...)
		}
		if ks[0].Kind() == "identifier" && arrays(c, n)[strings.ToLower(c.Text(ks[0]))] {
			var idx core.Expr
			if len(args) == 1 {
				idx = args[0]
			} else {
				idx = &core.List{Items: args}
			}
			return &core.Index{X: c.Expr(ks[0]), I: idx}, true
		}
		return core.MakeCall(c.Callee(ks[0]), args), true
	case "derived_type_member_expression":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Member{X: c.Expr(ks[0]), Field: c.Text(ks[1])}, true
		}
	case "math_expression", "logical_expression", "relational_expression", "concatenation_expression":
		op := c.Op(n)
		if s, ok := c.Spec.Ops[op]; ok {
			op = s
		}
		return &core.Binary{Op: core.NormOp(op), L: c.Expr(c.F(n, "left")), R: c.Expr(c.F(n, "right"))}, true
	case "string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "number_literal", "complex_literal":
		return core.Num(c.Text(n)), true
	case "boolean_literal":
		return core.Bool(strings.Trim(strings.ToLower(c.Text(n)), ".")), true
	case "array_literal":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "keyword_argument":
		ks := c.Kids(n)
		if len(ks) > 0 {
			return c.Expr(ks[len(ks)-1]), true
		}
	}
	return nil, false
}
