// Package python registers the python front-end.
package python

import (
	grammar "github.com/tree-sitter/tree-sitter-python/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for python.
var Spec = &tsconv.Spec{
	Name:     "python",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "python",
		Aliases:    []string{"py", "python3"},
		Extensions: []string{".py", ".pyw", ".pyi"},
		Filenames:  nil,
		Shebangs:   []string{"python"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "slice":
		var lo, hi core.Expr = core.Num("0"), core.Var("len")
		ks := c.All(n)
		seenColon := false
		for _, k := range ks {
			if !k.IsNamed() {
				if k.Kind() == ":" {
					if seenColon {
						break
					}
					seenColon = true
				}
				continue
			}
			if !seenColon {
				lo = c.Expr(k)
			} else {
				hi = c.Expr(k)
			}
		}
		return &core.Binary{Op: "..", L: lo, R: hi}, true
	case "generator_expression", "list_comprehension", "set_comprehension", "dictionary_comprehension":
		// [f(x) for x in xs if c] -> CALL map(LAMBDA(x) => f(x), xs)
		body := c.F(n, "body")
		fc := c.KidOf(n, "for_in_clause")
		if body == nil || fc == nil {
			return nil, false
		}
		var iter core.Expr = c.Expr(c.F(fc, "right"))
		if ic := c.KidOf(n, "if_clause"); ic != nil {
			if ks := c.Kids(ic); len(ks) > 0 {
				iter = &core.Call{Name: []string{"filter"}, Args: []core.Expr{&core.Lambda{Params: c.PatternNames(c.F(fc, "left")), Body: []core.Stmt{&core.Return{X: c.Expr(ks[0])}}}, iter}}
			}
		}
		var bx core.Expr
		if body.Kind() == "pair" {
			bx = &core.Map{Pairs: []core.Pair{{K: c.Expr(c.F(body, "key")), V: c.Expr(c.F(body, "value"))}}}
		} else {
			bx = c.Expr(body)
		}
		return &core.Call{Name: []string{"map"}, Args: []core.Expr{&core.Lambda{Params: c.PatternNames(c.F(fc, "left")), Body: []core.Stmt{&core.Return{X: bx}}}, iter}}, true
	case "conditional_expression":
		// a if c else b
		ks := c.Kids(n)
		if len(ks) == 3 {
			return &core.Ternary{C: c.Expr(ks[1]), A: c.Expr(ks[0]), B: c.Expr(ks[2])}, true
		}
	case "concatenated_string", "string":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "lambda":
		l := &core.Lambda{}
		if p := c.F(n, "parameters"); p != nil {
			l.Params = c.Params(p)
		}
		l.Body = []core.Stmt{&core.Return{X: c.Expr(c.F(n, "body"))}}
		return l, true
	case "not_operator":
		return &core.Unary{Op: "NOT", X: c.Expr(c.F(n, "argument"))}, true
	}
	return nil, false
}
