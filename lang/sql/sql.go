// Package sql registers the SQL front-end.
//
// Each statement becomes one QUERY line (QUERY SELECT a, b FROM t WHERE ...),
// CREATE TABLE becomes a CLASS with a FIELD per column and CREATE FUNCTION /
// PROCEDURE becomes a FUN. Tables are rendered as types, columns as variables.
package sql

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/sql"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for sql.
var Spec = &tsconv.Spec{
	Name:     "sql",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "sql",
		Aliases:    []string{"mysql", "postgres", "postgresql", "plsql", "tsql", "sqlite"},
		Extensions: []string{".sql", ".ddl", ".dml", ".pgsql", ".psql"},
		Parser:     Spec,
	})
}

func isKw(k string) bool { return strings.HasPrefix(k, "keyword_") }

func table(c *tsconv.Conv, n *tsconv.Node) core.Expr {
	if n == nil {
		return nil
	}
	if or := c.Find(n, "object_reference"); or != nil && n.Kind() != "object_reference" {
		n = or
	}
	name := c.Text(c.F(n, "name"))
	if name == "" {
		name = c.Text(n)
	}
	return &core.Ident{Name: name, Role: core.RoleType}
}

type qb struct {
	c *tsconv.Conv
	q *core.Query
}

func (b *qb) clause(kw string, es ...core.Expr) {
	b.q.Clauses = append(b.q.Clauses, core.QueryClause{Keyword: kw, Exprs: es})
}

func (b *qb) walk(n *tsconv.Node) {
	c := b.c
	switch n.Kind() {
	case "select":
		b.q.Verb = "SELECT"
		if se := c.KidOf(n, "select_expression"); se != nil {
			var es []core.Expr
			for _, t := range c.Kids(se) {
				es = append(es, c.Expr(t))
			}
			b.clause("", es...)
		}
	case "from":
		var rels []core.Expr
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "relation", "object_reference":
				rels = append(rels, table(c, k))
			}
		}
		if len(rels) > 0 {
			b.clause("FROM", rels...)
		}
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "relation", "object_reference":
			default:
				if !isKw(k.Kind()) {
					b.walk(k)
				}
			}
		}
	case "join":
		var rel core.Expr
		var on core.Expr
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "relation", "object_reference":
				rel = table(c, k)
			}
		}
		if p := c.F(n, "predicate"); p != nil {
			on = c.Expr(p)
		}
		b.clause("JOIN", rel)
		if on != nil {
			b.clause("ON", on)
		}
	case "where", "having":
		b.clause(strings.ToUpper(n.Kind()), c.Expr(c.F(n, "predicate")))
	case "order_by", "group_by", "partition_by":
		var es []core.Expr
		for _, k := range c.Kids(n) {
			if !isKw(k.Kind()) {
				es = append(es, c.ValueOfKids(k))
				if k.Kind() == "field" || k.Kind() == "term" {
					es[len(es)-1] = c.Expr(k)
				}
			}
		}
		b.clause(strings.ToUpper(strings.ReplaceAll(n.Kind(), "_", " ")), es...)
	case "limit", "offset":
		b.clause(strings.ToUpper(n.Kind()), c.ValueOfKids(n))
	case "insert":
		b.q.Verb = "INSERT"
		seenValues := false
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "object_reference":
				b.clause("INTO", table(c, k))
			case "keyword_values":
				seenValues = true
			case "list":
				var es []core.Expr
				for _, x := range c.Kids(k) {
					es = append(es, c.Expr(x))
				}
				if seenValues {
					b.clause("VALUES", es...)
				} else {
					b.clause("", es...)
				}
			case "select", "from":
				b.walk(k)
			}
		}
	case "update":
		b.q.Verb = "UPDATE"
		var sets []core.Expr
		for _, k := range c.Kids(n) {
			switch k.Kind() {
			case "relation", "object_reference":
				b.clause("", table(c, k))
			case "assignment":
				sets = append(sets, &core.Binary{Op: ":=", L: c.Expr(c.F(k, "left")), R: c.Expr(c.F(k, "right"))})
			case "where", "from":
				if len(sets) > 0 {
					b.clause("SET", sets...)
					sets = nil
				}
				b.walk(k)
			}
		}
		if len(sets) > 0 {
			b.clause("SET", sets...)
		}
	case "delete":
		b.q.Verb = "DELETE"
	default:
		if b.q.Verb == "" {
			var words []string
			for _, k := range c.Kids(n) {
				if isKw(k.Kind()) {
					words = append(words, strings.ToUpper(c.Text(k)))
				} else {
					break
				}
			}
			if len(words) == 0 {
				words = []string{strings.ToUpper(strings.ReplaceAll(n.Kind(), "_", " "))}
			}
			b.q.Verb = strings.Join(words, " ")
			for _, k := range c.Kids(n) {
				if k.Kind() == "object_reference" {
					b.clause("", table(c, k))
					break
				}
			}
		}
	}
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "program", "block", "transaction":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "statement":
		ks := c.Kids(n)
		if len(ks) == 0 {
			return nil, true
		}
		switch ks[0].Kind() {
		case "create_table":
			ct := ks[0]
			cl := &core.Class{Name: core.IdentName(table(c, c.KidOf(ct, "object_reference")))}
			if t, ok := table(c, c.KidOf(ct, "object_reference")).(*core.Ident); ok {
				cl.Name = t.Name
			}
			if cd := c.KidOf(ct, "column_definitions"); cd != nil {
				for _, col := range c.KidsOf(cd, "column_definition") {
					cl.Body = append(cl.Body, &core.Field{Name: c.Text(c.F(col, "name"))})
				}
			}
			return []core.Stmt{cl}, true
		case "create_function", "create_procedure":
			return []core.Stmt{function(c, ks[0])}, true
		}
		q := &core.Query{}
		b := &qb{c: c, q: q}
		for _, k := range ks {
			b.walk(k)
		}
		return []core.Stmt{q}, true
	}
	return nil, false
}

