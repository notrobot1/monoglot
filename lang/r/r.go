// Package r registers the R front-end.
package r

import (
	grammar "github.com/r-lib/tree-sitter-r/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for r.
var Spec = &tsconv.Spec{
	Name:     "r",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
	Skip:     []string{"comma"},
}

func init() {
	core.Register(core.Language{
		Name:       "r",
		Aliases:    []string{"rlang"},
		Extensions: []string{".r", ".rprofile"},
		Filenames:  []string{".Rprofile"},
		Shebangs:   []string{"Rscript"},
		Parser:     Spec,
	})
}

func isAssignOp(op string) bool {
	return op == "<-" || op == "=" || op == "<<-" || op == "->" || op == "->>" || op == ":="
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "braced_expression":
		return c.BodyOf(c.FAll(n, "body")), true
	case "binary_operator":
		op := c.Op(n)
		if !isAssignOp(op) {
			return nil, false
		}
		lhs, rhs := c.F(n, "lhs"), c.F(n, "rhs")
		if op == "->" || op == "->>" {
			lhs, rhs = rhs, lhs
		}
		if rhs != nil && rhs.Kind() == "function_definition" {
			f := &core.Func{Name: c.Text(lhs), Params: c.Params(c.F(rhs, "parameters"))}
			f.Body = c.Body(c.F(rhs, "body"))
			return []core.Stmt{f}, true
		}
		return []core.Stmt{&core.Assign{Targets: []core.Expr{c.Expr(lhs)}, Value: c.Expr(rhs)}}, true
	case "call":
		fn := c.Text(c.F(n, "function"))
		args := c.Args(c.F(n, "arguments"))
		switch fn {
		case "library", "require", "requireNamespace", "source", "suppressPackageStartupMessages":
			var out []core.Stmt
			for _, a := range args {
				out = append(out, &core.Import{Name: core.IdentName(a) + litVal(a)})
			}
			return out, true
		case "return", "invisible":
			var x core.Expr
			if len(args) > 0 {
				x = args[0]
			}
			return []core.Stmt{&core.Return{X: x}}, true
		case "stop":
			var x core.Expr
			if len(args) > 0 {
				x = args[0]
			}
			return []core.Stmt{&core.Throw{X: x}}, true
		}
	case "next":
		return []core.Stmt{&core.Continue{}}, true
	case "break":
		return []core.Stmt{&core.Break{}}, true
	case "repeat_statement":
		return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: c.Body(c.F(n, "body"))}}, true
	case "identifier":
		switch c.Text(n) {
		case "next":
			return []core.Stmt{&core.Continue{}}, true
		case "break":
			return []core.Stmt{&core.Break{}}, true
		}
	}
	return nil, false
}

func litVal(e core.Expr) string {
	if l, ok := e.(*core.Lit); ok {
		return l.Value
	}
	return ""
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "extract_operator", "namespace_operator":
		return &core.Member{X: c.Expr(c.F(n, "lhs")), Field: c.Text(c.F(n, "rhs"))}, true
	case "function_definition":
		return &core.Lambda{Params: c.Params(c.F(n, "parameters")), Body: c.Body(c.F(n, "body"))}, true
	case "binary_operator":
		op := c.Op(n)
		if isAssignOp(op) {
			return &core.Binary{Op: ":=", L: c.Expr(c.F(n, "lhs")), R: c.Expr(c.F(n, "rhs"))}, true
		}
		if op == "|>" || op == "%>%" {
			rhs := c.Expr(c.F(n, "rhs"))
			if call, ok := rhs.(*core.Call); ok {
				call.Args = append([]core.Expr{c.Expr(c.F(n, "lhs"))}, call.Args...)
				return call, true
			}
		}
		return &core.Binary{Op: core.NormOp(op), L: c.Expr(c.F(n, "lhs")), R: c.Expr(c.F(n, "rhs"))}, true
	case "subset", "subset2":
		return &core.Index{X: c.Expr(c.F(n, "function")), I: firstArg(c, c.F(n, "arguments"))}, true
	case "float", "integer", "complex":
		return core.Num(c.Text(n)), true
	case "braced_expression":
		ks := c.FAll(n, "body")
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	}
	return nil, false
}

func firstArg(c *tsconv.Conv, n *tsconv.Node) core.Expr {
	as := c.Args(n)
	if len(as) == 1 {
		return as[0]
	}
	return &core.List{Items: as}
}
