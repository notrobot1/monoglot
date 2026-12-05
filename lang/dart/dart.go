// Package dart registers the Dart front-end.
package dart

import (
	"strings"

	grammar "github.com/UserNobody14/tree-sitter-dart/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for dart.
var Spec = &tsconv.Spec{
	Name:     "dart",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "void "+tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr, Params: params},
}

func init() {
	core.Register(core.Language{
		Name:       "dart",
		Extensions: []string{".dart"},
		Parser:     Spec,
	})
}

func isSig(k string) bool {
	return tsconv.KindIs(k, "function_signature", "method_signature", "constructor_signature", "getter_signature", "setter_signature", "factory_constructor_signature", "operator_signature")
}

// members converts a list of siblings, pairing signatures with the body that
// follows them.
func members(c *tsconv.Conv, kids []*tsconv.Node, inClass bool) []core.Stmt {
	var out []core.Stmt
	for i := 0; i < len(kids); i++ {
		k := kids[i]
		if isSig(k.Kind()) || (k.Kind() == "declaration" && sigOf(c, k) != nil) {
			sig := k
			if !isSig(k.Kind()) {
				sig = sigOf(c, k)
			}
			f := funcFromSig(c, sig)
			if i+1 < len(kids) && kids[i+1].Kind() == "function_body" {
				f.Body = funcBody(c, kids[i+1])
				i++
			}
			out = append(out, f)
			continue
		}
		sts := c.Stmt(k)
		if inClass {
			for _, s := range sts {
				if v, ok := s.(*core.VarInit); ok && v.Value == nil {
					for _, nm := range v.Names {
						out = append(out, &core.Field{Name: nm})
					}
					continue
				}
				out = append(out, s)
			}
			continue
		}
		out = append(out, sts...)
	}
	return out
}

func sigOf(c *tsconv.Conv, n *tsconv.Node) *tsconv.Node {
	for _, ch := range c.Kids(n) {
		if isSig(ch.Kind()) {
			return ch
		}
		if ch.Kind() == "method_signature" || ch.Kind() == "function_signature" {
			return ch
		}
	}
	return nil
}

func funcFromSig(c *tsconv.Conv, sig *tsconv.Node) *core.Func {
	if ms := c.KidOf(sig, "function_signature", "constructor_signature", "getter_signature", "setter_signature", "factory_constructor_signature"); ms != nil && sig.Kind() == "method_signature" {
		sig = ms
	}
	name := c.Text(c.F(sig, "name"))
	if name == "" {
		name = c.FirstIdentText(sig)
	}
	pl := c.F(sig, "parameters")
	if pl == nil {
		pl = c.KidOf(sig, "formal_parameter_list")
	}
	return &core.Func{Name: name, Params: c.Params(pl)}
}

func funcBody(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	if b := c.KidOf(n, "block"); b != nil {
		return c.Body(b)
	}
	ks := c.Kids(n)
	if len(ks) > 0 {
		return []core.Stmt{&core.Return{X: group(c, ks)}}
	}
	return nil
}

