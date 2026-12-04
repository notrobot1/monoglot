// Package pascal registers the Pascal / Delphi / Free Pascal front-end.
package pascal

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/pascal"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for pascal.
var Spec = &tsconv.Spec{
	Name:     "pascal",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Self:     []string{"Self", "self", "inherited"},
}

func init() {
	core.Register(core.Language{
		Name:       "pascal",
		Aliases:    []string{"delphi", "freepascal", "objectpascal"},
		Extensions: []string{".pas", ".pp", ".dpr", ".lpr", ".dpk"},
		Parser:     Spec,
	})
}

func isKeyword(k string) bool {
	return len(k) > 1 && k[0] == 'k' && k[1] >= 'A' && k[1] <= 'Z'
}

func flatten(c *tsconv.Conv, n *tsconv.Node) []core.Stmt {
	var out []core.Stmt
	for _, k := range c.Kids(n) {
		if isKeyword(k.Kind()) || k.Kind() == "moduleName" {
			continue
		}
		out = append(out, c.Stmt(k)...)
	}
	return out
}

func procName(c *tsconv.Conv, h *tsconv.Node) string {
	nm := c.F(h, "name")
	if nm == nil {
		return c.FirstIdentText(h)
	}
	// TFoo.Bar -> Bar
	t := c.Text(nm)
	if i := strings.LastIndex(t, "."); i >= 0 {
		t = t[i+1:]
	}
	return t
}

