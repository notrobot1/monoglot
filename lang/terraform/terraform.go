// Package terraform registers the Terraform / HCL front-end.
package terraform

import (
	"strings"

	grammar "github.com/tree-sitter-grammars/tree-sitter-hcl/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for terraform.
var Spec = &tsconv.Spec{
	Name:     "terraform",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "terraform",
		Aliases:    []string{"hcl", "tf"},
		Extensions: []string{".tf", ".tfvars", ".hcl", ".nomad"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "config_file", "body":
		return c.BodyOf(c.Kids(n)), true
	case "block":
		b := &core.Block{}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "identifier":
				if b.Kind == "" {
					b.Kind = strings.ToUpper(c.Text(k))
				} else {
					b.Labels = append(b.Labels, core.Str(c.Text(k)))
				}
			case "string_lit":
				b.Labels = append(b.Labels, core.Str(tsconv.Unquote(c.Text(k))))
			case "body":
				b.Body = c.Body(k)
			}
		}
		return []core.Stmt{b}, true
	case "attribute":
		ks := c.Kids(n)
		if len(ks) >= 2 {
			return []core.Stmt{&core.VarInit{Names: []string{c.Text(ks[0])}, Value: c.Expr(ks[len(ks)-1])}}, true
		}
	case "block_start", "block_end":
		return nil, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "expression":
		// expr_term followed by get_attr / index / splat
		var acc core.Expr
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "get_attr":
				acc = &core.Member{X: acc, Field: c.Text(c.KidOf(k, "identifier"))}
			case "index", "new_index", "legacy_index":
				acc = &core.Index{X: acc, I: c.ValueOfKids(k)}
			case "splat", "attr_splat", "full_splat":
			default:
				acc = c.Expr(k)
			}
		}
		if acc == nil {
			return &core.Opaque{}, true
		}
		return acc, true
	case "literal_value", "expr_term", "collection_value":
		if ks := c.Kids(n); len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	case "variable_expr":
		return core.Var(c.Text(n)), true
	case "string_lit", "template_expr", "quoted_template", "heredoc_template":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "numeric_lit":
		return core.Num(c.Text(n)), true
	case "bool_lit":
		return core.Bool(c.Text(n)), true
	case "null_lit":
		return core.Nil(), true
	case "function_call":
		name := c.Text(c.KidOf(n, "identifier"))
		var args []core.Expr
		if a := c.KidOf(n, "function_arguments"); a != nil {
			args = c.Exprs(c.Kids(a))
		}
		return &core.Call{Name: strings.Split(name, "::"), Args: args}, true
	case "tuple":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "object":
		m := &core.Map{}
		for _, el := range c.KidsOf(n, "object_elem") {
			k := c.F(el, "key")
			v := c.F(el, "val")
			m.Pairs = append(m.Pairs, core.Pair{K: core.Var(strings.Trim(c.Text(k), "\"")), V: c.Expr(v)})
		}
		return m, true
	case "conditional":
		ks := c.Kids(n)
		if len(ks) == 3 {
			return &core.Ternary{C: c.Expr(ks[0]), A: c.Expr(ks[1]), B: c.Expr(ks[2])}, true
		}
	case "binary_operation", "unary_operation", "operation":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	case "for_expr", "for_tuple_expr", "for_object_expr":
		return &core.List{Items: []core.Expr{&core.Opaque{}}}, true
	}
	return nil, false
}
