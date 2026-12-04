// Package bash registers the Bash / POSIX shell front-end.
package bash

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-bash/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for bash.
var Spec = &tsconv.Spec{
	Name:     "bash",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
	Post:     post,
}

func init() {
	core.Register(core.Language{
		Name:       "bash",
		Aliases:    []string{"sh", "shell", "zsh"},
		Extensions: []string{".sh", ".bash", ".zsh", ".ksh", ".bashrc", ".profile"},
		Filenames:  []string{".bashrc", ".bash_profile", ".zshrc"},
		Shebangs:   []string{"bash", "sh", "zsh", "ksh", "dash"},
		Parser:     Spec,
	})
}

func isPositional(e core.Expr) bool {
	id, ok := e.(*core.Ident)
	if !ok {
		return false
	}
	for _, r := range id.Name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return id.Name != ""
}

// post turns `local x=$1` at the top of a function into parameters.
func post(m *core.Module) {
	var walk func([]core.Stmt)
	walk = func(body []core.Stmt) {
		for _, s := range body {
			f, ok := s.(*core.Func)
			if !ok {
				continue
			}
			var rest []core.Stmt
			for _, st := range f.Body {
				if v, ok := st.(*core.VarInit); ok && len(v.Names) == 1 && isPositional(v.Value) && len(rest) == 0 {
					f.Params = append(f.Params, v.Names[0])
					continue
				}
				rest = append(rest, st)
			}
			f.Body = rest
			walk(f.Body)
		}
	}
	walk(m.Body)
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "do_group", "subshell":
		return c.BodyOf(c.Kids(n)), true
	case "redirected_statement":
		return c.Stmt(c.F(n, "body")), true
	case "function_definition":
		return []core.Stmt{&core.Func{Name: c.Text(c.F(n, "name")), Body: c.Body(c.F(n, "body"))}}, true
	case "declaration_command":
		var out []core.Stmt
		for _, a := range c.Kids(n) {
			if a.Kind() == "variable_assignment" {
				out = append(out, &core.VarInit{Names: []string{c.Text(c.F(a, "name"))}, Value: c.Expr(c.F(a, "value"))})
			} else if a.Kind() == "variable_name" {
				out = append(out, &core.VarInit{Names: []string{c.Text(a)}})
			}
		}
		return out, true
	case "variable_assignment":
		return []core.Stmt{&core.Assign{Targets: []core.Expr{core.Var(c.Text(c.F(n, "name")))}, Value: c.Expr(c.F(n, "value"))}}, true
	case "variable_assignments":
		var out []core.Stmt
		for _, a := range c.Kids(n) {
			out = append(out, c.Stmt(a)...)
		}
		return out, true
	case "command":
		return command(c, n), true
	case "if_statement":
		res := &core.If{}
		conds := c.FAll(n, "condition")
		var body []*tsconv.Node
		for _, ch := range c.Kids(n) {
			if isIn(conds, ch) {
				continue
			}
			switch ch.Kind() {
			case "elif_clause":
				ec := c.FAll(ch, "condition")
				var eb []*tsconv.Node
				for _, x := range c.Kids(ch) {
					if !isIn(ec, x) {
						eb = append(eb, x)
					}
				}
				res.Branches = append(res.Branches, core.Branch{Cond: condOf(c, ec), Body: c.BodyOf(eb)})
				continue
			case "else_clause":
				res.Else = c.BodyOf(c.Kids(ch))
				continue
			}
			body = append(body, ch)
		}
		res.Branches = append([]core.Branch{{Cond: condOf(c, conds), Body: c.BodyOf(body)}}, res.Branches...)
		return []core.Stmt{res}, true
	case "while_statement":
		cond := condOf(c, c.FAll(n, "condition"))
		if strings.HasPrefix(strings.TrimSpace(c.Text(n)), "until") {
			cond = &core.Unary{Op: "NOT", X: cond}
		}
		return []core.Stmt{&core.While{Cond: cond, Body: c.Body(c.F(n, "body"))}}, true
	case "for_statement":
		vals := c.FAll(n, "value")
		var it core.Expr
		if len(vals) == 1 {
			it = c.Expr(vals[0])
		} else if len(vals) > 1 {
			it = &core.List{Items: c.Exprs(vals)}
		} else {
			it = core.Var("@")
		}
		return []core.Stmt{&core.For{Vars: []string{c.Text(c.F(n, "variable"))}, Iter: it, Body: c.Body(c.F(n, "body"))}}, true
	case "case_statement":
		s := &core.Switch{Subject: c.Expr(c.F(n, "value"))}
		for _, it := range c.KidsOf(n, "case_item") {
			vals := c.FAll(it, "value")
			var body []*tsconv.Node
			for _, x := range c.Kids(it) {
				if !isIn(vals, x) {
					body = append(body, x)
				}
			}
			if len(vals) == 1 && strings.TrimSpace(c.Text(vals[0])) == "*" {
				s.HasDef = true
				s.Default = c.BodyOf(body)
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: c.Exprs(vals), Body: c.BodyOf(body)})
		}
		return []core.Stmt{s}, true
	case "list":
		// a && b as a statement: keep calls in order (short-circuit as IF)
		ks := c.Kids(n)
		if len(ks) == 2 {
			op := c.Op(n)
			left := c.Stmt(ks[0])
			right := c.Stmt(ks[1])
			cond := c.Expr(ks[0])
			if op == "||" {
				cond = &core.Unary{Op: "NOT", X: cond}
			}
			if len(left) == 1 {
				if _, ok := left[0].(*core.ExprStmt); ok {
					return []core.Stmt{&core.If{Branches: []core.Branch{{Cond: cond, Body: right}}}}, true
				}
			}
			return append(left, right...), true
		}
	case "pipeline":
		return tsconv.ExprStmt(c.Expr(n)), true
	case "negated_command", "test_command":
		return tsconv.ExprStmt(c.Expr(n)), true
	}
	return nil, false
}