func params(c *tsconv.Conv, n *tsconv.Node) ([]string, bool) {
	var out []string
	var walk func(x *tsconv.Node)
	walk = func(x *tsconv.Node) {
		for _, p := range c.Kids(x) {
			switch p.Kind() {
			case "formal_parameter", "normal_formal_parameter", "default_formal_parameter", "default_named_parameter":
				if nm := c.F(p, "name"); nm != nil {
					out = append(out, c.Text(nm))
				} else if cp := c.Find(p, "constructor_param", "super_formal_parameter"); cp != nil {
					ids := c.KidsOf(cp, "identifier")
					if len(ids) > 0 {
						out = append(out, c.Text(ids[len(ids)-1]))
					}
				} else {
					ids := c.KidsOf(p, "identifier")
					if len(ids) > 0 {
						out = append(out, c.Text(ids[len(ids)-1]))
					} else {
						walk(p)
					}
				}
			case "optional_formal_parameters", "optional_positional_formal_parameters", "named_formal_parameters":
				walk(p)
			}
		}
	}
	walk(n)
	return out, true
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "program":
		return members(c, c.Kids(n), false), true
	case "class_body", "extension_body", "enum_body", "mixin_body":
		return members(c, c.Kids(n), true), true
	case "class_definition", "mixin_declaration", "extension_declaration", "enum_declaration":
		cl := &core.Class{Name: c.Text(c.F(n, "name"))}
		if b := c.F(n, "body"); b != nil {
			cl.Body = c.Stmt(b)
		}
		return []core.Stmt{cl}, true
	case "import_or_export":
		if u := c.Find(n, "uri"); u != nil {
			return []core.Stmt{&core.Import{Name: tsconv.Unquote(c.Text(u))}}, true
		}
	case "declaration":
		// fields: type + initialized_identifier_list
		var out []core.Stmt
		for _, l := range c.KidsOf(n, "initialized_identifier_list", "static_final_declaration_list") {
			for _, id := range c.Kids(l) {
				name := c.Text(c.F(id, "name"))
				if name == "" {
					name = c.FirstIdentText(id)
				}
				var val core.Expr
				if vs := c.FAll(id, "value"); len(vs) > 0 {
					val = group(c, vs)
				}
				out = append(out, &core.VarInit{Names: []string{name}, Value: val})
			}
		}
		if sig := sigOf(c, n); sig != nil {
			f := funcFromSig(c, sig)
			// constructor with this.x params: nothing else to do
			out = append(out, f)
		}
		return out, true
	case "local_variable_declaration", "top_level_variable_declaration":
		var out []core.Stmt
		for _, d := range c.KidsOf(n, "initialized_variable_definition", "static_final_declaration_list", "initialized_identifier_list") {
			out = append(out, varDef(c, d)...)
		}
		return out, true
	case "initialized_variable_definition":
		return varDef(c, n), true
	case "expression_statement":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.ExprAsStmt(ks[0]), true
		}
		return tsconv.ExprStmt(group(c, ks)), true
	case "return_statement":
		ks := c.Kids(n)
		if len(ks) == 0 {
			return []core.Stmt{&core.Return{}}, true
		}
		return []core.Stmt{&core.Return{X: group(c, ks)}}, true
	case "local_function_declaration":
		if sig := c.KidOf(n, "function_signature"); sig != nil {
			f := funcFromSig(c, sig)
			if b := c.KidOf(n, "function_body"); b != nil {
				f.Body = funcBody(c, b)
			}
			return []core.Stmt{f}, true
		}
	case "for_statement":
		parts := c.KidOf(n, "for_loop_parts")
		body := c.Body(c.F(n, "body"))
		if parts != nil && c.F(parts, "value") != nil && c.F(parts, "name") != nil {
			return []core.Stmt{&core.For{Vars: []string{c.Text(c.F(parts, "name"))}, Iter: group(c, c.FAll(parts, "value")), Body: body}}, true
		}
		if parts != nil {
			var out []core.Stmt
			if init := c.F(parts, "init"); init != nil {
				out = append(out, c.Stmt(init)...)
			}
			var cond core.Expr = core.Bool("true")
			if cd := c.F(parts, "condition"); cd != nil {
				cond = c.Expr(cd)
			}
			for _, u := range c.FAll(parts, "update") {
				body = append(body, c.ExprAsStmt(u)...)
			}
			return append(out, &core.While{Cond: cond, Body: body}), true
		}
	}
	return nil, false
}

func varDef(c *tsconv.Conv, d *tsconv.Node) []core.Stmt {
	name := c.Text(c.F(d, "name"))
	if name == "" {
		name = c.FirstIdentText(d)
	}
	var val core.Expr
	if vs := c.FAll(d, "value"); len(vs) > 0 {
		val = group(c, vs)
	}
	return []core.Stmt{&core.VarInit{Names: []string{name}, Value: val}}
}

