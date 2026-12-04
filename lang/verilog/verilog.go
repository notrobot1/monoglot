// Package verilog registers the verilog front-end.
package verilog

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-verilog/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for verilog.
var Spec = &tsconv.Spec{
	Name:     "verilog",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "verilog",
		Aliases:    []string{"systemverilog", "sv"},
		Extensions: []string{".v", ".vh", ".sv", ".svh"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func firstName(c *tsconv.Conv, n *tsconv.Node) string {
	if id := c.Find(n, "simple_identifier", "escaped_identifier"); id != nil {
		return c.Text(id)
	}
	return ""
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "module_declaration", "interface_declaration", "program_declaration", "class_declaration", "package_declaration":
		cl := &core.Class{}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "module_header", "interface_ansi_header", "interface_nonansi_header", "program_ansi_header":
				cl.Name = firstName(c, k)
			case "module_ansi_header", "module_nonansi_header":
				if cl.Name == "" {
					cl.Name = firstName(c, k)
				}
				for _, p := range findAll(c, k, "ansi_port_declaration", "port") {
					ids := c.KidsOf(p, "simple_identifier", "port_identifier")
					if len(ids) > 0 {
						cl.Body = append(cl.Body, &core.Field{Name: c.Text(ids[len(ids)-1])})
					} else if nm := firstName(c, p); nm != "" {
						cl.Body = append(cl.Body, &core.Field{Name: nm})
					}
				}
			case "simple_identifier", "class_identifier", "package_identifier":
				if cl.Name == "" {
					cl.Name = c.Text(k)
				}
			default:
				cl.Body = append(cl.Body, c.Stmt(k)...)
			}
		}
		return []core.Stmt{cl}, true
	case "always_construct", "initial_construct", "final_construct":
		kind := "ALWAYS"
		if n.Kind() == "initial_construct" {
			kind = "INITIAL"
		} else if n.Kind() == "final_construct" {
			kind = "FINAL"
		}
		b := &core.Block{Kind: kind}
		for _, k := range c.Kids(n) {
			if k.Kind() == "always_keyword" {
				continue
			}
			b.Body = append(b.Body, c.Stmt(k)...)
		}
		return []core.Stmt{b}, true
	case "procedural_timing_control_statement":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			if k.Kind() == "event_control" || k.Kind() == "delay_control" {
				continue
			}
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "statement", "statement_item", "statement_or_null", "seq_block", "par_block", "module_or_generate_item", "function_statement_or_null", "generate_region", "generate_block", "module_item", "non_port_module_item", "package_or_generate_item_declaration", "function_body_declaration", "task_body_declaration":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			if k.Kind() == "simple_identifier" || k.Kind() == "block_identifier" {
				continue
			}
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "conditional_statement":
		res := &core.If{}
		var cond *tsconv.Node
		var bodies []*tsconv.Node
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "cond_predicate":
				if cond == nil {
					cond = k
				}
			case "statement_or_null":
				bodies = append(bodies, k)
			}
		}
		res.Branches = []core.Branch{{Cond: c.ValueOfKids(cond)}}
		if len(bodies) > 0 {
			res.Branches[0].Body = c.Stmt(bodies[0])
		}
		if len(bodies) > 1 {
			el := c.Stmt(bodies[1])
			if len(el) == 1 {
				if si, ok := el[0].(*core.If); ok {
					res.Branches = append(res.Branches, si.Branches...)
					res.Else = si.Else
					return []core.Stmt{res}, true
				}
			}
			res.Else = el
		}
		return []core.Stmt{res}, true
	case "nonblocking_assignment", "blocking_assignment", "operator_assignment", "net_assignment", "variable_assignment":
		ks := c.Kids(n)
		if len(ks) >= 2 {
			op := "="
			for _, ch := range c.All(n) {
				if !ch.IsNamed() && strings.HasSuffix(ch.Kind(), "=") {
					op = ch.Kind()
				}
			}
			if op == "<=" {
				op = "="
			}
			return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(ks[0])}, op, c.Expr(ks[len(ks)-1]))}, true
		}
	case "continuous_assign", "list_of_net_assignments", "list_of_variable_assignments":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "case_statement":
		s := &core.Switch{}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "case_expression":
				if s.Subject == nil {
					s.Subject = c.ValueOfKids(k)
				}
			case "case_item":
				var vals []core.Expr
				var body []core.Stmt
				def := strings.HasPrefix(strings.TrimSpace(c.Text(k)), "default")
				for _, x := range c.Kids(k) {
					if x.Kind() == "case_item_expression" {
						vals = append(vals, c.ValueOfKids(x))
					} else {
						body = append(body, c.Stmt(x)...)
					}
				}
				if def {
					s.HasDef = true
					s.Default = body
				} else {
					s.Cases = append(s.Cases, core.Case{Values: vals, Body: body})
				}
			}
		}
		return []core.Stmt{s}, true
	case "loop_statement":
		t := strings.TrimSpace(c.Text(n))
		var body []core.Stmt
		for _, k := range c.KidsOf(n, "statement_or_null", "statement") {
			body = append(body, c.Stmt(k)...)
		}
		exprs := c.KidsOf(n, "expression")
		switch {
		case strings.HasPrefix(t, "forever"):
			return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: body}}, true
		case strings.HasPrefix(t, "while") && len(exprs) > 0:
			return []core.Stmt{&core.While{Cond: c.Expr(exprs[0]), Body: body}}, true
		case strings.HasPrefix(t, "repeat") && len(exprs) > 0:
			return []core.Stmt{&core.For{Vars: []string{"_"}, Iter: &core.Binary{Op: "..", L: core.Num("1"), R: c.Expr(exprs[0])}, Body: body}}, true
		case strings.HasPrefix(t, "for"):
			var out []core.Stmt
			if init := c.KidOf(n, "for_initialization", "list_of_variable_assignments"); init != nil {
				out = append(out, c.Stmt(init)...)
			}
			var cond core.Expr = core.Bool("true")
			if len(exprs) > 0 {
				cond = c.Expr(exprs[0])
			}
			for _, st := range c.KidsOf(n, "for_step", "for_step_assignment") {
				body = append(body, c.Stmt(st)...)
			}
			return append(out, &core.While{Cond: cond, Body: body}), true
		}
	case "for_step", "for_step_assignment", "for_initialization", "for_variable_declaration":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, c.Stmt(k)...)
		}
		if len(out) == 0 {
			if strings.Contains(c.Text(n), "++") {
				return []core.Stmt{core.IncDec(c.Expr(c.Kids(n)[0]), "++")}, true
			}
		}
		return out, true
	case "inc_or_dec_expression":
		ks := c.Kids(n)
		if len(ks) > 0 {
			return []core.Stmt{core.IncDec(c.Expr(ks[0]), c.Text(n))}, true
		}
	case "module_instantiation", "udp_instantiation", "gate_instantiation":
		typ := ""
		if id := c.KidOf(n, "simple_identifier"); id != nil {
			typ = c.Text(id)
		}
		var out []core.Stmt
		for _, inst := range findAll(c, n, "hierarchical_instance") {
			name := firstName(c, c.KidOf(inst, "name_of_instance"))
			var args []core.Expr
			for _, conn := range findAll(c, inst, "named_port_connection", "ordered_port_connection") {
				if ex := c.KidOf(conn, "expression"); ex != nil {
					args = append(args, c.Expr(ex))
				}
			}
			out = append(out, &core.VarInit{Names: []string{name}, Value: &core.Call{Name: []string{typ}, Args: args, New: true}})
		}
		return out, true
	case "net_declaration", "data_declaration", "reg_declaration", "integer_declaration", "parameter_declaration", "local_parameter_declaration":
		var out []core.Stmt
		for _, d := range findAll(c, n, "net_decl_assignment", "variable_decl_assignment", "param_assignment") {
			ks := c.Kids(d)
			var v core.Expr
			if ex := c.KidOf(d, "expression", "constant_param_expression", "constant_mintypmax_expression"); ex != nil {
				v = c.Expr(ex)
			}
			if len(ks) > 0 {
				out = append(out, &core.VarInit{Names: []string{firstName(c, d)}, Value: v})
			}
		}
		return out, true
	case "function_declaration", "task_declaration":
		f := &core.Func{}
		body := c.KidOf(n, "function_body_declaration", "task_body_declaration")
		if body == nil {
			body = n
		}
		for _, k := range c.Kids(body) {
			switch k.Kind() {
			case "function_identifier", "task_identifier", "simple_identifier":
				if f.Name == "" {
					f.Name = c.Text(k)
				}
			case "tf_port_list", "tf_item_declaration", "function_data_type_or_implicit1", "function_data_type_or_implicit":
				for _, p := range findAll(c, k, "tf_port_item1", "tf_port_item", "tf_port_declaration") {
					if nm := firstName(c, p); nm != "" {
						f.Params = append(f.Params, nm)
					}
				}
			default:
				f.Body = append(f.Body, c.Stmt(k)...)
			}
		}
		return []core.Stmt{f}, true
	case "jump_statement":
		t := strings.TrimSpace(c.Text(n))
		switch {
		case strings.HasPrefix(t, "return"):
			return []core.Stmt{&core.Return{X: c.ValueOfKids(n)}}, true
		case strings.HasPrefix(t, "break"):
			return []core.Stmt{&core.Break{}}, true
		case strings.HasPrefix(t, "continue"):
			return []core.Stmt{&core.Continue{}}, true
		}
	case "system_tf_call", "subroutine_call_statement", "tf_call":
		return tsconv.ExprStmt(c.Expr(n)), true
	case "timeunits_declaration", "include_compiler_directive", "default_nettype_compiler_directive", "timescale_compiler_directive", "text_macro_definition":
		return nil, true
	}
	return nil, false
}

