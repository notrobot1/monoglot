// Package csharp registers the csharp front-end.
package csharp

import (
	grammar "github.com/tree-sitter/tree-sitter-c-sharp/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for csharp.
var Spec = &tsconv.Spec{
	Name:     "csharp",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "void "+tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "csharp",
		Aliases:    []string{"c#", "cs"},
		Extensions: []string{".cs", ".csx"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	return nil, false
}
