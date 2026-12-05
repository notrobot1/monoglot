// Package rust registers the Rust front-end.
package rust

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-rust/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for rust.
var Spec = &tsconv.Spec{
	Name:     "rust",
	Language: grammar.Language,
	Wrappers: []tsconv.Wrapper{{Prefix: "impl " + tsconv.SnippetClass + " {\n", Suffix: "\n}\n"}, {Prefix: "fn " + tsconv.SnippetFunc + "() {\n", Suffix: "\n}\n"}},
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "rust",
		Aliases:    []string{"rs"},
		Extensions: []string{".rs"},
		Parser:     Spec,
	})
}

// isExprNode reports whether a block child is an expression (the block's
// value when it is the last child) rather than a statement.
func isExprNode(k string) bool {
	if strings.HasSuffix(k, "_statement") || strings.HasSuffix(k, "_item") || strings.HasSuffix(k, "_declaration") || k == "line_comment" || k == "block_comment" || k == "attribute_item" {
		return false
	}
	return true
}

// fnBody converts a function body block: a trailing expression without a
// semicolon is the return value.
func fnBody(c *tsconv.Conv, b *tsconv.Node) []core.Stmt {
	if b == nil {
		return nil
	}
	ks := c.Kids(b)
	if len(ks) == 0 {
		return nil
	}
	last := ks[len(ks)-1]
	if !isExprNode(last.Kind()) {
		return c.BodyOf(ks)
	}
	return c.TailBody(ks)
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "function_item":
		f := c.Func(n)
		f.Body = fnBody(c, c.F(n, "body"))
		return []core.Stmt{f}, true
	case "impl_item":
		cl := &core.Class{Name: tsconv.TypeName(c.Text(c.F(n, "type")))}
		if b := c.F(n, "body"); b != nil {
			cl.Body = c.ClassBody(b)
		}
		return []core.Stmt{cl}, true
	case "mod_item":
		if b := c.F(n, "body"); b != nil {
			return c.Body(b), true
		}
		return nil, true
	case "macro_definition", "type_item", "function_signature_item", "foreign_mod_item":
		return nil, true
	case "if_expression":
		// if let Some(x) = opt { } -> IF opt
		return nil, false
	case "let_declaration":
		var v core.Expr
		if x := c.F(n, "value"); x != nil {
			v = c.Expr(x)
		}
		names := c.PatternNames(c.F(n, "pattern"))
		var keep []string
		for _, nm := range names {
			if nm != "mut" && nm != "ref" {
				keep = append(keep, nm)
			}
		}
		return []core.Stmt{&core.VarInit{Names: keep, Value: v}}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "macro_invocation":
		name := c.Text(c.F(n, "macro"))
		tt := c.KidOf(n, "token_tree")
		return &core.Call{Name: []string{strings.TrimSuffix(name, "!")}, Args: macroArgs(c, tt)}, true
	case "closure_expression":
		l := &core.Lambda{Params: c.PatternNames(c.F(n, "parameters"))}
		if p := c.F(n, "parameters"); p != nil {
			l.Params = nil
			for _, x := range c.Kids(p) {
				l.Params = append(l.Params, c.PatternNames(x)...)
			}
		}
		if b := c.F(n, "body"); b != nil {
			if b.Kind() == "block" {
				l.Body = fnBody(c, b)
			} else {
				l.Body = []core.Stmt{&core.Return{X: c.Expr(b)}}
			}
		}
		return l, true
	case "scoped_identifier":
		parts := strings.Split(c.Text(n), "::")
		var e core.Expr = core.Var(parts[0])
		for _, p := range parts[1:] {
			e = &core.Member{X: e, Field: p}
		}
		return e, true
	case "reference_expression", "try_expression", "unary_expression":
		if n.Kind() == "unary_expression" && strings.HasPrefix(strings.TrimSpace(c.Text(n)), "!") {
			return &core.Unary{Op: "NOT", X: c.Expr(c.Kids(n)[len(c.Kids(n))-1])}, true
		}
		if n.Kind() == "unary_expression" && strings.HasPrefix(strings.TrimSpace(c.Text(n)), "-") {
			return &core.Unary{Op: "-", X: c.Expr(c.Kids(n)[len(c.Kids(n))-1])}, true
		}
		ks := c.Kids(n)
		if len(ks) > 0 {
			return c.Expr(ks[len(ks)-1]), true
		}
	case "block":
		ks := c.Kids(n)
		if len(ks) == 1 && isExprNode(ks[0].Kind()) {
			return c.Expr(ks[0]), true
		}
		return &core.Lambda{Body: fnBody(c, n)}, true
	case "unit_expression":
		return core.Nil(), true
	}
	return nil, false
}

// macroArgs splits a token tree at top-level commas and rebuilds simple
// expressions (names, member chains, literals).
func macroArgs(c *tsconv.Conv, tt *tsconv.Node) []core.Expr {
	if tt == nil {
		return nil
	}
	var out []core.Expr
	var cur []*tsconv.Node
	flush := func() {
		if len(cur) == 0 {
			return
		}
		out = append(out, tokens(c, cur))
		cur = nil
	}
	all := c.All(tt)
	for i, ch := range all {
		if i == 0 || i == len(all)-1 {
			continue // brackets
		}
		if !ch.IsNamed() && ch.Kind() == "," {
			flush()
			continue
		}
		cur = append(cur, ch)
	}
	flush()
	return out
}

func tokens(c *tsconv.Conv, ts []*tsconv.Node) core.Expr {
	if len(ts) == 1 {
		return c.Expr(ts[0])
	}
	// a.b.c
	ok := true
	for i, t := range ts {
		if i%2 == 0 && t.Kind() != "identifier" && t.Kind() != "self" {
			ok = false
		}
		if i%2 == 1 && t.Kind() != "." {
			ok = false
		}
	}
	if ok && len(ts)%2 == 1 {
		var e core.Expr = c.Expr(ts[0])
		for i := 2; i < len(ts); i += 2 {
			e = &core.Member{X: e, Field: c.Text(ts[i])}
		}
		return e
	}
	// fall back to the first meaningful token
	for _, t := range ts {
		if t.IsNamed() {
			return c.Expr(t)
		}
	}
	return &core.Opaque{}
}
