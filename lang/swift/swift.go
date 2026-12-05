// Package swift registers the swift front-end.
package swift

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/swift"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for swift.
var Spec = &tsconv.Spec{
	Name:     "swift",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "func "+tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  false,
}

func init() {
	core.Register(core.Language{
		Name:       "swift",
		Aliases:    nil,
		Extensions: []string{".swift"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func params(c *tsconv.Conv, n *tsconv.Node) []string {
	var out []string
	for _, p := range c.KidsOf(n, "parameter") {
		if nm := c.F(p, "name"); nm != nil && nm.Kind() == "simple_identifier" {
			out = append(out, c.Text(nm))
		}
	}
	return out
}

func stmts(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	if n == nil {
		return nil
	}
	if s := c.KidOf(n, "statements"); s != nil {
		return c.BodyOf(c.Kids(s))
	}
	if n.Kind() == "statements" {
		return c.BodyOf(c.Kids(n))
	}
	return nil
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "statements", "function_body":
		if n.Kind() == "function_body" {
			return stmts(c, n), true
		}
		return c.BodyOf(c.Kids(n)), true
	case "function_declaration", "init_declaration", "subscript_declaration":
		f := &core.Func{Params: params(c, n)}
		if nm := c.F(n, "name"); nm != nil && nm.Kind() == "simple_identifier" {
			f.Name = c.Text(nm)
		} else if n.Kind() == "init_declaration" {
			f.Name = "init"
		}
		f.Body = stmts(c, c.F(n, "body"))
		return []core.Stmt{f}, true
	case "property_declaration":
		var names []string
		for _, nm := range c.FAll(n, "name") {
			names = append(names, c.PatternNames(nm)...)
		}
		var v core.Expr
		if x := c.F(n, "value"); x != nil {
			v = c.Expr(x)
		}
		return []core.Stmt{&core.VarInit{Names: names, Value: v}}, true
	case "class_declaration", "protocol_declaration":
		cl := &core.Class{}
		if nm := c.F(n, "name"); nm != nil {
			cl.Name = c.Text(nm)
		}
		if b := c.F(n, "body"); b != nil {
			cl.Body = c.ClassBody(b)
		}
		return []core.Stmt{cl}, true
	case "if_statement":
		return []core.Stmt{ifStmt(c, n)}, true
	case "guard_statement":
		var body []core.Stmt
		for _, k := range c.Kids(n) {
			if k.Kind() == "statements" {
				body = c.BodyOf(c.Kids(k))
			}
		}
		return []core.Stmt{&core.If{Branches: []core.Branch{{Cond: &core.Unary{Op: "NOT", X: c.Cond(c.F(n, "condition"))}, Body: body}}}}, true
	case "for_statement":
		return []core.Stmt{&core.For{Vars: c.PatternNames(c.F(n, "item")), Iter: c.Expr(c.F(n, "collection")), Body: stmts(c, n)}}, true
	case "while_statement":
		return []core.Stmt{&core.While{Cond: c.Cond(c.F(n, "condition")), Body: stmts(c, n)}}, true
	case "repeat_while_statement":
		return []core.Stmt{&core.While{Cond: c.Cond(c.F(n, "condition")), Body: stmts(c, n), Do: true}}, true
	case "control_transfer_statement":
		t := strings.TrimSpace(c.Text(n))
		var x core.Expr
		if r := c.F(n, "result"); r != nil {
			x = c.Expr(r)
		} else if ks := c.Kids(n); len(ks) > 0 {
			x = c.Expr(ks[len(ks)-1])
		}
		switch {
		case strings.HasPrefix(t, "return"):
			return []core.Stmt{&core.Return{X: x}}, true
		case strings.HasPrefix(t, "continue"):
			return []core.Stmt{&core.Continue{}}, true
		case strings.HasPrefix(t, "break"):
			return []core.Stmt{&core.Break{}}, true
		case strings.HasPrefix(t, "throw"):
			return []core.Stmt{&core.Throw{X: x}}, true
		}
	case "switch_statement":
		s := &core.Switch{Subject: c.Expr(c.F(n, "expr"))}
		for _, e := range c.KidsOf(n, "switch_entry") {
			var vals []core.Expr
			for _, p := range c.KidsOf(e, "switch_pattern") {
				vals = append(vals, c.ValueOfKids(p))
			}
			body := stmts(c, e)
			if c.KidOf(e, "default_keyword") != nil || strings.HasPrefix(strings.TrimSpace(c.Text(e)), "default") {
				s.HasDef = true
				s.Default = body
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: body})
		}
		return []core.Stmt{s}, true
	case "assignment":
		return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(c.F(n, "target"))}, c.Op(n), c.Expr(c.F(n, "result")))}, true
	case "import_declaration":
		return []core.Stmt{&core.Import{Name: strings.TrimSpace(strings.TrimPrefix(c.Text(n), "import"))}}, true
	case "do_statement":
		t := &core.Try{Body: stmts(c, n)}
		for _, cb := range c.KidsOf(n, "catch_block") {
			t.Catches = append(t.Catches, core.Catch{Body: stmts(c, cb)})
		}
		return []core.Stmt{t}, true
	}
	return nil, false
}

