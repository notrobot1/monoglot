// Package typescript registers the typescript front-end.
package typescript

import (
	grammar "github.com/tree-sitter/tree-sitter-typescript/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/lang/javascript"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for typescript.
var Spec = &tsconv.Spec{
	Name:     "typescript",
	Language: grammar.LanguageTypescript,
	Wrappers: tsconv.ClassWrappers("class", tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "typescript",
		Aliases:    []string{"ts"},
		Extensions: []string{".ts", ".mts", ".cts"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "property_signature":
		return []core.Stmt{&core.Field{Name: c.DeclName(c.F(n, "name"))}}, true
	case "method_signature", "abstract_method_signature":
		return []core.Stmt{&core.Func{Name: c.DeclName(c.F(n, "name")), Params: c.Params(c.F(n, "parameters"))}}, true
	case "type_alias_declaration", "ambient_declaration", "index_signature":
		return nil, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) { return javascript.Expr(c, n) }
