// Package javascript registers the javascript front-end.
package javascript

import (
	grammar "github.com/tree-sitter/tree-sitter-javascript/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for javascript.
var Spec = &tsconv.Spec{
	Name:     "javascript",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "javascript",
		Aliases:    []string{"js", "node", "jsx"},
		Extensions: []string{".js", ".mjs", ".cjs", ".jsx"},
		Filenames:  nil,
		Shebangs:   []string{"node"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) { return Expr(c, n) }

// Expr handles JSX and is shared with TypeScript / TSX.
func Expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "jsx_element", "jsx_self_closing_element":
		open := n
		if o := c.F(n, "open_tag"); o != nil {
			open = o
		}
		call := &core.Call{Name: []string{c.Text(c.F(open, "name"))}, New: true}
		if call.Name[0] == "" {
			call.Name[0] = "Fragment"
		}
		for _, a := range c.FAll(open, "attribute") {
			ks := c.Kids(a)
			if len(ks) >= 2 {
				call.Args = append(call.Args, c.Expr(ks[len(ks)-1]))
			} else if len(ks) == 1 && a.Kind() == "jsx_expression" {
				call.Args = append(call.Args, c.Expr(ks[0]))
			}
		}
		for _, ch := range c.Kids(n) {
			switch ch.Kind() {
			case "jsx_element", "jsx_self_closing_element", "jsx_expression":
				call.Args = append(call.Args, c.Expr(ch))
			}
		}
		return call, true
	case "jsx_fragment":
		call := &core.Call{Name: []string{"Fragment"}, New: true}
		for _, ch := range c.Kids(n) {
			if ch.Kind() != "jsx_text" {
				call.Args = append(call.Args, c.Expr(ch))
			}
		}
		return call, true
	case "jsx_expression":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		return &core.Opaque{}, true
	case "jsx_text", "template_string":
		return core.Str(c.Text(n)), true
	}
	return nil, false
}
