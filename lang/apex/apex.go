// Package apex registers the apex front-end.
package apex

import (
	grammar "github.com/notrobot1/monoglot/internal/grammars/apex"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for apex.
var Spec = &tsconv.Spec{
	Name:     "apex",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "void "+tsconv.SnippetFunc+"()"),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "apex",
		Aliases:    []string{"salesforce"},
		Extensions: []string{".cls", ".trigger", ".apex"},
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