func isIn(list []*tsconv.Node, n *tsconv.Node) bool {
	for _, x := range list {
		if x.Id() == n.Id() {
			return true
		}
	}
	return false
}

func condOf(c *tsconv.Conv, conds []*tsconv.Node) core.Expr {
	var es []core.Expr
	for _, x := range conds {
		if x.IsNamed() {
			es = append(es, c.Expr(x))
		}
	}
	if len(es) == 0 {
		return nil
	}
	e := es[len(es)-1]
	return e
}

func command(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	name := strings.TrimSpace(c.Text(c.F(n, "name")))
	args := c.Exprs(c.FAll(n, "argument"))
	var pre []core.Stmt
	for _, a := range c.KidsOf(n, "variable_assignment") {
		pre = append(pre, c.Stmt(a)...)
	}
	switch name {
	case "return", "exit":
		var x core.Expr
		if len(args) > 0 {
			x = args[0]
		}
		return append(pre, &core.Return{X: x})
	case "continue":
		return append(pre, &core.Continue{})
	case "break":
		return append(pre, &core.Break{})
	case "source", ".":
		var out []core.Stmt
		for _, a := range c.FAll(n, "argument") {
			out = append(out, &core.Import{Name: tsconv.Unquote(c.Text(a))})
		}
		return append(pre, out...)
	case "":
		return pre
	}
	return append(pre, &core.ExprStmt{X: &core.Call{Name: []string{name}, Args: args}})
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "word", "raw_string", "ansi_c_string", "translated_string":
		t := c.Text(n)
		if len(t) > 0 && (t[0] >= '0' && t[0] <= '9') {
			return core.Num(t), true
		}
		return core.Str(tsconv.Unquote(t)), true
	case "number":
		return core.Num(c.Text(n)), true
	case "string":
		ks := c.Kids(n)
		var parts []core.Expr
		for _, k := range ks {
			if k.Kind() != "string_content" {
				parts = append(parts, c.Expr(k))
			}
		}
		if len(parts) == 1 && len(ks) == 1 {
			return parts[0], true
		}
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "concatenation":
		return core.Str(c.Text(n)), true
	case "simple_expansion", "expansion":
		if v := c.KidOf(n, "variable_name", "special_variable_name"); v != nil {
			return core.Var(c.Text(v)), true
		}
		ks := c.Kids(n)
		if len(ks) > 0 {
			return c.Expr(ks[0]), true
		}
		return core.Var(strings.Trim(c.Text(n), "${}")), true
	case "variable_name", "special_variable_name":
		return core.Var(c.Text(n)), true
	case "command_substitution", "process_substitution":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		return &core.Opaque{}, true
	case "command":
		sts := command(c, n)
		if len(sts) > 0 {
			if es, ok := sts[len(sts)-1].(*core.ExprStmt); ok {
				return es.X, true
			}
		}
		return &core.Opaque{}, true
	case "arithmetic_expansion", "test_command", "parenthesized_expression", "compound_statement":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		if len(ks) > 1 {
			return c.Expr(ks[len(ks)-1]), true
		}
	case "list":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Binary{Op: core.NormOp(c.Op(n)), L: c.Expr(ks[0]), R: c.Expr(ks[1])}, true
		}
	case "negated_command":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return &core.Unary{Op: "NOT", X: c.Expr(ks[0])}, true
		}
	case "pipeline":
		var acc core.Expr
		for _, k := range c.Kids(n) {
			e := c.Expr(k)
			if call, ok := e.(*core.Call); ok && acc != nil {
				call.Args = append([]core.Expr{acc}, call.Args...)
			}
			acc = e
		}
		return acc, true
	case "unary_expression", "binary_expression", "postfix_expression":
		if strings.HasPrefix(c.Op(n), "-") && n.Kind() == "unary_expression" {
			// file tests: -f path, -z str
			return &core.Call{Name: []string{"test" + strings.TrimPrefix(c.Op(n), "-")}, Args: c.Exprs(c.Kids(n))}, true
		}
	}
	return nil, false
}
