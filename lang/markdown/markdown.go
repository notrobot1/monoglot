// Package markdown registers the Markdown front-end. Headings become
// sections and fenced code blocks are converted with the language named in
// their info string (```go, ```python, ...), so documentation yields the
// same pseudocode as the source files it quotes. Prose is dropped.
package markdown

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/markdown"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for markdown.
var Spec = &tsconv.Spec{
	Name:     "markdown",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt},
}

func init() {
	core.Register(core.Language{
		Name:       "markdown",
		Aliases:    []string{"md"},
		Extensions: []string{".md", ".markdown", ".mdown", ".mkd"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "document":
		return c.BodyOf(c.Kids(n)), true
	case "section":
		b := &core.Block{Kind: "SECTION"}
		for _, k := range c.Kids(n) {
			if k.Kind() == "atx_heading" || k.Kind() == "setext_heading" {
				if h := c.F(k, "heading_content"); h != nil {
					b.Labels = []core.Expr{core.Str(strings.TrimSpace(c.Text(h)))}
				} else if p := c.KidOf(k, "paragraph"); p != nil {
					b.Labels = []core.Expr{core.Str(strings.TrimSpace(c.Text(p)))}
				}
				continue
			}
			b.Body = append(b.Body, c.Stmt(k)...)
		}
		return []core.Stmt{b}, true
	case "fenced_code_block":
		lang := ""
		if is := c.KidOf(n, "info_string"); is != nil {
			if l := c.KidOf(is, "language"); l != nil {
				lang = c.Text(l)
			} else {
				lang = strings.Fields(c.Text(is) + " x")[0]
			}
		}
		content := ""
		if cc := c.KidOf(n, "code_fence_content"); cc != nil {
			content = c.Text(cc)
		}
		b := &core.Block{Kind: "CODE"}
		if lang != "" {
			b.Labels = []core.Expr{core.Str(lang)}
			if l, ok := core.Lookup(lang); ok && l.Name != "markdown" {
				if m, err := l.Parser.Parse([]byte(dedent(content))); err == nil && m != nil {
					b.Body = m.Body
				}
			}
		}
		return []core.Stmt{b}, true
	case "indented_code_block":
		return []core.Stmt{&core.Block{Kind: "CODE"}}, true
	case "paragraph", "atx_heading", "setext_heading", "thematic_break", "block_quote", "list", "html_block", "link_reference_definition", "pipe_table", "minus_metadata", "plus_metadata":
		return nil, true
	}
	return nil, false
}

// dedent removes the common leading indentation (code inside list items).
func dedent(s string) string {
	lines := strings.Split(s, "\n")
	min := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if min < 0 || n < min {
			min = n
		}
	}
	if min <= 0 {
		return s
	}
	for i, l := range lines {
		if len(l) >= min {
			lines[i] = l[min:]
		}
	}
	return strings.Join(lines, "\n")
}
