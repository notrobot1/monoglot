package core

// PromoteAssignments rewrites the first assignment to a plain name inside each
// scope (module, function, lambda, class) into a VarInit. Dynamic languages
// (Python, Julia, R, shell, ...) have no declarations, so without this pass
// "x = 1" would print as ASSIGN while the same code in Go or C# prints as
// VAR_INIT. Parameters and names already declared in the scope are left as
// ASSIGN.
func PromoteAssignments(body []Stmt) []Stmt {
	promoteScope(body, map[string]bool{})
	return body
}

func promoteScope(body []Stmt, declared map[string]bool) {
	for i, s := range body {
		switch s := s.(type) {
		case *Assign:
			if len(s.Targets) == 1 {
				if id, ok := s.Targets[0].(*Ident); ok && id.Role == RoleVar && !declared[id.Name] {
					if b, ok := s.Value.(*Binary); !ok || !refersTo(b, id.Name) {
						declared[id.Name] = true
						body[i] = &VarInit{Names: []string{id.Name}, Value: s.Value}
						promoteExpr(s.Value)
						continue
					}
				}
			} else {
				all := true
				var names []string
				for _, t := range s.Targets {
					id, ok := t.(*Ident)
					if !ok || declared[id.Name] {
						all = false
						break
					}
					names = append(names, id.Name)
				}
				if all && len(names) > 0 {
					for _, n := range names {
						declared[n] = true
					}
					body[i] = &VarInit{Names: names, Value: s.Value}
					promoteExpr(s.Value)
					continue
				}
			}
			promoteExpr(s.Value)
		case *VarInit:
			for _, n := range s.Names {
				declared[n] = true
			}
			promoteExpr(s.Value)
		case *Func:
			inner := map[string]bool{}
			for _, p := range s.Params {
				inner[p] = true
			}
			promoteScope(s.Body, inner)
		case *Class:
			promoteScope(s.Body, map[string]bool{})
		case *If:
			for _, b := range s.Branches {
				promoteExpr(b.Cond)
				promoteScope(b.Body, declared)
			}
			promoteScope(s.Else, declared)
		case *Switch:
			for _, c := range s.Cases {
				promoteScope(c.Body, declared)
			}
			promoteScope(s.Default, declared)
		case *For:
			for _, v := range s.Vars {
				declared[v] = true
			}
			promoteScope(s.Body, declared)
		case *While:
			promoteScope(s.Body, declared)
		case *Try:
			promoteScope(s.Body, declared)
			for _, c := range s.Catches {
				if c.Var != "" {
					declared[c.Var] = true
				}
				promoteScope(c.Body, declared)
			}
			promoteScope(s.Finally, declared)
		case *Block:
			promoteScope(s.Body, declared)
		case *ExprStmt:
			promoteExpr(s.X)
		case *Return:
			promoteExpr(s.X)
		}
	}
}

func refersTo(e Expr, name string) bool {
	found := false
	WalkExpr(e, func(x Expr) {
		if id, ok := x.(*Ident); ok && id.Name == name {
			found = true
		}
	})
	return found
}

func promoteExpr(e Expr) {
	WalkExpr(e, func(x Expr) {
		if l, ok := x.(*Lambda); ok {
			inner := map[string]bool{}
			for _, p := range l.Params {
				inner[p] = true
			}
			promoteScope(l.Body, inner)
		}
	})
}
