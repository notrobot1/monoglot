// Package objc registers the objc front-end.
package objc

import (
	"strings"

	grammar "github.com/tree-sitter-grammars/tree-sitter-objc/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for objc.
var Spec = &tsconv.Spec{
	Name:     "objc",
	Language: grammar.Language,
	Wrappers: []tsconv.Wrapper{{Prefix: "@implementation " + tsconv.SnippetClass + "\n", Suffix: "\n@end\n"}, {Prefix: "void " + tsconv.SnippetFunc + "(void) {\n", Suffix: "\n}\n"}},
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "objc",
		Aliases:    []string{"objective-c", "objectivec"},
		Extensions: []string{".m", ".mm"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func selectorName(c *tsconv.Conv, n *tsconv.Node) string {
	for _, k := range c.Kids(n) {
		if k.Kind() == "identifier" || k.Kind() == "field_identifier" {
			return c.Text(k)
		}
	}
	return ""
}

func method(c *tsconv.Conv, n *tsconv.Node) *core.Func {
	f := &core.Func{Name: selectorName(c, n)}
	for _, p := range c.KidsOf(n, "method_parameter") {
		ids := c.KidsOf(p, "identifier")
		if len(ids) > 0 {
			f.Params = append(f.Params, c.Text(ids[len(ids)-1]))
		}
	}
	if b := c.KidOf(n, "compound_statement"); b != nil {
		f.Body = c.Body(b)
	}
	return f
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "class_interface", "protocol_declaration", "category_interface":
		cl := &core.Class{Name: selectorName(c, n)}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "property_declaration":
				if d := c.Find(k, "identifier", "field_identifier"); d != nil {
					ids := c.PatternNames(c.KidOf(k, "struct_declaration", "field_declaration"))
					if len(ids) > 0 {
						cl.Body = append(cl.Body, &core.Field{Name: ids[len(ids)-1]})
					}
				}
			case "instance_variables":
				for _, iv := range c.Kids(k) {
					for _, nm := range c.PatternNames(iv) {
						cl.Body = append(cl.Body, &core.Field{Name: nm})
					}
				}
			}
		}
		if n.Kind() == "protocol_declaration" {
			for _, md := range c.KidsOf(n, "method_declaration") {
				cl.Body = append(cl.Body, method(c, md))
			}
		}
		return []core.Stmt{cl}, true
	case "class_implementation", "category_implementation":
		cl := &core.Class{Name: selectorName(c, n)}
		for _, k := range c.Kids(n) {
			if k.Kind() == "implementation_definition" {
				for _, m := range c.Kids(k) {
					cl.Body = append(cl.Body, c.Stmt(m)...)
				}
			}
		}
		return []core.Stmt{cl}, true
	case "method_definition":
		return []core.Stmt{method(c, n)}, true
	case "method_declaration", "class_forward_declaration", "property_implementation":
		return nil, true
	case "for_statement":
		if c.F(n, "initializer") != nil || c.F(n, "condition") != nil || c.F(n, "update") != nil {
			return nil, false
		}
		var rest []*tsconv.Node
		var body *tsconv.Node
		for _, k := range c.Kids(n) {
			if k.Kind() == "compound_statement" || k.Kind() == "expression_statement" {
				body = k
				continue
			}
			if strings.Contains(k.Kind(), "type") {
				continue
			}
			rest = append(rest, k)
		}
		if len(rest) < 2 {
			return nil, false
		}
		return []core.Stmt{&core.For{Vars: c.PatternNames(rest[0]), Iter: c.Expr(rest[len(rest)-1]), Body: c.Body(body)}}, true
	case "autorelease_pool_statement", "synchronized_statement":
		if b := c.KidOf(n, "compound_statement"); b != nil {
			return c.Body(b), true
		}
	case "throw_statement", "objc_throw_statement":
		return []core.Stmt{&core.Throw{X: c.ValueOfKids(n)}}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "message_expression":
		recv := c.F(n, "receiver")
		methods := c.FAll(n, "method")
		var args []core.Expr
		for i := uint(0); i < n.ChildCount(); i++ {
			ch := n.Child(i)
			f := n.FieldNameForChild(uint32(i))
			if !ch.IsNamed() || f == "receiver" || f == "method" || c.IsComment(ch) {
				continue
			}
			args = append(args, c.Expr(ch))
		}
		name := ""
		if len(methods) > 0 {
			name = c.Text(methods[0])
		}
		return core.MakeCall(&core.Member{X: c.Expr(recv), Field: name}, args), true
	case "string_literal", "string_expression":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "number_expression", "boolean_expression":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	case "array_expression", "array_literal":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "dictionary_expression", "dictionary_literal":
		m := &core.Map{}
		for _, p := range c.Kids(n) {
			ks := c.Kids(p)
			if len(ks) == 2 {
				m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(ks[0]), V: c.Expr(ks[1])})
			}
		}
		return m, true
	case "selector_expression", "encode_expression", "protocol_expression":
		return core.Str(c.Text(n)), true
	case "block_literal", "block_expression":
		return c.Lambda(n), true
	case "self", "super":
		return &core.Self{}, true
	case "nil":
		return core.Nil(), true
	case "YES", "NO":
		return core.Bool(map[string]string{"YES": "true", "NO": "false"}[n.Kind()]), true
	}
	return nil, false
}
