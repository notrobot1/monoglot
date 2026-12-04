package core

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Render prints a module as pseudocode.
func Render(m *Module, opts ...Option) string {
	o := BuildOptions(opts...)
	r := &renderer{o: o, nums: map[Role]map[string]int{}}
	r.stmts(m.Body, 0)
	return r.b.String()
}

// RenderStmts prints a list of statements (useful for tests and embedding).
func RenderStmts(body []Stmt, opts ...Option) string {
	return Render(&Module{Body: body}, opts...)
}

type renderer struct {
	o       Options
	b       strings.Builder
	nums    map[Role]map[string]int
	lambdas []*Lambda // lambdas with block bodies found in the current line
}

var placeholders = map[Role]string{
	RoleVar:    "VAR",
	RoleFunc:   "FUNC",
	RoleCall:   "CALL",
	RoleType:   "TYPE",
	RoleModule: "MODULE",
}

func (r *renderer) keep(role Role) bool {
	switch role {
	case RoleVar:
		return r.o.KeepVarNames
	case RoleFunc:
		return r.o.KeepFuncNames
	case RoleCall, RoleModule:
		return r.o.KeepCallNames
	case RoleType:
		return r.o.KeepTypeNames
	}
	return false
}

// name returns the printed form of a symbol of the given role.
func (r *renderer) name(n string, role Role) string {
	n = strings.TrimSpace(n)
	if r.keep(role) && n != "" {
		return n
	}
	p := placeholders[role]
	if !r.o.Numbered {
		return p + "_NAME"
	}
	tbl := r.nums[role]
	if tbl == nil {
		tbl = map[string]int{}
		r.nums[role] = tbl
	}
	id, ok := tbl[n]
	if !ok {
		id = len(tbl) + 1
		tbl[n] = id
	}
	return fmt.Sprintf("%s_%d", p, id)
}

func (r *renderer) line(depth int, s string) {
	for i := 0; i < depth; i++ {
		r.b.WriteString(r.o.Indent)
	}
	r.b.WriteString(s)
	r.b.WriteByte('\n')
	// lambdas with statement bodies are printed right after the line that uses them
	if len(r.lambdas) > 0 {
		ls := r.lambdas
		r.lambdas = nil
		for _, l := range ls {
			r.line(depth+1, "LAMBDA"+r.params(l.Params))
			r.stmts(l.Body, depth+2)
			r.line(depth+1, "END")
		}
	}
}

func (r *renderer) params(ps []string) string {
	var sb strings.Builder
	for _, p := range ps {
		sb.WriteString(" ARG ")
		sb.WriteString(r.name(p, RoleVar))
	}
	return sb.String()
}

func (r *renderer) names(ns []string, role Role) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = r.name(n, role)
	}
	return strings.Join(out, ", ")
}

func (r *renderer) stmts(list []Stmt, d int) {
	for _, s := range list {
		r.stmt(s, d)
	}
}

