// Package c registers the C front-end.
package c

import (
	"regexp"
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-c/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for C.
var Spec = &tsconv.Spec{
	Name:     "c",
	Language: grammar.Language,
	Wrappers: []tsconv.Wrapper{{Prefix: "void " + tsconv.SnippetFunc + "(void) {\n", Suffix: "\n}\n"}},
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Prepare:  Prepare,
}

func init() {
	core.Register(core.Language{
		Name:       "c",
		Aliases:    []string{"c89", "c99", "c11"},
		Extensions: []string{".c", ".h", ".inc"},
		Parser:     Spec,
		Refine:     refine,
	})
}

var cppMarkers = regexp.MustCompile(`(?m)^\s*(template\s*<|namespace\s+\w+\s*\{|class\s+\w+[^;]*\{|(public|private|protected)\s*:|using\s+namespace\s)|\w::\w`)

// refine sends C++ headers that use the .h extension to the C++ front-end.
func refine(filename string, src []byte) string {
	if !strings.HasSuffix(strings.ToLower(filename), ".h") {
		return ""
	}
	head := src
	if len(head) > 64<<10 {
		head = head[:64<<10]
	}
	if cppMarkers.Match(head) {
		return "cpp"
	}
	return ""
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) { return Stmt(c, n) }
func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool)   { return Expr(c, n) }