func findAll(c *tsconv.Conv, n *tsconv.Node, kinds ...string) []*tsconv.Node {
	var out []*tsconv.Node
	if n == nil {
		return nil
	}
	var walk func(x *tsconv.Node)
	walk = func(x *tsconv.Node) {
		for _, k := range c.Kids(x) {
			if tsconv.KindIs(k.Kind(), kinds...) {
				out = append(out, k)
				continue
			}
			walk(k)
		}
	}
	walk(n)
	return out
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "expression", "constant_expression", "primary", "constant_primary", "primary_literal", "integral_number", "decimal_number", "variable_lvalue", "net_lvalue", "mintypmax_expression", "constant_mintypmax_expression", "cond_predicate", "expression_or_cond_pattern", "case_expression", "case_item_expression", "param_expression", "constant_param_expression":
		ks := c.Kids(n)
		switch len(ks) {
		case 1:
			if n.Kind() == "primary" || n.Kind() == "variable_lvalue" || n.Kind() == "net_lvalue" {
				// identifier with bit select: x[3]
				if sel := c.KidOf(n, "select", "bit_select", "constant_select", "constant_bit_select"); sel != nil && sel.Id() != ks[0].Id() {
					return &core.Index{X: c.Expr(ks[0]), I: c.ValueOfKids(sel)}, true
				}
			}
			return c.Expr(ks[0]), true
		case 2:
			op := c.Op(n)
			if op != "" && ks[0].StartByte() > n.StartByte() {
				return &core.Unary{Op: core.NormOp(op), X: c.Expr(ks[1])}, true
			}
			if n.Kind() == "primary" || n.Kind() == "variable_lvalue" {
				return &core.Index{X: c.Expr(ks[0]), I: c.ValueOfKids(ks[1])}, true
			}
			return &core.Binary{Op: core.NormOp(op), L: c.Expr(ks[0]), R: c.Expr(ks[1])}, true
		case 3:
			if strings.Contains(c.Text(n), "?") {
				return &core.Ternary{C: c.Expr(ks[0]), A: c.Expr(ks[1]), B: c.Expr(ks[2])}, true
			}
		}
	case "unsigned_number", "real_number", "binary_number", "hex_number", "octal_number", "number":
		return core.Num(c.Text(n)), true
	case "string_literal", "quoted_string":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "system_tf_call":
		name := ""
		if id := c.KidOf(n, "system_tf_identifier"); id != nil {
			name = strings.TrimPrefix(c.Text(id), "$")
		}
		var args []core.Expr
		if l := c.KidOf(n, "list_of_arguments", "list_of_arguments_parent"); l != nil {
			args = c.Exprs(c.KidsOf(l, "expression"))
		}
		return &core.Call{Name: []string{name}, Args: args}, true
	case "concatenation", "multiple_concatenation":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "hierarchical_identifier", "ps_or_hierarchical_identifier":
		parts := strings.Split(c.Text(n), ".")
		var e core.Expr = core.Var(strings.TrimSpace(parts[0]))
		for _, p := range parts[1:] {
			e = &core.Member{X: e, Field: strings.TrimSpace(p)}
		}
		return e, true
	}
	return nil, false
}