func (r *renderer) stmt(s Stmt, d int) {
	switch s := s.(type) {
	case nil:
	case *Func:
		r.line(d, "FUN "+r.name(s.Name, RoleFunc)+r.params(s.Params))
		r.stmts(s.Body, d+1)
		r.line(d, "END")
	case *Class:
		r.line(d, "CLASS "+r.name(s.Name, RoleType))
		r.stmts(s.Body, d+1)
		r.line(d, "END")
	case *Field:
		r.line(d, "FIELD "+r.name(s.Name, RoleVar))
	case *VarInit:
		if len(s.Names) == 0 {
			if s.Value != nil {
				r.line(d, "EXPR "+r.expr(s.Value))
			}
			return
		}
		if s.Value == nil {
			r.line(d, "VAR_INIT "+r.names(s.Names, RoleVar))
		} else {
			r.line(d, "VAR_INIT "+r.names(s.Names, RoleVar)+" = "+r.expr(s.Value))
		}
	case *Assign:
		ts := make([]string, len(s.Targets))
		for i, t := range s.Targets {
			ts[i] = r.expr(t)
		}
		r.line(d, "ASSIGN "+strings.Join(ts, ", ")+" = "+r.exprOr(s.Value))
	case *ExprStmt:
		if s.X == nil {
			return
		}
		if _, ok := s.X.(*Call); ok {
			r.line(d, r.expr(s.X))
		} else {
			r.line(d, "EXPR "+r.expr(s.X))
		}
	case *If:
		for i, b := range s.Branches {
			kw := "IF "
			if i > 0 {
				kw = "ELIF "
			}
			r.line(d, kw+r.exprOr(b.Cond))
			r.stmts(b.Body, d+1)
		}
		if len(s.Else) > 0 {
			r.line(d, "ELSE")
			r.stmts(s.Else, d+1)
		}
		r.line(d, "END")
	case *Switch:
		if s.Subject != nil {
			r.line(d, "SWITCH "+r.expr(s.Subject))
		} else {
			r.line(d, "SWITCH")
		}
		for _, c := range s.Cases {
			vs := make([]string, len(c.Values))
			for i, v := range c.Values {
				vs[i] = r.expr(v)
			}
			r.line(d+1, strings.TrimSpace("CASE "+strings.Join(vs, ", ")))
			r.stmts(c.Body, d+2)
		}
		if s.HasDef || len(s.Default) > 0 {
			r.line(d+1, "DEFAULT")
			r.stmts(s.Default, d+2)
		}
		r.line(d, "END")
	case *For:
		vs := s.Vars
		if len(vs) > 1 {
			// drop blank identifiers: for _, v := range xs  ==  for v in xs
			kept := vs[:0:0]
			for _, v := range vs {
				if v != "_" {
					kept = append(kept, v)
				}
			}
			vs = kept
		}
		vars := r.names(vs, RoleVar)
		if vars == "" {
			vars = r.name("_", RoleVar)
		}
		r.line(d, "FOR "+vars+" IN "+r.exprOr(s.Iter))
		r.stmts(s.Body, d+1)
		r.line(d, "END")
	case *While:
		if s.Do {
			r.line(d, "DO")
			r.stmts(s.Body, d+1)
			r.line(d, "WHILE "+r.exprOr(s.Cond))
			return
		}
		r.line(d, "WHILE "+r.exprOr(s.Cond))
		r.stmts(s.Body, d+1)
		r.line(d, "END")
	case *Return:
		if s.X == nil {
			r.line(d, "RETURN")
		} else {
			r.line(d, "RETURN "+r.expr(s.X))
		}
	case *Break:
		r.line(d, "BREAK")
	case *Continue:
		r.line(d, "CONTINUE")
	case *Throw:
		if s.X == nil {
			r.line(d, "THROW")
		} else {
			r.line(d, "THROW "+r.expr(s.X))
		}
	case *Try:
		r.line(d, "TRY")
		r.stmts(s.Body, d+1)
		for _, c := range s.Catches {
			if c.Var != "" {
				r.line(d, "CATCH "+r.name(c.Var, RoleVar))
			} else {
				r.line(d, "CATCH")
			}
			r.stmts(c.Body, d+1)
		}
		if s.HasFinally || len(s.Finally) > 0 {
			r.line(d, "FINALLY")
			r.stmts(s.Finally, d+1)
		}
		r.line(d, "END")
	case *Import:
		r.line(d, "IMPORT "+r.name(s.Name, RoleModule))
	case *Output:
		r.line(d, "OUTPUT "+r.exprOr(s.X))
	case *Keyword:
		if s.X == nil {
			r.line(d, s.Word)
		} else {
			r.line(d, s.Word+" "+r.expr(s.X))
		}
	case *Block:
		h := "BLOCK"
		if s.Kind != "" {
			h += " " + s.Kind
		}
		if s.Name != "" {
			h += " " + r.name(s.Name, RoleVar)
		}
		for _, l := range s.Labels {
			h += " " + r.expr(l)
		}
		r.line(d, h)
		r.stmts(s.Body, d+1)
		r.line(d, "END")
	case *Query:
		parts := []string{"QUERY " + s.Verb}
		for _, c := range s.Clauses {
			es := make([]string, len(c.Exprs))
			for i, e := range c.Exprs {
				es[i] = r.expr(e)
			}
			p := c.Keyword
			if len(es) > 0 {
				if p != "" {
					p += " "
				}
				p += strings.Join(es, ", ")
			}
			if p != "" {
				parts = append(parts, p)
			}
		}
		r.line(d, strings.Join(parts, " "))
	default:
		r.line(d, fmt.Sprintf("# unsupported %T", s))
	}
}

func (r *renderer) exprOr(e Expr) string {
	if e == nil {
		return "EXPR"
	}
	return r.expr(e)
}

