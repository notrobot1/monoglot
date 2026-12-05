// Package lua registers the lua front-end.
package lua

import (
	"strings"

	grammar "github.com/tree-sitter-grammars/tree-sitter-lua/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for lua.
var Spec = &tsconv.Spec{
	Name:     "lua",
	Language: grammar.Language,
	Wrappers: nil,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
	Ops:      map[string]string{"..": "+", "~=": "!=", "//": "//"},
}

func init() {
	core.Register(core.Language{
		Name:       "lua",
		Aliases:    nil,
		Extensions: []string{".lua"},
		Filenames:  nil,
		Shebangs:   []string{"lua"},
		Parser:     Spec,
	})
}

func assign(c *tsconv.Conv, n *tsconv.Node, local bool) []core.Stmt {
	var targets []core.Expr
	var names []string
	if vl := c.KidOf(n, "variable_list"); vl != nil {
		for _, v := range c.Kids(vl) {
			targets = append(targets, c.Expr(v))
			names = append(names, c.Text(v))
		}
	}
	var vals []core.Expr
	if el := c.KidOf(n, "expression_list"); el != nil {
		vals = c.Exprs(c.Kids(el))
	}
	var val core.Expr
	if len(vals) == 1 {
		val = vals[0]
	} else if len(vals) > 1 {
		val = &core.List{Items: vals}
	}
	if call, ok := val.(*core.Call); ok && len(call.Name) == 1 && call.Name[0] == "require" && len(call.Args) == 1 {
		if l, ok := call.Args[0].(*core.Lit); ok {
			return []core.Stmt{&core.Import{Name: l.Value}}
		}
	}
	if local {
		return []core.Stmt{&core.VarInit{Names: names, Value: val}}
	}
	return []core.Stmt{&core.Assign{Targets: targets, Value: val}}
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "variable_declaration":
		if a := c.KidOf(n, "assignment_statement"); a != nil {
			return assign(c, a, true), true
		}
		var names []string
		for _, k := range c.Kids(n) {
			names = append(names, c.PatternNames(k)...)
		}
		return []core.Stmt{&core.VarInit{Names: names}}, true
	case "assignment_statement":
		return assign(c, n, false), true
	case "function_declaration":
		name := c.Text(c.F(n, "name"))
		if i := strings.LastIndexAny(name, ".:"); i >= 0 {
			name = name[i+1:]
		}
		f := &core.Func{Name: name, Params: c.Params(c.F(n, "parameters")), Body: c.Body(c.F(n, "body"))}
		return []core.Stmt{f}, true
	case "for_statement":
		cl := c.F(n, "clause")
		body := c.Body(c.F(n, "body"))
		if cl == nil {
			return nil, false
		}
		if cl.Kind() == "for_numeric_clause" {
			return []core.Stmt{&core.For{Vars: []string{c.Text(c.F(cl, "name"))}, Iter: &core.Binary{Op: "..", L: c.Expr(c.F(cl, "start")), R: c.Expr(c.F(cl, "end"))}, Body: body}}, true
		}
		var vars []string
		if vl := c.KidOf(cl, "variable_list"); vl != nil {
			for _, v := range c.Kids(vl) {
				if t := c.Text(v); t != "_" {
					vars = append(vars, t)
				}
			}
		}
		var it core.Expr
		if el := c.KidOf(cl, "expression_list"); el != nil {
			it = c.ValueOfKids(el)
		}
		// ipairs(xs) / pairs(xs): iteration over xs
		if call, ok := it.(*core.Call); ok && len(call.Name) == 1 && (call.Name[0] == "ipairs" || call.Name[0] == "pairs") && len(call.Args) == 1 {
			it = call.Args[0]
		}
		return []core.Stmt{&core.For{Vars: vars, Iter: it, Body: body}}, true
	case "goto_statement":
		if strings.Contains(c.Text(n), "continue") {
			return []core.Stmt{&core.Continue{}}, true
		}
		return []core.Stmt{&core.Keyword{Word: "GOTO"}}, true
	case "label_statement":
		return nil, true
	case "repeat_statement":
		return []core.Stmt{&core.While{Cond: &core.Unary{Op: "NOT", X: c.Expr(c.F(n, "condition"))}, Body: c.Body(c.F(n, "body")), Do: true}}, true
	case "return_statement":
		if el := c.KidOf(n, "expression_list"); el != nil {
			return []core.Stmt{&core.Return{X: c.ValueOfKids(el)}}, true
		}
		return []core.Stmt{&core.Return{}}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "function_call":
		args := c.Args(c.F(n, "arguments"))
		name := c.F(n, "name")
		if name != nil && name.Kind() == "method_index_expression" {
			return core.MakeCall(&core.Member{X: c.Expr(c.F(name, "table")), Field: c.Text(c.F(name, "method"))}, args), true
		}
		return core.MakeCall(c.Callee(name), args), true
	case "arguments":
		return nil, false
	case "dot_index_expression":
		return &core.Member{X: c.Expr(c.F(n, "table")), Field: c.Text(c.F(n, "field"))}, true
	case "bracket_index_expression":
		return &core.Index{X: c.Expr(c.F(n, "table")), I: c.Expr(c.F(n, "field"))}, true
	case "table_constructor":
		fields := c.KidsOf(n, "field")
		named := false
		for _, f := range fields {
			if c.F(f, "name") != nil {
				named = true
			}
		}
		if !named {
			var items []core.Expr
			for _, f := range fields {
				items = append(items, c.Expr(c.F(f, "value")))
			}
			return &core.List{Items: items}, true
		}
		m := &core.Map{}
		for _, f := range fields {
			var k core.Expr = &core.Opaque{}
			if nm := c.F(f, "name"); nm != nil {
				if nm.Kind() == "identifier" {
					k = core.Var(c.Text(nm))
				} else {
					k = c.Expr(nm)
				}
			}
			m.Pairs = append(m.Pairs, core.Pair{K: k, V: c.Expr(c.F(f, "value"))})
		}
		return m, true
	case "function_definition":
		return &core.Lambda{Params: c.Params(c.F(n, "parameters")), Body: c.Body(c.F(n, "body"))}, true
	case "string":
		if ct := c.F(n, "content"); ct != nil {
			return core.Str(c.Text(ct)), true
		}
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "binary_expression":
		op := c.Op(n)
		if s, ok := c.Spec.Ops[op]; ok {
			op = s
		}
		return &core.Binary{Op: core.NormOp(op), L: c.Expr(c.F(n, "left")), R: c.Expr(c.F(n, "right"))}, true
	case "vararg_expression":
		return core.Var("..."), true
	}
	return nil, false
}