func function(c *tsconv.Conv, n *tsconv.Node) core.Stmt {
	f := &core.Func{}
	if or := c.KidOf(n, "object_reference"); or != nil {
		f.Name = c.Text(c.F(or, "name"))
	}
	if args := c.KidOf(n, "function_arguments"); args != nil {
		for _, a := range c.Kids(args) {
			if nm := c.F(a, "name"); nm != nil {
				f.Params = append(f.Params, c.Text(nm))
			} else if id := c.KidOf(a, "identifier"); id != nil {
				f.Params = append(f.Params, c.Text(id))
			}
		}
	}
	if body := c.Find(n, "function_body"); body != nil {
		for _, k := range c.Kids(body) {
			if k.Kind() == "statement" {
				f.Body = append(f.Body, c.Stmt(k)...)
			} else if !isKw(k.Kind()) {
				for _, s := range c.Find2Stmts(k) {
					f.Body = append(f.Body, c.Stmt(s)...)
				}
			}
		}
	}
	return f
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	k := n.Kind()
	switch k {
	case "term":
		if v := c.F(n, "value"); v != nil {
			return c.Expr(v), true
		}
	case "field", "column":
		name := c.F(n, "name")
		if name == nil {
			name = c.KidOf(n, "identifier")
		}
		if or := c.KidOf(n, "object_reference"); or != nil {
			return &core.Member{X: table(c, or), Field: c.Text(name)}, true
		}
		return core.Var(c.Text(name)), true
	case "literal":
		t := strings.TrimSpace(c.Text(n))
		lt := strings.ToLower(t)
		switch {
		case lt == "true" || lt == "false":
			return core.Bool(lt), true
		case lt == "null":
			return core.Nil(), true
		case strings.HasPrefix(t, "'") || strings.HasPrefix(t, "\""):
			return core.Str(tsconv.Unquote(t)), true
		}
		return core.Num(t), true
	case "binary_expression":
		op := c.F(n, "operator")
		ot := c.Text(op)
		return &core.Binary{Op: core.NormOp(ot), L: c.Expr(c.F(n, "left")), R: c.Expr(c.F(n, "right"))}, true
	case "unary_expression":
		return &core.Unary{Op: core.NormOp(c.Text(c.F(n, "operator"))), X: c.Expr(c.F(n, "operand"))}, true
	case "invocation":
		name := ""
		if or := c.KidOf(n, "object_reference"); or != nil {
			name = c.Text(c.F(or, "name"))
		}
		var args []core.Expr
		for _, t := range c.FAll(n, "parameter") {
			args = append(args, c.Expr(t))
		}
		if len(args) == 0 {
			for _, t := range c.KidsOf(n, "term") {
				args = append(args, c.Expr(t))
			}
		}
		return &core.Call{Name: []string{name}, Args: args}, true
	case "all_fields":
		return core.Var("*"), true
	case "subquery", "parenthesized_expression":
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0]), true
		}
	case "list":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "object_reference":
		return table(c, n), true
	case "parameter":
		return core.Var(c.Text(n)), true
	}
	if isKw(k) {
		t := strings.ToLower(c.Text(n))
		switch t {
		case "true", "false":
			return core.Bool(t), true
		case "null":
			return core.Nil(), true
		}
		return core.Str(strings.ToUpper(t)), true
	}
	return nil, false
}
