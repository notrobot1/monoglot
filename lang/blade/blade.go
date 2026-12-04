// Package blade registers the Laravel Blade template front-end. Directives
// become control flow, {{ expr }} becomes OUTPUT, and every PHP fragment is
// parsed with the real PHP grammar.
package blade

import (
	"regexp"
	"strings"

	grammar "github.com/EmranMR/tree-sitter-blade/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/lang/php"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for blade.
var Spec = &tsconv.Spec{
	Name:     "blade",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "blade",
		Aliases:    []string{"laravel-blade"},
		Extensions: []string{".blade.php"},
		Parser:     Spec,
	})
}

func param(c *tsconv.Conv, n *tsconv.Node) string {
	if p := c.KidOf(n, "parameter"); p != nil {
		t := strings.TrimSpace(c.Text(p))
		t = strings.TrimPrefix(t, "(")
		t = strings.TrimSuffix(t, ")")
		return t
	}
	return ""
}

func directive(c *tsconv.Conv, n *tsconv.Node) string {
	if d := c.KidOf(n, "directive_start", "directive"); d != nil {
		return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Text(d)), "@"))
	}
	return ""
}

var textDirective = regexp.MustCompile(`@(continue|break)\b`)

// children converts template content, splitting at @else / @elseif.
func children(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	var out []core.Stmt
	for _, k := range c.Kids(n) {
		out = append(out, c.Stmt(k)...)
	}
	return out
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "document", "element", "start_tag", "end_tag", "fragment":
		return children(c, n), true
	case "directive_start", "directive_end", "tag_name", "attribute", "comment", "doctype", "self_closing_tag":
		return nil, true
	case "text":
		var out []core.Stmt
		for _, m := range textDirective.FindAllStringSubmatch(c.Text(n), -1) {
			if m[1] == "continue" {
				out = append(out, &core.Continue{})
			} else {
				out = append(out, &core.Break{})
			}
		}
		return out, true
	case "directive":
		switch strings.ToLower(strings.TrimPrefix(c.Text(n), "@")) {
		case "continue":
			return []core.Stmt{&core.Continue{}}, true
		case "break":
			return []core.Stmt{&core.Break{}}, true
		}
		return nil, true
	case "php_statement":
		code := ""
		if p := c.KidOf(n, "php_only"); p != nil {
			code = c.Text(p)
		}
		if directive(c, n) == "php" {
			return php.Fragment(code), true
		}
		return []core.Stmt{&core.Output{X: php.FragmentExpr(code)}}, true
	case "section", "stack", "push", "once", "fragment_directive", "verbatim", "env", "auth", "guest", "production", "session", "can":
		b := &core.Block{Kind: strings.ToUpper(directive(c, n))}
		if p := param(c, n); p != "" {
			b.Labels = []core.Expr{php.FragmentExpr(strings.Split(p, ",")[0])}
		}
		for _, k := range c.Kids(n) {
			if k.Kind() == "parameter" {
				continue
			}
			b.Body = append(b.Body, c.Stmt(k)...)
		}
		if b.Kind == "" {
			b.Kind = "SECTION"
		}
		return []core.Stmt{b}, true
	case "loop":
		p := param(c, n)
		var body []core.Stmt
		for _, k := range c.Kids(n) {
			if k.Kind() != "parameter" {
				body = append(body, c.Stmt(k)...)
			}
		}
		switch directive(c, n) {
		case "foreach", "forelse":
			sts := php.Fragment("foreach (" + p + ") {}")
			if len(sts) == 1 {
				if f, ok := sts[0].(*core.For); ok {
					f.Body = body
					return []core.Stmt{f}, true
				}
			}
		case "for":
			sts := php.Fragment("for (" + p + ") {}")
			if len(sts) > 0 {
				if w, ok := sts[len(sts)-1].(*core.While); ok {
					w.Body = append(body, w.Body...)
					return sts, true
				}
			}
		case "while":
			return []core.Stmt{&core.While{Cond: php.FragmentExpr(p), Body: body}}, true
		}
		return body, true
	case "conditional", "switch":
		d := directive(c, n)
		if d == "switch" {
			return children(c, n), true
		}
		cond := php.FragmentExpr(param(c, n))
		switch d {
		case "unless":
			cond = &core.Unary{Op: "NOT", X: cond}
		case "isset":
			cond = &core.Call{Name: []string{"isset"}, Args: []core.Expr{cond}}
		case "empty":
			cond = &core.Call{Name: []string{"empty"}, Args: []core.Expr{cond}}
		}
		res := &core.If{Branches: []core.Branch{{Cond: cond}}}
		target := &res.Branches[0].Body
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "parameter", "directive_start", "directive_end":
				continue
			case "conditional_keyword":
				kw := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Text(c.KidOf(k, "directive"))), "@"))
				if kw == "" {
					kw = strings.ToLower(strings.TrimPrefix(strings.Fields(c.Text(k) + " x")[0], "@"))
				}
				if strings.HasPrefix(kw, "elseif") {
					res.Branches = append(res.Branches, core.Branch{Cond: php.FragmentExpr(param(c, k))})
					target = &res.Branches[len(res.Branches)-1].Body
				} else {
					target = &res.Else
				}
				continue
			}
			*target = append(*target, c.Stmt(k)...)
		}
		return []core.Stmt{res}, true
	}
	if n.Kind() == "keyword" || n.Kind() == "parameter" {
		return nil, true
	}
	// @extends / @include / @yield and other single directives
	return nil, false
}

func init() {
	// single-line directives are plain "directive" + "parameter" siblings;
	// map the common ones on the document level.
	orig := Spec.Hooks.Stmt
	Spec.Hooks.Stmt = func(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
		if n.Kind() == "document" || n.Kind() == "section" || n.Kind() == "element" {
			var out []core.Stmt
			ks := c.Kids(n)
			for i := 0; i < len(ks); i++ {
				k := ks[i]
				if k.Kind() == "directive" && i+1 < len(ks) && ks[i+1].Kind() == "parameter" {
					name := strings.ToLower(strings.TrimPrefix(c.Text(k), "@"))
					arg := php.FragmentExpr(strings.Trim(strings.TrimSpace(c.Text(ks[i+1])), "()"))
					i++
					switch name {
					case "extends", "include", "includeif", "includewhen", "component", "use":
						out = append(out, &core.Import{Name: litText(arg)})
					case "yield", "stack":
						out = append(out, &core.Output{X: &core.Call{Name: []string{name}, Args: []core.Expr{arg}}})
					default:
						out = append(out, &core.ExprStmt{X: &core.Call{Name: []string{name}, Args: []core.Expr{arg}}})
					}
					continue
				}
				if n.Kind() == "section" && (k.Kind() == "directive_start" || k.Kind() == "parameter" || k.Kind() == "directive_end") {
					continue
				}
				out = append(out, c.Stmt(k)...)
			}
			if n.Kind() == "section" {
				b := &core.Block{Kind: "SECTION"}
				if p := param(c, n); p != "" {
					b.Labels = []core.Expr{php.FragmentExpr(strings.Split(p, ",")[0])}
				}
				b.Body = out
				return []core.Stmt{b}, true
			}
			return out, true
		}
		return orig(c, n)
	}
}

func litText(e core.Expr) string {
	if l, ok := e.(*core.Lit); ok {
		return l.Value
	}
	return core.IdentName(e)
}
