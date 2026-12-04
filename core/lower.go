package core

import "strings"

var iterNames = map[string]bool{
	"iter": true, "iteri": true, "each": true, "foreach": true, "for_each": true,
	"foreach_": true, "ForEach": true, "forEach": true, "each_with_index": true,
}

var iterModules = map[string]bool{
	"List": true, "Array": true, "Seq": true, "Enum": true, "Stream": true, "lists": true,
	"Hashtbl": true, "Map": true, "Set": true, "Iterator": true, "Base": true, "purrr": true,
}

// LowerIteration rewrites statement-level iteration calls that take a
// lambda (List.iter (fun x -> ...) xs, Enum.each(xs, fn x -> ... end),
// lists:foreach(fun(X) -> ... end, Xs), xs.forEach(x => ...)) into For loops
// so that they look like the for-each loops of other languages.
func LowerIteration(body []Stmt) []Stmt {
	for i, s := range body {
		switch s := s.(type) {
		case *ExprStmt:
			if f := iterCall(s.X); f != nil {
				body[i] = f
				f.Body = LowerIteration(f.Body)
			} else {
				lowerExpr(s.X)
			}
		case *Func:
			s.Body = LowerIteration(s.Body)
		case *Class:
			s.Body = LowerIteration(s.Body)
		case *If:
			for j := range s.Branches {
				s.Branches[j].Body = LowerIteration(s.Branches[j].Body)
			}
			s.Else = LowerIteration(s.Else)
		case *Switch:
			for j := range s.Cases {
				s.Cases[j].Body = LowerIteration(s.Cases[j].Body)
			}
			s.Default = LowerIteration(s.Default)
		case *For:
			s.Body = LowerIteration(s.Body)
		case *While:
			s.Body = LowerIteration(s.Body)
		case *Try:
			s.Body = LowerIteration(s.Body)
			for j := range s.Catches {
				s.Catches[j].Body = LowerIteration(s.Catches[j].Body)
			}
			s.Finally = LowerIteration(s.Finally)
		case *Block:
			s.Body = LowerIteration(s.Body)
		case *VarInit:
			lowerExpr(s.Value)
		case *Assign:
			lowerExpr(s.Value)
		case *Return:
			lowerExpr(s.X)
		}
	}
	return body
}

func lowerExpr(e Expr) {
	WalkExpr(e, func(x Expr) {
		if l, ok := x.(*Lambda); ok {
			l.Body = LowerIteration(l.Body)
		}
	})
}

func iterCall(e Expr) *For {
	c, ok := e.(*Call)
	if !ok || c.New || len(c.Name) == 0 {
		return nil
	}
	last := c.Name[len(c.Name)-1]
	if !iterNames[last] && !iterNames[strings.ToLower(last)] {
		return nil
	}
	var lam *Lambda
	var others []Expr
	for _, a := range c.Args {
		if l, ok := a.(*Lambda); ok && lam == nil {
			lam = l
			continue
		}
		others = append(others, a)
	}
	if lam == nil {
		return nil
	}
	var coll Expr
	switch {
	case c.Recv != nil && len(others) == 0:
		coll = c.Recv
	case len(others) == 1:
		coll = others[0]
		if len(c.Name) > 1 && !iterModules[c.Name[0]] {
			return nil // obj.each(x, fn): unknown shape
		}
	case len(others) == 0 && len(c.Name) > 1 && !iterModules[c.Name[0]]:
		var x Expr = Var(c.Name[0])
		for _, p := range c.Name[1 : len(c.Name)-1] {
			x = &Member{X: x, Field: p}
		}
		coll = x
	default:
		return nil
	}
	return &For{Vars: lam.Params, Iter: coll, Body: Untail(lam.Body)}
}

// Untail turns the implicit "return last value" of an expression-oriented
// body into plain statements (used when a lambda body becomes a loop body).
func Untail(body []Stmt) []Stmt {
	n := len(body)
	if n == 0 {
		return body
	}
	switch s := body[n-1].(type) {
	case *Return:
		return append(body[:n-1:n-1], ExprStmtOf(s.X)...)
	case *If:
		for i := range s.Branches {
			s.Branches[i].Body = Untail(s.Branches[i].Body)
		}
		s.Else = Untail(s.Else)
	case *Switch:
		for i := range s.Cases {
			s.Cases[i].Body = Untail(s.Cases[i].Body)
		}
		s.Default = Untail(s.Default)
	}
	return body
}

// ExprStmtOf wraps e as a statement unless it is a no-op value.
func ExprStmtOf(e Expr) []Stmt {
	switch x := e.(type) {
	case nil, *Ident, *Lit, *Self, *Opaque, *Member:
		return nil
	case *Binary:
		if x.Op == ":=" {
			return []Stmt{&Assign{Targets: []Expr{x.L}, Value: x.R}}
		}
	case *Ternary:
		return []Stmt{&If{Branches: []Branch{{Cond: x.C, Body: ExprStmtOf(x.A)}}, Else: ExprStmtOf(x.B)}}
	}
	return []Stmt{&ExprStmt{X: e}}
}

// Tailify makes the final expression statement of body a Return
// (recursively through IF / SWITCH branches).
func Tailify(body []Stmt) []Stmt {
	n := len(body)
	if n == 0 {
		return body
	}
	switch s := body[n-1].(type) {
	case *ExprStmt:
		body[n-1] = &Return{X: s.X}
	case *If:
		for i := range s.Branches {
			s.Branches[i].Body = Tailify(s.Branches[i].Body)
		}
		s.Else = Tailify(s.Else)
	case *Switch:
		for i := range s.Cases {
			s.Cases[i].Body = Tailify(s.Cases[i].Body)
		}
		s.Default = Tailify(s.Default)
	}
	return body
}

// SimplifySwitch turns switches over TRUE / FALSE (Erlang "case C of true ->
// ...; false -> ... end", Elixir "case c do true -> ... end") into If
// statements.
func SimplifySwitch(body []Stmt) []Stmt {
	for i, s := range body {
		switch s := s.(type) {
		case *Switch:
			for j := range s.Cases {
				s.Cases[j].Body = SimplifySwitch(s.Cases[j].Body)
			}
			s.Default = SimplifySwitch(s.Default)
			if s.Subject == nil {
				continue
			}
			var thenB, elseB []Stmt
			ok, hasT := true, false
			for _, c := range s.Cases {
				if len(c.Values) != 1 {
					ok = false
					break
				}
				l, isLit := c.Values[0].(*Lit)
				if !isLit || l.Kind != LitBool {
					ok = false
					break
				}
				if strings.EqualFold(l.Value, "true") {
					thenB, hasT = c.Body, true
				} else {
					elseB = c.Body
				}
			}
			if ok && hasT && len(s.Cases) > 0 {
				if s.HasDef {
					elseB = append(elseB, s.Default...)
				}
				body[i] = &If{Branches: []Branch{{Cond: s.Subject, Body: thenB}}, Else: elseB}
			}
		case *Func:
			s.Body = SimplifySwitch(s.Body)
		case *Class:
			s.Body = SimplifySwitch(s.Body)
		case *If:
			for j := range s.Branches {
				s.Branches[j].Body = SimplifySwitch(s.Branches[j].Body)
			}
			s.Else = SimplifySwitch(s.Else)
		case *For:
			s.Body = SimplifySwitch(s.Body)
		case *While:
			s.Body = SimplifySwitch(s.Body)
		case *Try:
			s.Body = SimplifySwitch(s.Body)
		case *Block:
			s.Body = SimplifySwitch(s.Body)
		}
	}
	return body
}
