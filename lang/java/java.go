// Package java registers the java front-end.
package java

import (
	grammar "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for java.
var Spec = &tsconv.Spec{
	Name:     "java",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "void "+tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  false,
}

func init() {
	core.Register(core.Language{
		Name:       "java",
		Aliases:    nil,
		Extensions: []string{".java"},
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
