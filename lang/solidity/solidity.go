// Package solidity registers the solidity front-end.
package solidity

import (
	grammar "github.com/notrobot1/monoglot/internal/grammars/solidity"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for solidity.
var Spec = &tsconv.Spec{
	Name:     "solidity",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("contract", "function "+tsconv.SnippetFunc+"() public"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "solidity",
		Aliases:    []string{"sol"},
		Extensions: []string{".sol"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func paramNames(c *tsconv.Conv, n *tsconv.Node) []string {
	var out []string
	for _, p := range c.KidsOf(n, "parameter") {
		if nm := c.F(p, "name"); nm != nil {
			out = append(out, c.Text(nm))
		}
	}
	return out
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "function_definition", "modifier_definition", "constructor_definition", "fallback_receive_definition":
		name := c.Text(c.F(n, "name"))
		if name == "" {
			switch n.Kind() {
			case "constructor_definition":
				name = "constructor"
			case "fallback_receive_definition":
				name = "fallback"
			}
		}
		f := &core.Func{Name: name, Params: paramNames(c, n)}
		if b := c.F(n, "body"); b != nil {
			f.Body = c.Body(b)
		}
		return []core.Stmt{f}, true
	case "event_definition", "error_declaration", "pragma_directive", "using_directive", "user_defined_type_definition":
		return nil, true
	case "import_directive":
		return []core.Stmt{&core.Import{Name: tsconv.Unquote(c.Text(c.F(n, "source")))}}, true
	case "state_variable_declaration", "constant_variable_declaration":
		var v core.Expr
		if x := c.F(n, "value"); x != nil {
			v = c.Expr(x)
		}
		return []core.Stmt{&core.VarInit{Names: []string{c.Text(c.F(n, "name"))}, Value: v}}, true
	case "variable_declaration_statement":
		var names []string
		for _, d := range c.Find2(n) {
			names = append(names, c.Text(c.F(d, "name")))
		}
		return []core.Stmt{&core.VarInit{Names: names, Value: c.Expr(c.F(n, "value"))}}, true
	case "struct_declaration", "enum_declaration":
		cl := &core.Class{Name: c.Text(c.F(n, "name"))}
		if b := c.F(n, "body"); b != nil {
			for _, m := range c.Kids(b) {
				if nm := c.F(m, "name"); nm != nil {
					cl.Body = append(cl.Body, &core.Field{Name: c.Text(nm)})
				} else {
					cl.Body = append(cl.Body, &core.Field{Name: c.Text(m)})
				}
			}
		}
		return []core.Stmt{cl}, true
	case "if_statement":
		bodies := c.FAll(n, "body")
		res := &core.If{Branches: []core.Branch{{Cond: c.Expr(c.F(n, "condition"))}}}
		if len(bodies) > 0 {
			res.Branches[0].Body = c.Body(bodies[0])
		}
		if len(bodies) > 1 {
			alt := bodies[1]
			if ks := c.Kids(alt); alt.Kind() == "statement" && len(ks) == 1 && ks[0].Kind() == "if_statement" {
				sub, _ := stmt(c, ks[0])
				if si, ok := sub[0].(*core.If); ok {
					res.Branches = append(res.Branches, si.Branches...)
					res.Else = si.Else
					return []core.Stmt{res}, true
				}
			}
			res.Else = c.Body(alt)
		}
		return []core.Stmt{res}, true
	case "emit_statement":
		var args []core.Expr
		for _, a := range c.KidsOf(n, "call_argument") {
			args = append(args, c.Expr(a))
		}
		return []core.Stmt{&core.ExprStmt{X: core.MakeCall(c.Expr(c.F(n, "name")), args)}}, true
	case "revert_statement":
		return []core.Stmt{&core.Throw{X: c.Expr(c.F(n, "error"))}}, true
	case "assembly_statement":
		return nil, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "call_expression":
		var args []core.Expr
		for _, a := range c.KidsOf(n, "call_argument") {
			args = append(args, c.Expr(a))
		}
		return core.MakeCall(c.Callee(c.F(n, "function")), args), true
	case "call_argument":
		ks := c.Kids(n)
		if len(ks) > 0 {
			return c.Expr(ks[len(ks)-1]), true
		}
	case "array_access":
		return &core.Index{X: c.Expr(c.F(n, "base")), I: c.Expr(c.F(n, "index"))}, true
	case "member_expression":
		return &core.Member{X: c.Expr(c.F(n, "object")), Field: c.Text(c.F(n, "property"))}, true
	case "string_literal", "hex_string_literal", "unicode_string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "number_literal":
		return core.Num(c.Text(n)), true
	case "new_expression":
		return &core.Call{Name: []string{tsconv.TypeName(c.Text(c.F(n, "name")))}, New: true}, true
	case "inline_array_expression", "tuple_expression":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	}
	return nil, false
}