func procParams(c *tsconv.Conv, h *tsconv.Node) []string {
	var out []string
	if a := c.F(h, "args"); a != nil {
		for _, d := range c.KidsOf(a, "declArg") {
			for _, nm := range c.FAll(d, "name") {
				out = append(out, c.Text(nm))
			}
		}
	}
	return out
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	k := n.Kind()
	if isKeyword(k) {
		return nil, true
	}
	switch k {
	case "root", "unit", "program", "library", "implementation", "initialization", "finalization", "declSection":
		return flatten(c, n), true
	case "interface":
		// only uses clauses and types: procedure headers are repeated in the implementation
		var out []core.Stmt
		for _, x := range c.Kids(n) {
			switch x.Kind() {
			case "declUses", "declTypes", "declVars", "declConsts":
				out = append(out, c.Stmt(x)...)
			}
		}
		return out, true
	case "declUses":
		var out []core.Stmt
		for _, m := range c.KidsOf(n, "moduleName") {
			out = append(out, &core.Import{Name: c.Text(m)})
		}
		return out, true
	case "declProc":
		// forward declaration / method header inside a class
		return []core.Stmt{&core.Func{Name: procName(c, n), Params: procParams(c, n)}}, true
	case "defProc":
		h := c.F(n, "header")
		f := &core.Func{Name: procName(c, h), Params: procParams(c, h)}
		for _, l := range c.FAll(n, "local") {
			f.Body = append(f.Body, c.Stmt(l)...)
		}
		f.Body = append(f.Body, c.Body(c.F(n, "body"))...)
		if l := len(f.Body); l > 0 {
			if a, ok := f.Body[l-1].(*core.Assign); ok && len(a.Targets) == 1 {
				nm := core.IdentName(a.Targets[0])
				if strings.EqualFold(nm, "Result") || strings.EqualFold(nm, f.Name) {
					f.Body[l-1] = &core.Return{X: a.Value}
				}
			}
		}
		return []core.Stmt{f}, true
	case "declVars", "declConsts", "declTypes", "declLabels":
		return flatten(c, n), true
	case "declVar", "declConst", "declField":
		var names []string
		for _, nm := range c.FAll(n, "name") {
			names = append(names, c.Text(nm))
		}
		var v core.Expr
		if d := c.F(n, "defaultValue", "value"); d != nil {
			v = c.Expr(d)
			if dv := c.KidOf(d, "defaultValue"); dv != nil {
				v = c.ValueOfKids(dv)
			}
		}
		if k == "declField" {
			var out []core.Stmt
			for _, nm := range names {
				out = append(out, &core.Field{Name: nm})
			}
			return out, true
		}
		return []core.Stmt{&core.VarInit{Names: names, Value: v}}, true
	case "declType":
		t := c.F(n, "type")
		name := c.Text(c.F(n, "name"))
		if t != nil {
			if cl := c.Find(t, "declClass", "declIntf", "declRecord", "declHelper"); cl != nil || t.Kind() == "declClass" || t.Kind() == "declRecord" {
				if cl == nil {
					cl = t
				}
				res := &core.Class{Name: name}
				for _, x := range c.Kids(cl) {
					if isKeyword(x.Kind()) {
						continue
					}
					switch x.Kind() {
					case "declSection", "declVars":
						for _, s := range c.Stmt(x) {
							if v, ok := s.(*core.VarInit); ok && v.Value == nil {
								for _, nm := range v.Names {
									res.Body = append(res.Body, &core.Field{Name: nm})
								}
								continue
							}
							res.Body = append(res.Body, s)
						}
					case "declField", "declProc", "declProp":
						res.Body = append(res.Body, c.Stmt(x)...)
					}
				}
				return []core.Stmt{res}, true
			}
		}
		return nil, true
	case "declProp":
		return []core.Stmt{&core.Field{Name: c.Text(c.F(n, "name"))}}, true
	case "block", "statements", "statement":
		return flatten(c, n), true
	case "assignment":
		op := strings.TrimSpace(c.Text(c.F(n, "operator")))
		return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(c.F(n, "lhs"))}, op, c.Expr(c.F(n, "rhs")))}, true
	case "foreach":
		return []core.Stmt{&core.For{Vars: c.PatternNames(c.F(n, "iterator")), Iter: c.Expr(c.F(n, "iterable")), Body: c.Body(c.F(n, "body"))}}, true
	case "for":
		start := c.F(n, "start")
		var name string
		var from core.Expr
		if start != nil && start.Kind() == "assignment" {
			name = core.IdentName(c.Expr(c.F(start, "lhs")))
			from = c.Expr(c.F(start, "rhs"))
		}
		to := c.Expr(c.F(n, "end"))
		op := ".."
		if c.KidOf(n, "kDownto") != nil {
			op = "DOWNTO"
		}
		return []core.Stmt{&core.For{Vars: []string{name}, Iter: &core.Binary{Op: op, L: from, R: to}, Body: c.Body(c.F(n, "body"))}}, true
	case "if", "ifElse":
		res := &core.If{Branches: []core.Branch{{Cond: c.Expr(c.F(n, "condition")), Body: c.Body(c.F(n, "then"))}}}
		if e := c.F(n, "else"); e != nil {
			if e.Kind() == "if" || e.Kind() == "ifElse" {
				sub, _ := stmt(c, e)
				si := sub[0].(*core.If)
				res.Branches = append(res.Branches, si.Branches...)
				res.Else = si.Else
			} else {
				res.Else = c.Body(e)
				if len(res.Else) == 0 {
					res.Else = c.Stmt(e)
				}
			}
		}
		return []core.Stmt{res}, true
	case "while":
		return []core.Stmt{&core.While{Cond: c.Expr(c.F(n, "condition")), Body: c.Body(c.F(n, "body"))}}, true
	case "repeat":
		var body []*tsconv.Node
		cond := c.F(n, "condition")
		for _, x := range c.Kids(n) {
			if isKeyword(x.Kind()) || (cond != nil && x.Id() == cond.Id()) {
				continue
			}
			body = append(body, x)
		}
		return []core.Stmt{&core.While{Cond: &core.Unary{Op: "NOT", X: c.Expr(cond)}, Body: c.BodyOf(body), Do: true}}, true
	case "case":
		s := &core.Switch{Subject: c.Expr(c.F(n, "value"))}
		for _, cs := range c.KidsOf(n, "caseCase") {
			var vals []core.Expr
			for _, l := range c.FAll(cs, "label") {
				if cl := c.KidOf(l, "caseLabel"); cl != nil {
					vals = append(vals, c.Exprs(c.Kids(cl))...)
				} else {
					vals = append(vals, c.Exprs(c.Kids(l))...)
				}
			}
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: c.Body(c.F(cs, "body"))})
		}
		for _, x := range c.Kids(n) {
			if x.Kind() == "kElse" {
				s.HasDef = true
			}
		}
		if e := c.F(n, "else"); e != nil {
			s.HasDef = true
			s.Default = c.Body(e)
		}
		return []core.Stmt{s}, true
	case "try":
		t := &core.Try{}
		var body []*tsconv.Node
		for _, x := range c.Kids(n) {
			switch x.Kind() {
			case "kTry", "kEnd":
			case "kExcept":
			case "exceptionHandler":
				v := c.Text(c.F(x, "variable"))
				t.Catches = append(t.Catches, core.Catch{Var: v, Body: c.Body(c.F(x, "body"))})
			default:
				body = append(body, x)
			}
		}
		t.Body = c.BodyOf(body)
		if f := c.F(n, "finally"); f != nil {
			t.HasFinally = true
			t.Finally = c.Body(f)
		}
		if e := c.F(n, "except"); e != nil && len(t.Catches) == 0 {
			t.Catches = []core.Catch{{Body: c.Body(e)}}
		}
		return []core.Stmt{t}, true
	case "raise":
		return []core.Stmt{&core.Throw{X: c.ValueOfKids(n)}}, true
	case "identifier", "exprCall":
		name := strings.ToLower(c.Text(n))
		if k == "exprCall" {
			name = strings.ToLower(c.Text(c.F(n, "entity")))
		}
		switch name {
		case "continue":
			return []core.Stmt{&core.Continue{}}, true
		case "break":
			return []core.Stmt{&core.Break{}}, true
		case "exit":
			var x core.Expr
			if k == "exprCall" {
				if a := c.Args(c.F(n, "args")); len(a) > 0 {
					x = a[0]
				}
			}
			return []core.Stmt{&core.Return{X: x}}, true
		}
		if k == "identifier" {
			return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{c.Text(n)}}}}, true
		}
		return tsconv.ExprStmt(c.Expr(n)), true
	case "exprDot":
		return []core.Stmt{&core.ExprStmt{X: core.MakeCall(c.Expr(n), nil)}}, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "exprCall":
		var args []core.Expr
		if a := c.F(n, "args"); a != nil {
			args = c.Exprs(c.Kids(a))
		}
		return core.MakeCall(c.Callee(c.F(n, "entity")), args), true
	case "exprDot":
		return &core.Member{X: c.Expr(c.F(n, "lhs")), Field: c.Text(c.F(n, "rhs"))}, true
	case "exprBinary":
		return &core.Binary{Op: core.NormOp(c.Text(c.F(n, "operator"))), L: c.Expr(c.F(n, "lhs")), R: c.Expr(c.F(n, "rhs"))}, true
	case "exprUnary":
		return &core.Unary{Op: core.NormOp(c.Text(c.F(n, "operator"))), X: c.Expr(c.F(n, "operand"))}, true
	case "exprParens", "exprBrackets":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
		return &core.List{Items: c.Exprs(ks)}, true
	case "exprSubscript":
		return &core.Index{X: c.Expr(c.F(n, "entity")), I: c.ValueOfKids(c.F(n, "args"))}, true
	case "literalString", "literalChar":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "literalNumber":
		return core.Num(c.Text(n)), true
	case "kTrue", "kFalse":
		return core.Bool(strings.ToLower(c.Text(n))), true
	case "kNil":
		return core.Nil(), true
	case "identifier":
		return c.Ident(c.Text(n)), true
	case "exprTpl", "typeref":
		return &core.Ident{Name: c.Text(n), Role: core.RoleType}, true
	}
	return nil, false
}