// group folds sibling nodes "primary selector selector op primary ..." into
// one expression.
func group(c *tsconv.Conv, nodes []*tsconv.Node) core.Expr {
	var operands []core.Expr
	var ops []string
	for _, k := range nodes {
		kind := k.Kind()
		switch {
		case kind == "selector" || kind == "cascade_section" || kind == "index_selector" || kind == "argument_part" || kind == "unconditional_assignable_selector" || kind == "conditional_assignable_selector":
			if len(operands) == 0 {
				continue
			}
			operands[len(operands)-1] = applySel(c, operands[len(operands)-1], k)
		case strings.HasSuffix(kind, "_operator") || kind == "is_operator":
			ops = append(ops, c.Text(k))
		default:
			if len(operands) > len(ops) && len(operands) > 0 {
				// two operands without an operator: keep the latter
				operands[len(operands)-1] = c.Expr(k)
				continue
			}
			operands = append(operands, c.Expr(k))
		}
	}
	if len(operands) == 0 {
		return &core.Opaque{}
	}
	e := operands[0]
	for i := 1; i < len(operands); i++ {
		op := "?"
		if i-1 < len(ops) {
			op = core.NormOp(ops[i-1])
		}
		e = &core.Binary{Op: op, L: e, R: operands[i]}
	}
	return e
}

func applySel(c *tsconv.Conv, acc core.Expr, sel *tsconv.Node) core.Expr {
	switch sel.Kind() {
	case "selector":
		for _, s := range c.Kids(sel) {
			acc = applySel(c, acc, s)
		}
		return acc
	case "unconditional_assignable_selector", "conditional_assignable_selector":
		if id := c.KidOf(sel, "identifier"); id != nil {
			return &core.Member{X: acc, Field: c.Text(id)}
		}
		if ks := c.Kids(sel); len(ks) > 0 {
			return &core.Index{X: acc, I: group(c, ks)}
		}
	case "index_selector":
		return &core.Index{X: acc, I: group(c, c.Kids(sel))}
	case "argument_part":
		var args []core.Expr
		if as := c.KidOf(sel, "arguments"); as != nil {
			for _, a := range c.Kids(as) {
				args = append(args, argExpr(c, a))
			}
		}
		return core.MakeCall(acc, args)
	case "cascade_section":
		return acc
	}
	return acc
}

func argExpr(c *tsconv.Conv, a *tsconv.Node) core.Expr {
	switch a.Kind() {
	case "argument":
		return group(c, c.Kids(a))
	case "named_argument":
		ks := c.Kids(a)
		if len(ks) > 1 {
			return group(c, ks[1:])
		}
	}
	return c.Expr(a)
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	ks := c.Kids(n)
	hasSel := false
	for _, k := range ks {
		if k.Kind() == "selector" || k.Kind() == "cascade_section" || strings.HasSuffix(k.Kind(), "_operator") {
			hasSel = true
			break
		}
	}
	switch n.Kind() {
	case "assignable_expression", "argument", "parenthesized_expression":
		return group(c, ks), true
	case "assignment_expression":
		return nil, false
	case "list_literal", "set_or_map_literal":
		if n.Kind() == "set_or_map_literal" && c.KidOf(n, "pair") != nil {
			m := &core.Map{}
			for _, p := range c.KidsOf(n, "pair") {
				m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(c.F(p, "key")), V: c.Expr(c.F(p, "value"))})
			}
			return m, true
		}
		return &core.List{Items: c.Exprs(ks)}, true
	case "new_expression", "const_object_expression":
		t := c.KidOf(n, "type_identifier")
		var args []core.Expr
		if as := c.Find(n, "arguments"); as != nil {
			for _, a := range c.Kids(as) {
				args = append(args, argExpr(c, a))
			}
		}
		return &core.Call{Name: []string{c.Text(t)}, Args: args, New: true}, true
	case "function_expression":
		l := &core.Lambda{}
		if pl := c.KidOf(n, "formal_parameter_list"); pl != nil {
			l.Params = c.Params(pl)
		}
		if b := c.F(n, "body"); b != nil {
			l.Body = funcBody(c, b)
		} else if b := c.KidOf(n, "function_expression_body"); b != nil {
			l.Body = funcBody(c, b)
		}
		return l, true
	case "string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "unary_expression", "negation_operator", "prefix_operator":
		if len(ks) == 2 && (strings.Contains(ks[0].Kind(), "operator") || ks[0].Kind() == "minus_operator") {
			return &core.Unary{Op: core.NormOp(c.Text(ks[0])), X: c.Expr(ks[1])}, true
		}
	case "conditional_expression":
		if len(ks) >= 3 {
			return &core.Ternary{C: c.Expr(ks[0]), A: c.Expr(ks[1]), B: c.Expr(ks[2])}, true
		}
	}
	if hasSel {
		return group(c, ks), true
	}
	return nil, false
}
