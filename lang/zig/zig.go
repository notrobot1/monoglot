// Package zig registers the Zig front-end.
package zig

import (
	"strings"

	grammar "github.com/tree-sitter-grammars/tree-sitter-zig/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for zig.
var Spec = &tsconv.Spec{
	Name:     "zig",
	Language: grammar.Language,
	Wrappers: []tsconv.Wrapper{{Prefix: "fn " + tsconv.SnippetFunc + "() void {\n", Suffix: "\n}\n"}},
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Ops:      map[string]string{"++": "+", "orelse": "??"},
}

func init() {
	core.Register(core.Language{
		Name:       "zig",
		Extensions: []string{".zig", ".zon"},
		Parser:     Spec,
	})
}

func isTypeNode(k string) bool {
	return strings.Contains(k, "type") || k == "builtin_type"
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "variable_declaration":
		text := strings.TrimSpace(c.Text(n))
		decl := false
		for _, kw := range []string{"const ", "var ", "pub ", "export ", "extern ", "threadlocal ", "comptime "} {
			if strings.HasPrefix(text, kw) {
				decl = true
			}
		}
		ks := c.Kids(n)
		if len(ks) == 0 {
			return nil, true
		}
		name := c.Text(ks[0])
		var val *tsconv.Node
		for _, k := range ks[1:] {
			if f := fieldOf(n, k); f == "type" {
				continue
			}
			val = k
		}
		if !decl {
			op := "="
			for _, ch := range c.All(n) {
				if !ch.IsNamed() && strings.HasSuffix(ch.Kind(), "=") {
					op = ch.Kind()
				}
			}
			return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(ks[0])}, op, c.Expr(val))}, true
		}
		if val != nil {
			switch val.Kind() {
			case "struct_declaration", "enum_declaration", "union_declaration", "opaque_declaration":
				cl := &core.Class{Name: name}
				for _, m := range c.Kids(val) {
					if m.Kind() == "container_field" {
						nm := c.F(m, "name")
						if nm == nil {
							nm = c.Kids(m)[0]
						}
						cl.Body = append(cl.Body, &core.Field{Name: c.Text(nm)})
						continue
					}
					cl.Body = append(cl.Body, c.Stmt(m)...)
				}
				return []core.Stmt{cl}, true
			case "builtin_function":
				if strings.HasPrefix(c.Text(val), "@import") {
					return []core.Stmt{&core.Import{Name: tsconv.Unquote(c.Text(c.Find(val, "string")))}}, true
				}
			}
		}
		return []core.Stmt{&core.VarInit{Names: []string{name}, Value: c.Expr(val)}}, true
	case "for_statement":
		var iters []*tsconv.Node
		var vars []string
		var body []core.Stmt
		for _, k := range c.Kids(n) {
			switch {
			case k.Kind() == "payload":
				for _, id := range c.Kids(k) {
					vars = append(vars, c.Text(id))
				}
			case fieldOf(n, k) == "body":
				body = c.Body(k)
			case k.Kind() == "else_clause":
			default:
				iters = append(iters, k)
			}
		}
		var it core.Expr
		if len(iters) == 1 {
			it = c.Expr(iters[0])
		} else {
			it = &core.List{Items: c.Exprs(iters)}
		}
		return []core.Stmt{&core.For{Vars: vars, Iter: it, Body: body}}, true
	case "while_statement":
		body := c.Body(c.F(n, "body"))
		if cont := c.F(n, "continue"); cont != nil {
			body = append(body, c.ExprAsStmt(cont)...)
		}
		return []core.Stmt{&core.While{Cond: c.Expr(c.F(n, "condition")), Body: body}}, true
	case "block_expression", "labeled_statement":
		return c.BodyOf(c.Kids(n)), true
	case "test_declaration":
		f := &core.Func{Name: "test"}
		if b := c.KidOf(n, "block"); b != nil {
			f.Body = c.Body(b)
		}
		return []core.Stmt{f}, true
	case "defer_statement", "errdefer_statement":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			for _, s := range c.Stmt(k) {
				if es, ok := s.(*core.ExprStmt); ok {
					out = append(out, &core.Keyword{Word: "DEFER", X: es.X})
				}
			}
		}
		return out, true
	}
	return nil, false
}

func fieldOf(parent, child *tsconv.Node) string {
	for i := uint(0); i < parent.ChildCount(); i++ {
		if parent.Child(i).Id() == child.Id() {
			return parent.FieldNameForChild(uint32(i))
		}
	}
	return ""
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "call_expression":
		fn := c.F(n, "function")
		var args []core.Expr
		for _, k := range c.Kids(n) {
			if fn != nil && k.Id() == fn.Id() {
				continue
			}
			args = append(args, c.Expr(k))
		}
		return core.MakeCall(c.Callee(fn), args), true
	case "builtin_function":
		name := strings.TrimPrefix(c.Text(c.KidOf(n, "builtin_identifier")), "@")
		var args []core.Expr
		if a := c.KidOf(n, "arguments"); a != nil {
			args = c.Exprs(c.Kids(a))
		}
		return &core.Call{Name: []string{name}, Args: args}, true
	case "anonymous_struct_initializer", "initializer_list":
		if il := c.KidOf(n, "initializer_list"); il != nil {
			return c.Expr(il), true
		}
		var items []core.Expr
		var m core.Map
		for _, k := range c.Kids(n) {
			if k.Kind() == "field_initializer" || k.Kind() == "assignment_expression" {
				ks := c.Kids(k)
				if len(ks) == 2 {
					m.Pairs = append(m.Pairs, core.Pair{K: core.Var(strings.TrimPrefix(c.Text(ks[0]), ".")), V: c.Expr(ks[1])})
					continue
				}
			}
			items = append(items, c.Expr(k))
		}
		if len(m.Pairs) > 0 {
			return &m, true
		}
		return &core.List{Items: items}, true
	case "struct_initializer":
		var t string
		var args []core.Expr
		for _, k := range c.Kids(n) {
			if k.Kind() == "initializer_list" {
				if m, ok := c.Expr(k).(*core.Map); ok {
					for _, p := range m.Pairs {
						args = append(args, p.V)
					}
				}
				continue
			}
			t = tsconv.TypeName(c.Text(k))
		}
		return &core.Call{Name: []string{t}, Args: args, New: true}, true
	case "field_expression":
		return &core.Member{X: c.Expr(c.F(n, "object")), Field: c.Text(c.F(n, "member"))}, true
	case "string", "multiline_string", "character":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "integer", "float":
		return core.Num(c.Text(n)), true
	case "try_expression", "comptime_expression", "nosuspend_expression":
		if ks := c.Kids(n); len(ks) > 0 {
			return c.Expr(ks[len(ks)-1]), true
		}
	case "if_expression":
		return c.Ternary(n), true
	}
	return nil, false
}
