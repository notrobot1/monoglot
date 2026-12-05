// Package php registers the php front-end.
package php

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-php/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for php.
var Spec = &tsconv.Spec{
	Name:     "php",
	Language: grammar.LanguagePHP,
	Wrappers: phpWrappers,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
	Prepare:  prepare,
}

func init() {
	core.Register(core.Language{
		Name:       "php",
		Aliases:    nil,
		Extensions: []string{".php", ".phtml", ".php3", ".php4", ".php5", ".phps"},
		Filenames:  nil,
		Shebangs:   []string{"php"},
		Parser:     Spec,
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "php_tag", "text_interpolation", "?>":
		return nil, true
	case "echo_statement", "print_intrinsic":
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{"echo"}, Args: c.Exprs(c.Kids(n))}}}, true
	case "text":
		return []core.Stmt{&core.Output{X: core.Str(c.Text(n))}}, true
	case "namespace_use_declaration", "include_expression", "include_once_expression", "require_expression", "require_once_expression":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, &core.Import{Name: tsconv.Unquote(c.Text(k))})
		}
		return out, true
	case "global_declaration":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, &core.VarInit{Names: []string{c.DeclName(k)}})
		}
		return out, true
	case "property_declaration", "const_declaration":
		var out []core.Stmt
		for _, el := range c.KidsOf(n, "property_element", "const_element") {
			name := c.DeclName(c.F(el, "name"))
			if name == "" {
				name = c.FirstIdentText(el)
			}
			var val core.Expr
			if v := c.F(el, "default_value", "value"); v != nil {
				val = c.Expr(v)
			} else if ks := c.Kids(el); len(ks) > 1 {
				val = c.Expr(ks[len(ks)-1])
			}
			out = append(out, &core.VarInit{Names: []string{name}, Value: val})
		}
		return out, true
	case "foreach_statement":
		ks := c.Kids(n)
		body := c.F(n, "body")
		var it, key, val *tsconv.Node
		var rest []*tsconv.Node
		for _, k := range ks {
			if body != nil && k.Id() == body.Id() {
				continue
			}
			rest = append(rest, k)
		}
		if len(rest) >= 2 {
			it = rest[0]
			val = rest[len(rest)-1]
			if val.Kind() == "pair" {
				pk := c.Kids(val)
				if len(pk) == 2 {
					key, val = pk[0], pk[1]
				}
			}
		}
		var vars []string
		if key != nil {
			vars = append(vars, c.PatternNames(key)...)
		}
		if val != nil {
			vars = append(vars, c.PatternNames(val)...)
		}
		var b []core.Stmt
		if body != nil {
			b = c.Body(body)
		} else if len(rest) > 2 {
			b = c.BodyOf(rest[2:])
		}
		return []core.Stmt{&core.For{Vars: vars, Iter: c.Expr(it), Body: b}}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "variable_name":
		return c.Ident(c.Text(n)), true
	case "encapsed_string", "string", "heredoc", "nowdoc", "string_value":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "array_creation_expression":
		hasKey := false
		for _, el := range c.KidsOf(n, "array_element_initializer") {
			if len(c.Kids(el)) == 2 {
				hasKey = true
			}
		}
		if hasKey {
			m := &core.Map{}
			for _, el := range c.KidsOf(n, "array_element_initializer") {
				ks := c.Kids(el)
				if len(ks) == 2 {
					m.Pairs = append(m.Pairs, core.Pair{K: c.Expr(ks[0]), V: c.Expr(ks[1])})
				}
			}
			return m, true
		}
		var items []core.Expr
		for _, el := range c.KidsOf(n, "array_element_initializer") {
			items = append(items, c.ValueOfKids(el))
		}
		return &core.List{Items: items}, true
	case "member_call_expression", "nullsafe_member_call_expression", "scoped_call_expression":
		obj := c.F(n, "object", "scope")
		return core.MakeCall(&core.Member{X: c.Expr(obj), Field: c.Text(c.F(n, "name"))}, c.Args(c.F(n, "arguments"))), true
	case "function_call_expression":
		return core.MakeCall(c.Callee(c.F(n, "function")), c.Args(c.F(n, "arguments"))), true
	case "object_creation_expression":
		var t string
		var args []core.Expr
		for _, k := range c.Kids(n) {
			if k.Kind() == "arguments" {
				args = c.Args(k)
			} else if t == "" {
				t = tsconv.TypeName(c.Text(k))
			}
		}
		return &core.Call{Name: []string{t}, Args: args, New: true}, true
	case "anonymous_function", "arrow_function", "anonymous_function_creation_expression":
		return c.Lambda(n), true
	}
	return nil, false
}

// OnlySpec parses PHP code without <?php tags (used for template fragments).
var OnlySpec = &tsconv.Spec{
	Name:     "php",
	Language: grammar.LanguagePHPOnly,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  false,
}

// Fragment converts a piece of PHP code (statements, no tags).
func Fragment(code string) []core.Stmt {
	m, err := OnlySpec.Parse([]byte(code))
	if err != nil || m == nil {
		return nil
	}
	return m.Body
}

// FragmentExpr converts one PHP expression.
func FragmentExpr(code string) core.Expr {
	body := Fragment(strings.TrimSpace(code) + ";")
	if len(body) == 1 {
		switch s := body[0].(type) {
		case *core.ExprStmt:
			return s.X
		case *core.Assign:
			if len(s.Targets) == 1 {
				return &core.Binary{Op: ":=", L: s.Targets[0], R: s.Value}
			}
		}
	}
	if len(body) == 0 {
		// a bare variable or literal is dropped as a no-op statement
		m, _ := OnlySpec.Parse([]byte("return " + strings.TrimSpace(code) + ";"))
		if m != nil && len(m.Body) == 1 {
			if r, ok := m.Body[0].(*core.Return); ok {
				return r.X
			}
		}
	}
	return &core.Opaque{}
}

var phpWrappers = []tsconv.Wrapper{
	{Prefix: "class " + tsconv.SnippetClass + " {\n", Suffix: "\n}\n"},
	{Prefix: "function " + tsconv.SnippetFunc + "() {\n", Suffix: "\n}\n"},
}

// prepare adds the opening tag to code cut out of a file without one.
func prepare(src []byte) []byte {
	t := strings.TrimSpace(string(src))
	if strings.Contains(t, "<?php") || strings.Contains(t, "<?=") || strings.HasPrefix(t, "<") {
		return src
	}
	return append([]byte("<?php\n"), src...)
}
