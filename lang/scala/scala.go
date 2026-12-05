// Package scala registers the scala front-end.
package scala

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-scala/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for scala.
var Spec = &tsconv.Spec{
	Name:     "scala",
	Language: grammar.Language,
	Wrappers: tsconv.ClassWrappers("class", "def "+tsconv.SnippetFunc+"(): Unit ="),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  false,
}

func init() {
	core.Register(core.Language{
		Name:       "scala",
		Aliases:    []string{"sc"},
		Extensions: []string{".scala", ".sc", ".sbt"},
		Filenames:  nil,
		Shebangs:   nil,
		Parser:     Spec,
	})
}

func tail(c *tsconv.Conv, b *tsconv.Node) []core.Stmt {
	if b == nil {
		return nil
	}
	if b.Kind() == "block" || b.Kind() == "indented_block" {
		return c.TailBody(c.Kids(b))
	}
	return c.TailBody([]*tsconv.Node{b})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "package_clause":
		if b := c.F(n, "body"); b != nil {
			return c.Body(b), true
		}
		return nil, true
	case "import_declaration":
		return []core.Stmt{&core.Import{Name: strings.TrimSpace(strings.TrimPrefix(c.Text(n), "import"))}}, true
	case "function_definition":
		f := &core.Func{Name: c.Text(c.F(n, "name"))}
		for _, ps := range c.FAll(n, "parameters") {
			f.Params = append(f.Params, c.Params(ps)...)
		}
		f.Body = tail(c, c.F(n, "body"))
		return []core.Stmt{f}, true
	case "function_declaration":
		return nil, true
	case "class_definition", "object_definition", "trait_definition", "enum_definition":
		cl := &core.Class{Name: c.Text(c.F(n, "name"))}
		for _, cp := range c.FAll(n, "class_parameters") {
			for _, p := range c.KidsOf(cp, "class_parameter") {
				cl.Body = append(cl.Body, &core.Field{Name: c.Text(c.F(p, "name"))})
			}
		}
		if b := c.F(n, "body"); b != nil {
			cl.Body = append(cl.Body, c.ClassBody(b)...)
		}
		return []core.Stmt{cl}, true
	case "template_body":
		return c.BodyOf(c.Kids(n)), true
	case "for_expression":
		en := c.F(n, "enumerators")
		if en != nil && en.Kind() != "enumerators" {
			en = c.KidOf(n, "enumerators")
		}
		body := c.Body(c.F(n, "body"))
		var loop *core.For
		var outer core.Stmt
		var guards []core.Expr
		if en != nil {
			for _, e := range c.Kids(en) {
				if e.Kind() == "guard" {
					guards = append(guards, c.ValueOfKids(e))
					continue
				}
				ks := c.Kids(e)
				if len(ks) < 2 {
					continue
				}
				f := &core.For{Vars: c.PatternNames(ks[0]), Iter: c.Expr(ks[len(ks)-1])}
				if loop == nil {
					outer = f
				} else {
					loop.Body = []core.Stmt{f}
				}
				loop = f
			}
		}
		if loop == nil {
			return nil, false
		}
		for i := len(guards) - 1; i >= 0; i-- {
			body = []core.Stmt{&core.If{Branches: []core.Branch{{Cond: guards[i], Body: body}}}}
		}
		loop.Body = body
		return []core.Stmt{outer}, true
	case "infix_expression":
		op := c.Op(n)
		if op == "+=" || op == "-=" || op == "*=" || op == "/=" || op == "++=" {
			return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(c.F(n, "left"))}, op, c.Expr(c.F(n, "right")))}, true
		}
	case "match_expression":
		s := &core.Switch{Subject: c.Expr(c.F(n, "value"))}
		for _, cc := range c.FindAllKind(c.F(n, "body"), "case_clause") {
			pat := c.F(cc, "pattern")
			var body []core.Stmt
			if b := c.F(cc, "body"); b != nil {
				body = c.BodyOf(c.Kids(b))
				if len(body) == 0 {
					body = c.Stmt(b)
				}
			}
			if pat != nil && c.Text(pat) == "_" {
				s.HasDef = true
				s.Default = body
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: []core.Expr{c.Expr(pat)}, Body: body})
		}
		return []core.Stmt{s}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "infix_expression":
		op := c.Op(n)
		l, r := c.Expr(c.F(n, "left")), c.Expr(c.F(n, "right"))
		if isWord(op) && op != "max" {
			// a map f  ==  a.map(f)
			return core.MakeCall(&core.Member{X: l, Field: op}, []core.Expr{r}), true
		}
		return &core.Binary{Op: core.NormOp(op), L: l, R: r}, true
	case "field_expression":
		return &core.Member{X: c.Expr(c.F(n, "value")), Field: c.Text(c.F(n, "field"))}, true
	case "call_expression":
		args := c.Args(c.F(n, "arguments"))
		return core.MakeCall(c.Callee(c.F(n, "function")), args), true
	case "string", "interpolated_string_expression", "character_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "if_expression":
		return c.Ternary(n), true
	case "instance_expression":
		var args []core.Expr
		if a := c.F(n, "arguments"); a != nil {
			args = c.Args(a)
		}
		var t string
		for _, k := range c.Kids(n) {
			if strings.Contains(k.Kind(), "type") {
				t = tsconv.TypeName(c.Text(k))
				break
			}
		}
		return &core.Call{Name: []string{t}, Args: args, New: true}, true
	case "block":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		return &core.Lambda{Body: c.TailBody(ks)}, true
	}
	return nil, false
}

func isWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}
