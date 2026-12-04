package core

import "strings"

// NormOp maps an operator spelling from any language to the canonical one.
// Comparison and arithmetic operators keep their C spelling; boolean
// operators become words (AND, OR, NOT, XOR).
func NormOp(op string) string {
	o := strings.TrimSpace(op)
	l := strings.ToLower(o)
	switch l {
	case "&&", "and", "andalso", "-and", ".and.", "and also":
		return "AND"
	case "||", "or", "orelse", "-or", ".or.", "or else":
		return "OR"
	case "!", "not", "-not", ".not.", "\\+":
		return "NOT"
	case "xor", "-xor", ".xor.", ".neqv.":
		return "XOR"
	case "===", "==", "=", "=:=", "-eq", ".eq.", "eq", "-ceq", "-ieq", "is equal to", "equal", "equals":
		return "=="
	case "!==", "!=", "<>", "~=", "/=", "=/=", "-ne", ".ne.", "ne", "-cne", "-ine", "≠", ".neq.", "not =", "not equal":
		return "!="
	case "<=", "=<", "-le", ".le.", "le", "≤", "less or equal":
		return "<="
	case ">=", "-ge", ".ge.", "ge", "≥", "greater or equal":
		return ">="
	case "<", "-lt", ".lt.", "lt", "less", "less than":
		return "<"
	case ">", "-gt", ".gt.", "gt", "greater", "greater than":
		return ">"
	case "mod", "rem", "%", "%%":
		return "%"
	case "div", "//", "\\":
		return "//"
	case "**", "^^", "pow":
		return "**"
	case "<<", "shl", "bsl", "-shl":
		return "<<"
	case ">>", "shr", "bsr", "-shr", ">>>":
		return ">>"
	case "band", "-band":
		return "&"
	case "bor", "-bor":
		return "|"
	case "bxor", "-bxor":
		return "^"
	case "in", "-in", "-contains", "%in%":
		return "IN"
	case "not in", "-notin", "-notcontains":
		return "NOT IN"
	case "is", "-is", "instanceof", "is_a", "isa", "istype":
		return "IS"
	case "is not", "-isnot", "isnot":
		return "IS NOT"
	case "like", "-like", "-match", "=~", "~":
		return "MATCH"
	case "-notlike", "-notmatch", "!~":
		return "NOT MATCH"
	case "??", "?:", "//=":
		return "??"
	case "..", "...", "..=", "..<", ":":
		return ".."
	case "<-", "<<-", ":=":
		// assignment spelled inside an expression
		return ":="
	}
	return o
}

// CompoundOp splits "+=" style operators. It returns the binary operator and
// true when op is a compound assignment.
func CompoundOp(op string) (string, bool) {
	o := strings.TrimSpace(op)
	switch o {
	case "=", ":=", "<-", "<<-", "==":
		return "", false
	case "||=":
		return "OR", true
	case "&&=":
		return "AND", true
	case "??=":
		return "??", true
	case ".=", "..=":
		return "+", true
	}
	if len(o) >= 2 && strings.HasSuffix(o, "=") {
		return NormOp(o[:len(o)-1]), true
	}
	return "", false
}

// NewCall builds a call expression from a name path.
func NewCall(args []Expr, name ...string) *Call {
	return &Call{Name: name, Args: args}
}

// Var is a shortcut for a variable identifier.
func Var(name string) *Ident { return &Ident{Name: name, Role: RoleVar} }

// Num, Str, Bool and Nil build literals.
func Num(v string) *Lit  { return &Lit{Kind: LitNum, Value: v} }
func Str(v string) *Lit  { return &Lit{Kind: LitStr, Value: v} }
func Bool(v string) *Lit { return &Lit{Kind: LitBool, Value: v} }
func Nil() *Lit          { return &Lit{Kind: LitNil, Value: "nil"} }

// IncDec builds "x = x + 1" / "x = x - 1".
func IncDec(target Expr, op string) *Assign {
	bop := "+"
	if strings.Contains(op, "-") {
		bop = "-"
	}
	return &Assign{Targets: []Expr{target}, Value: &Binary{Op: bop, L: target, R: Num("1")}}
}

// AssignOp builds an assignment, expanding compound operators.
func AssignOp(targets []Expr, op string, value Expr) *Assign {
	if bop, ok := CompoundOp(op); ok && len(targets) == 1 {
		return &Assign{Targets: targets, Value: &Binary{Op: bop, L: targets[0], R: value}}
	}
	return &Assign{Targets: targets, Value: value}
}

// IsCall reports whether e is a call expression.
func IsCall(e Expr) bool { _, ok := e.(*Call); return ok }

// WalkExpr calls fn for e and every sub-expression (not entering lambda bodies).
func WalkExpr(e Expr, fn func(Expr)) {
	if e == nil {
		return
	}
	fn(e)
	switch e := e.(type) {
	case *Binary:
		WalkExpr(e.L, fn)
		WalkExpr(e.R, fn)
	case *Unary:
		WalkExpr(e.X, fn)
	case *Call:
		WalkExpr(e.Recv, fn)
		for _, a := range e.Args {
			WalkExpr(a, fn)
		}
	case *Member:
		WalkExpr(e.X, fn)
	case *Index:
		WalkExpr(e.X, fn)
		WalkExpr(e.I, fn)
	case *List:
		for _, a := range e.Items {
			WalkExpr(a, fn)
		}
	case *Map:
		for _, p := range e.Pairs {
			WalkExpr(p.K, fn)
			WalkExpr(p.V, fn)
		}
	case *Ternary:
		WalkExpr(e.C, fn)
		WalkExpr(e.A, fn)
		WalkExpr(e.B, fn)
	}
}

// IdentName returns the plain name of an identifier, member chain or self
// reference used as a declaration target ("" if not a name).
func IdentName(e Expr) string {
	switch e := e.(type) {
	case *Ident:
		return e.Name
	case *Member:
		if _, ok := e.X.(*Self); ok {
			return e.Field
		}
		p := IdentName(e.X)
		if p == "" {
			return e.Field
		}
		return p + "." + e.Field
	}
	return ""
}

// CalleePath flattens a callee expression into a name path. ok is false when
// the receiver is not a pure chain of names (then rest holds the receiver
// expression that should be passed as Call.Recv).
func CalleePath(e Expr) (path []string, rest Expr) {
	switch e := e.(type) {
	case *Ident:
		return []string{e.Name}, nil
	case *Self:
		return nil, nil
	case *Member:
		p, r := CalleePath(e.X)
		if r != nil {
			return []string{e.Field}, e.X
		}
		return append(p, e.Field), nil
	}
	return nil, e
}

// MakeCall builds a Call for callee(args), handling method receivers: pure
// name chains are joined into the call name, other receivers become Recv.
func MakeCall(callee Expr, args []Expr) *Call {
	if m, ok := callee.(*Member); ok {
		p, rest := CalleePath(m.X)
		if rest != nil {
			return &Call{Name: []string{m.Field}, Recv: m.X, Args: args}
		}
		return &Call{Name: append(p, m.Field), Args: args}
	}
	p, rest := CalleePath(callee)
	if rest != nil {
		if c, ok := rest.(*Call); ok {
			// f()(x): call the result
			return &Call{Name: []string{"call"}, Recv: c, Args: args}
		}
		return &Call{Name: []string{"call"}, Recv: rest, Args: args}
	}
	return &Call{Name: p, Args: args}
}