func ifStmt(c *tsconv.Conv, n *tsconv.Node) *core.If {
	res := &core.If{}
	var conds []core.Expr
	for _, cn := range c.FAll(n, "condition") {
		conds = append(conds, c.Cond(cn))
	}
	var cond core.Expr
	for _, x := range conds {
		if cond == nil {
			cond = x
		} else {
			cond = &core.Binary{Op: "AND", L: cond, R: x}
		}
	}
	var blocks []*tsconv.Node
	var elseIf *tsconv.Node
	for _, k := range c.Kids(n) {
		switch k.Kind() {
		case "statements":
			blocks = append(blocks, k)
		case "if_statement":
			elseIf = k
		}
	}
	res.Branches = []core.Branch{{Cond: cond}}
	if len(blocks) > 0 {
		res.Branches[0].Body = c.BodyOf(c.Kids(blocks[0]))
	}
	if elseIf != nil {
		sub := ifStmt(c, elseIf)
		res.Branches = append(res.Branches, sub.Branches...)
		res.Else = sub.Else
	} else if len(blocks) > 1 {
		res.Else = c.BodyOf(c.Kids(blocks[1]))
	}
	return res
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "navigation_expression":
		suf := c.F(n, "suffix")
		field := ""
		if suf != nil {
			field = c.Text(c.F(suf, "suffix"))
			if field == "" {
				field = strings.TrimLeft(c.Text(suf), ".?!")
			}
		}
		return &core.Member{X: c.Expr(c.F(n, "target")), Field: field}, true
	case "call_expression":
		ks := c.Kids(n)
		if len(ks) == 0 {
			return nil, false
		}
		var args []core.Expr
		if cs := c.KidOf(n, "call_suffix"); cs != nil {
			for _, k := range c.Kids(cs) {
				switch k.Kind() {
				case "value_arguments":
					for _, a := range c.KidsOf(k, "value_argument") {
						if v := c.F(a, "value"); v != nil {
							args = append(args, c.Expr(v))
						}
					}
				case "lambda_literal":
					args = append(args, c.Expr(k))
				}
			}
		}
		return core.MakeCall(c.Callee(ks[0]), args), true
	case "lambda_literal":
		l := &core.Lambda{}
		if t := c.F(n, "type"); t != nil {
			if p := c.KidOf(t, "lambda_function_type_parameters"); p != nil {
				for _, x := range c.Kids(p) {
					l.Params = append(l.Params, c.PatternNames(x)...)
				}
			}
		}
		if s := c.KidOf(n, "statements"); s != nil {
			l.Body = c.TailBody(c.Kids(s))
		}
		return l, true
	case "line_string_literal", "multi_line_string_literal", "raw_string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "integer_literal", "real_literal", "hex_literal", "bin_literal", "oct_literal":
		return core.Num(c.Text(n)), true
	case "simple_identifier":
		return c.Ident(c.Text(n)), true
	case "self_expression", "super_expression":
		return &core.Self{}, true
	case "array_literal":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "dictionary_literal":
		ks := c.Kids(n)
		m := &core.Map{}
		for i := 0; i+1 < len(ks); i += 2 {
			m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(ks[i]), V: c.Expr(ks[i+1])})
		}
		return m, true
	case "prefix_expression":
		op := c.Text(c.F(n, "operation"))
		x := c.Expr(c.F(n, "target"))
		if op == "!" {
			return &core.Unary{Op: "NOT", X: x}, true
		}
		if op == "-" {
			return &core.Unary{Op: "-", X: x}, true
		}
		return x, true
	case "postfix_expression", "try_expression", "await_expression", "as_expression":
		if t := c.F(n, "target", "expr"); t != nil {
			return c.Expr(t), true
		}
	case "nil_coalescing_expression":
		return &core.Binary{Op: "??", L: c.Expr(c.F(n, "value")), R: c.Expr(c.F(n, "if_nil"))}, true
	case "ternary_expression":
		return &core.Ternary{C: c.Expr(c.F(n, "condition")), A: c.Expr(c.F(n, "if_true")), B: c.Expr(c.F(n, "if_false"))}, true
	case "constructor_expression":
		var args []core.Expr
		if cs := c.KidOf(n, "constructor_suffix"); cs != nil {
			if va := c.KidOf(cs, "value_arguments"); va != nil {
				for _, a := range c.KidsOf(va, "value_argument") {
					args = append(args, c.Expr(c.F(a, "value")))
				}
			}
		}
		return &core.Call{Name: []string{tsconv.TypeName(c.Text(c.F(n, "constructed_type")))}, Args: args, New: true}, true
	}
	return nil, false
}
