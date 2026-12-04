// Package robot registers the Robot Framework front-end. Test cases and
// keywords become functions, keyword invocations become calls, and the
// Python expressions used by IF / Evaluate / Should Be True are parsed.
package robot

import (
	"strings"

	grammar "github.com/hubro/tree-sitter-robot/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/internal/textparse"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for robot.
var Spec = &tsconv.Spec{
	Name:     "robot",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "robot",
		Aliases:    []string{"robotframework"},
		Extensions: []string{".robot", ".resource"},
		Parser:     Spec,
	})
}

var exprCfg = &textparse.Config{
	RobotVars:      true,
	SingleQuoteStr: true,
	WordOps:        map[string]string{"and": "AND", "or": "OR", "not": "NOT", "in": "IN", "is": "IS"},
	Nil:            []string{"None"},
}

func varName(c *tsconv.Conv, n *tsconv.Node) string {
	if v := c.Find(n, "variable_name"); v != nil {
		return c.Text(v)
	}
	if n.Kind() == "variable_name" {
		return c.Text(n)
	}
	return strings.Trim(c.Text(n), "${}@&%=")
}

func args(c *tsconv.Conv, n *tsconv.Node) []*tsconv.Node {
	if a := c.KidOf(n, "arguments"); a != nil {
		return c.KidsOf(a, "argument")
	}
	return nil
}

// call converts "Keyword  arg  arg" into a call (or a control statement).
func call(c *tsconv.Conv, name string, as []*tsconv.Node) []core.Stmt {
	key := strings.ToLower(strings.Join(strings.Fields(name), " "))
	es := c.Exprs(as)
	switch key {
	case "continue for loop", "continue":
		return []core.Stmt{&core.Continue{}}
	case "exit for loop", "break":
		return []core.Stmt{&core.Break{}}
	case "return from keyword", "return":
		var x core.Expr
		if len(es) > 0 {
			x = es[0]
		}
		return []core.Stmt{&core.Return{X: x}}
	case "fail", "fatal error":
		var x core.Expr
		if len(es) > 0 {
			x = es[0]
		}
		return []core.Stmt{&core.Throw{X: x}}
	case "should be true":
		if len(as) > 0 {
			return []core.Stmt{&core.Keyword{Word: "ASSERT", X: cond(c, as[0])}}
		}
	}
	return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{name}, Args: es}}}
}

// value converts "Keyword  args" used on the right side of an assignment.
func value(c *tsconv.Conv, as []*tsconv.Node) core.Expr {
	if len(as) == 0 {
		return nil
	}
	kw := strings.TrimSpace(c.Text(as[0]))
	switch strings.ToLower(kw) {
	case "set variable":
		if len(as) == 2 {
			return c.Expr(as[1])
		}
		return &core.List{Items: c.Exprs(as[1:])}
	case "evaluate":
		if len(as) > 1 {
			return cond(c, as[1])
		}
	case "create list":
		return &core.List{Items: c.Exprs(as[1:])}
	}
	return &core.Call{Name: []string{kw}, Args: c.Exprs(as[1:])}
}