func isWordOp(op string) bool {
	for _, c := range op {
		if !unicode.IsLetter(c) && c != '_' {
			return false
		}
	}
	return op != ""
}

func (r *renderer) sub(e Expr) string {
	switch e.(type) {
	case *Binary, *Ternary:
		return "(" + r.expr(e) + ")"
	}
	return r.expr(e)
}

func (r *renderer) expr(e Expr) string {
	switch e := e.(type) {
	case nil:
		return "EXPR"
	case *Ident:
		return r.name(e.Name, e.Role)
	case *Lit:
		return r.lit(e)
	case *Binary:
		return r.sub(e.L) + " " + e.Op + " " + r.sub(e.R)
	case *Unary:
		if isWordOp(e.Op) {
			return e.Op + " " + r.sub(e.X)
		}
		return e.Op + r.sub(e.X)
	case *Call:
		return r.call(e)
	case *Member:
		if _, ok := e.X.(*Self); ok || e.X == nil {
			return r.name(e.Field, RoleVar)
		}
		return r.expr(e.X) + "." + r.name(e.Field, RoleVar)
	case *Index:
		return r.expr(e.X) + "[" + r.exprOr(e.I) + "]"
	case *List:
		return "[" + r.exprList(e.Items) + "]"
	case *Map:
		ps := make([]string, len(e.Pairs))
		for i, p := range e.Pairs {
			ps[i] = r.exprOr(p.K) + ": " + r.exprOr(p.V)
		}
		return "{" + strings.Join(ps, ", ") + "}"
	case *Lambda:
		if len(e.Body) == 1 {
			if ret, ok := e.Body[0].(*Return); ok && ret.X != nil && !containsLambda(ret.X) {
				return "LAMBDA(" + r.names(e.Params, RoleVar) + ") => " + r.expr(ret.X)
			}
			if es, ok := e.Body[0].(*ExprStmt); ok && es.X != nil && !containsLambda(es.X) {
				return "LAMBDA(" + r.names(e.Params, RoleVar) + ") => " + r.expr(es.X)
			}
		}
		r.lambdas = append(r.lambdas, e)
		return "LAMBDA"
	case *Ternary:
		return "(" + r.exprOr(e.C) + " ? " + r.exprOr(e.A) + " : " + r.exprOr(e.B) + ")"
	case *Self:
		return "SELF"
	case *Opaque:
		return "EXPR"
	}
	return "EXPR"
}

func containsLambda(e Expr) bool {
	found := false
	WalkExpr(e, func(x Expr) {
		if _, ok := x.(*Lambda); ok {
			found = true
		}
	})
	return found
}

func (r *renderer) exprList(es []Expr) string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = r.exprOr(e)
	}
	return strings.Join(out, ", ")
}

func (r *renderer) call(c *Call) string {
	args := c.Args
	if c.Recv != nil {
		args = append([]Expr{c.Recv}, args...)
	}
	if c.New {
		return "NEW " + r.name(JoinName(c.Name), RoleType) + "(" + r.exprList(args) + ")"
	}
	return "CALL " + r.name(JoinName(c.Name), RoleCall) + "(" + r.exprList(args) + ")"
}

func (r *renderer) lit(l *Lit) string {
	switch l.Kind {
	case LitBool:
		if strings.EqualFold(l.Value, "true") || l.Value == "1" || strings.EqualFold(l.Value, "#t") || strings.EqualFold(l.Value, "t") || strings.EqualFold(l.Value, ".true.") || strings.EqualFold(l.Value, "$true") {
			return "TRUE"
		}
		return "FALSE"
	case LitNil:
		return "NIL"
	case LitNum:
		if r.o.KeepLiterals {
			return l.Value
		}
		return "NUM"
	default:
		if r.o.KeepLiterals {
			return strconv.Quote(l.Value)
		}
		return "STR"
	}
}

// JoinName joins a callee path into one camelCase identifier:
// ["db","exec"] -> "dbExec", ["fmt","Println"] -> "fmtPrintln".
func JoinName(parts []string) string {
	var sb strings.Builder
	first := true
	for _, p := range parts {
		p = strings.Trim(p, "$@:&*.!? \t\r\n")
		if p == "" {
			continue
		}
		if first {
			sb.WriteString(p)
			first = false
			continue
		}
		rn, size := utf8.DecodeRuneInString(p)
		sb.WriteRune(unicode.ToUpper(rn))
		sb.WriteString(p[size:])
	}
	return sb.String()
}