func cond(c *tsconv.Conv, n *tsconv.Node) core.Expr {
	return textparse.ParseExpr(c.Text(n), exprCfg)
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "source_file", "section", "test_cases_section", "keywords_section", "tasks_section", "variables_section", "statement", "block":
		return c.BodyOf(c.Kids(n)), true
	case "section_header", "comments_section":
		return nil, true
	case "settings_section":
		var out []core.Stmt
		for _, st := range c.KidsOf(n, "setting_statement") {
			switch strings.ToLower(c.Text(c.F(st, "name"))) {
			case "library", "resource", "variables":
				if as := args(c, st); len(as) > 0 {
					out = append(out, &core.Import{Name: c.Text(as[0])})
				}
			}
		}
		return out, true
	case "variable_definition":
		name := varName(c, c.Kids(n)[0])
		as := args(c, n)
		var v core.Expr
		if len(as) == 1 {
			v = c.Expr(as[0])
		} else if len(as) > 1 {
			v = &core.List{Items: c.Exprs(as)}
		}
		return []core.Stmt{&core.VarInit{Names: []string{name}, Value: v}}, true
	case "test_case_definition", "keyword_definition", "task_definition":
		f := &core.Func{Name: strings.TrimSpace(c.Text(c.KidOf(n, "name")))}
		body := c.KidOf(n, "body")
		for _, st := range c.Kids(body) {
			if st.Kind() == "keyword_setting" {
				if strings.EqualFold(c.Text(c.F(st, "name")), "Arguments") {
					for _, a := range args(c, st) {
						f.Params = append(f.Params, varName(c, a))
					}
				}
				continue
			}
			f.Body = append(f.Body, c.Stmt(st)...)
		}
		return []core.Stmt{f}, true
	case "variable_assignment":
		var names []string
		for _, k := range c.Kids(n) {
			if k.Kind() == "variable_name" || k.Kind() == "scalar_variable" || k.Kind() == "list_variable" || k.Kind() == "dictionary_variable" {
				names = append(names, varName(c, k))
			}
		}
		if len(names) == 0 {
			names = []string{varName(c, n)}
		}
		return []core.Stmt{&core.Assign{Targets: targets(names), Value: value(c, args(c, n))}}, true
	case "keyword_invocation":
		return call(c, c.Text(c.KidOf(n, "keyword")), args(c, n)), true
	case "for_statement":
		var vars []string
		if l := c.F(n, "left"); l != nil {
			for _, v := range c.Kids(l) {
				vars = append(vars, varName(c, v))
			}
		}
		var it core.Expr
		if r := c.F(n, "right"); r != nil {
			as := args(c, r)
			if len(as) == 1 {
				it = c.Expr(as[0])
			} else {
				it = &core.List{Items: c.Exprs(as)}
			}
			if strings.Contains(strings.ToUpper(c.Text(r)), "IN RANGE") && len(as) >= 1 {
				if len(as) == 1 {
					it = &core.Binary{Op: "..", L: core.Num("0"), R: c.Expr(as[0])}
				} else {
					it = &core.Binary{Op: "..", L: c.Expr(as[0]), R: c.Expr(as[1])}
				}
			}
		}
		return []core.Stmt{&core.For{Vars: vars, Iter: it, Body: c.Body(c.F(n, "body"))}}, true
	case "while_statement":
		return []core.Stmt{&core.While{Cond: cond(c, c.F(n, "condition")), Body: c.Body(c.F(n, "body"))}}, true
	case "if_statement", "inline_if_statement":
		res := &core.If{Branches: []core.Branch{{Cond: cond(c, c.F(n, "condition")), Body: c.Body(c.F(n, "consequence"))}}}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "elseif_statement":
				res.Branches = append(res.Branches, core.Branch{Cond: cond(c, c.F(k, "condition")), Body: c.Body(c.F(k, "consequence"))})
			case "else_statement":
				res.Else = c.Body(c.F(k, "consequence", "body"))
				if res.Else == nil {
					res.Else = c.BodyOf(c.Kids(k))
				}
			}
		}
		return []core.Stmt{res}, true
	case "return_statement":
		var x core.Expr
		if as := args(c, n); len(as) > 0 {
			x = c.Expr(as[0])
		} else if rv := c.KidOf(n, "return_value"); rv != nil {
			x = c.ValueOfKids(rv)
		}
		return []core.Stmt{&core.Return{X: x}}, true
	case "continue_statement":
		return []core.Stmt{&core.Continue{}}, true
	case "break_statement":
		return []core.Stmt{&core.Break{}}, true
	case "try_statement":
		t := &core.Try{Body: c.Body(c.F(n, "body"))}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "except_statement":
				t.Catches = append(t.Catches, core.Catch{Body: c.Body(c.F(k, "body"))})
			case "finally_statement":
				t.HasFinally = true
				t.Finally = c.Body(c.F(k, "body"))
			}
		}
		return []core.Stmt{t}, true
	}
	return nil, false
}

func targets(names []string) []core.Expr {
	var out []core.Expr
	for _, n := range names {
		out = append(out, core.Var(n))
	}
	return out
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "argument":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		return textparse.ParseExpr(c.Text(n), exprCfg), true
	case "scalar_variable", "list_variable", "dictionary_variable", "environment_variable":
		return core.Var(varName(c, n)), true
	case "text_chunk":
		t := strings.TrimSpace(c.Text(n))
		if t != "" && (t[0] >= '0' && t[0] <= '9') {
			return core.Num(t), true
		}
		return core.Str(t), true
	case "condition":
		return textparse.ParseExpr(c.Text(n), exprCfg), true
	}
	return nil, false
}
