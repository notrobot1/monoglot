// Package cobol registers the COBOL front-end.
//
// tree-sitter-cobol produces a flat list of statements with header and END-x
// marker nodes (if_header ... else_header ... END-IF, a period closing every
// open scope). This package rebuilds the nesting with a stack.
package cobol

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/cobol"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for cobol.
var Spec = &tsconv.Spec{
	Name:     "cobol",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "cobol",
		Aliases:    []string{"cbl"},
		Extensions: []string{".cob", ".cbl", ".cpy", ".cobol"},
		Parser:     Spec,
	})
}

// frame is an open scope while rebuilding the nesting.
type frame struct {
	kind   string // "if", "loop", "eval", "func", "root"
	node   core.Stmt
	target *[]core.Stmt
	// loop lowering
	post []core.Stmt
}

type builder struct {
	c     *tsconv.Conv
	stack []*frame
	root  []core.Stmt
}

func (b *builder) top() *frame { return b.stack[len(b.stack)-1] }

func (b *builder) emit(s ...core.Stmt) {
	t := b.top()
	*t.target = append(*t.target, s...)
}

func (b *builder) closeUntil(kind string) {
	for len(b.stack) > 1 {
		f := b.top()
		b.closeTop()
		if f.kind == kind {
			return
		}
	}
}

func (b *builder) closeTop() {
	f := b.top()
	b.stack = b.stack[:len(b.stack)-1]
	if f.kind == "loop" && len(f.post) > 0 {
		if w, ok := f.node.(*core.While); ok {
			w.Body = append(w.Body, f.post...)
		}
	}
}

// period closes every open IF / loop / EVALUATE (end of sentence).
func (b *builder) period() {
	for len(b.stack) > 1 && b.top().kind != "func" {
		b.closeTop()
	}
}

func (b *builder) push(kind string, node core.Stmt, target *[]core.Stmt) *frame {
	f := &frame{kind: kind, node: node, target: target}
	b.stack = append(b.stack, f)
	return f
}

func (b *builder) procedure(n *tsconv.Node) {
	c := b.c
	for _, k := range c.Kids(n) {
		switch k.Kind() {
		case "period":
			b.period()
		case "paragraph_header", "section_header":
			for len(b.stack) > 1 {
				b.closeTop()
			}
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(c.Text(k)), "."))
			name = strings.TrimSpace(strings.TrimSuffix(name, " SECTION"))
			f := &core.Func{Name: name}
			b.emit(f)
			b.push("func", f, &f.Body)
		case "if_header":
			s := &core.If{Branches: []core.Branch{{Cond: c.Expr(c.F(k, "condition"))}}}
			b.emit(s)
			b.push("if", s, &s.Branches[0].Body)
		case "else_if_header", "else_header":
			// find the innermost IF
			for len(b.stack) > 1 && b.top().kind != "if" {
				b.closeTop()
			}
			if b.top().kind != "if" {
				continue
			}
			s := b.top().node.(*core.If)
			if k.Kind() == "else_if_header" {
				s.Branches = append(s.Branches, core.Branch{Cond: c.Expr(c.F(k, "condition"))})
				b.top().target = &s.Branches[len(s.Branches)-1].Body
			} else {
				b.top().target = &s.Else
			}
		case "END_IF":
			b.closeUntil("if")
		case "perform_statement_loop":
			b.loop(k)
		case "END_PERFORM":
			b.closeUntil("loop")
		case "evaluate_header":
			s := &core.Switch{}
			if sub := c.KidOf(k, "evaluate_subject"); sub != nil {
				s.Subject = c.ValueOfKids(sub)
			}
			b.emit(s)
			b.push("eval", s, nil)
		case "when", "when_other":
			for len(b.stack) > 1 && b.top().kind != "eval" {
				b.closeTop()
			}
			if b.top().kind != "eval" {
				continue
			}
			s := b.top().node.(*core.Switch)
			if k.Kind() == "when_other" {
				s.HasDef = true
				b.top().target = &s.Default
				continue
			}
			s.Cases = append(s.Cases, core.Case{Values: c.Exprs(c.Kids(k))})
			b.top().target = &s.Cases[len(s.Cases)-1].Body
		case "END_EVALUATE":
			b.closeUntil("eval")
		default:
			if b.top().target == nil {
				continue
			}
			b.emit(b.statement(k)...)
		}
	}
	for len(b.stack) > 1 {
		b.closeTop()
	}
}

func (b *builder) loop(k *tsconv.Node) {
	c := b.c
	opt := c.F(k, "option")
	var until, times *tsconv.Node
	var varying *tsconv.Node
	if opt != nil {
		until = c.F(opt, "until")
		times = c.F(opt, "times")
		varying = c.F(opt, "varying")
	}
	// PERFORM para UNTIL ... (out-of-line loop)
	var call []core.Stmt
	if p := c.F(k, "procedure"); p != nil {
		call = []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{label(c, p)}}}}
	}
	switch {
	case varying != nil:
		v := c.KidOf(varying, "qualified_word")
		from := c.Expr(c.F(varying, "from"))
		by := c.F(varying, "by")
		u := c.F(varying, "until")
		var step core.Expr = core.Num("1")
		if by != nil {
			step = c.Expr(by)
		}
		target := c.Expr(v)
		b.emit(&core.Assign{Targets: []core.Expr{target}, Value: from})
		w := &core.While{Cond: &core.Unary{Op: "NOT", X: c.Expr(u)}, Body: call}
		b.emit(w)
		f := b.push("loop", w, &w.Body)
		f.post = []core.Stmt{&core.Assign{Targets: []core.Expr{target}, Value: &core.Binary{Op: "+", L: target, R: step}}}
	case until != nil:
		w := &core.While{Cond: &core.Unary{Op: "NOT", X: c.Expr(until)}, Body: call}
		b.emit(w)
		b.push("loop", w, &w.Body)
	case times != nil:
		f := &core.For{Vars: []string{"_"}, Iter: &core.Binary{Op: "..", L: core.Num("1"), R: c.Expr(times)}, Body: call}
		b.emit(f)
		b.push("loop", f, &f.Body)
	default:
		w := &core.While{Cond: core.Bool("true"), Body: call}
		b.emit(w)
		b.push("loop", w, &w.Body)
	}
	if call != nil {
		// out-of-line perform has no END-PERFORM
		b.closeTop()
	}
}

func label(c *tsconv.Conv, n *tsconv.Node) string {
	if q := c.Find(n, "qualified_word"); q != nil {
		return c.Text(q)
	}
	return strings.TrimSpace(c.Text(n))
}

func (b *builder) statement(k *tsconv.Node) []core.Stmt {
	c := b.c
	v := func(fields ...string) core.Expr { return c.Expr(c.F(k, fields...)) }
	switch k.Kind() {
	case "move_statement":
		var out []core.Stmt
		src := v("src")
		for _, d := range c.FAll(k, "dst") {
			out = append(out, &core.Assign{Targets: []core.Expr{c.Expr(d)}, Value: src})
		}
		return out
	case "add_statement", "subtract_statement", "multiply_statement", "divide_statement":
		op := map[string]string{"add_statement": "+", "subtract_statement": "-", "multiply_statement": "*", "divide_statement": "/"}[k.Kind()]
		a := c.F(k, "from", "x", "val1", "by")
		bn := c.F(k, "to", "val2", "into")
		if k.Kind() == "subtract_statement" {
			a, bn = c.F(k, "x"), c.F(k, "from")
		}
		g := c.F(k, "giving")
		if a == nil || bn == nil {
			ks := c.Kids(k)
			if len(ks) >= 2 {
				a, bn = ks[0], ks[1]
			}
		}
		if g != nil {
			return []core.Stmt{&core.Assign{Targets: []core.Expr{c.Expr(g)}, Value: &core.Binary{Op: op, L: c.Expr(a), R: c.Expr(bn)}}}
		}
		t := c.Expr(bn)
		if k.Kind() == "multiply_statement" || k.Kind() == "divide_statement" {
			return []core.Stmt{&core.Assign{Targets: []core.Expr{t}, Value: &core.Binary{Op: op, L: t, R: c.Expr(a)}}}
		}
		return []core.Stmt{&core.Assign{Targets: []core.Expr{t}, Value: &core.Binary{Op: op, L: t, R: c.Expr(a)}}}
	case "compute_statement":
		return []core.Stmt{&core.Assign{Targets: []core.Expr{v("left")}, Value: v("right")}}
	case "display_statement", "accept_statement", "write_statement", "read_statement", "open_statement", "close_statement", "rewrite_statement", "delete_statement", "start_statement", "initialize_statement", "inspect_statement", "string_statement", "unstring_statement", "sort_statement", "merge_statement", "release_statement", "set_statement", "search_statement", "cancel_statement", "allocate_statement":
		name := strings.TrimSuffix(k.Kind(), "_statement")
		if k.Kind() == "set_statement" {
			ks := c.Kids(k)
			if len(ks) == 2 {
				return []core.Stmt{&core.Assign{Targets: []core.Expr{c.Expr(ks[0])}, Value: c.Expr(ks[1])}}
			}
		}
		var args []core.Expr
		for _, x := range c.Kids(k) {
			if strings.HasPrefix(x.Kind(), "END_") {
				continue
			}
			args = append(args, c.Expr(x))
		}
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{name}, Args: args}}}
	case "call_statement":
		name := tsconv.Unquote(c.Text(c.F(k, "x")))
		var args []core.Expr
		for _, u := range c.FAll(k, "using") {
			for _, x := range c.Kids(u) {
				args = append(args, c.Expr(x))
			}
		}
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{name}, Args: args}}}
	case "perform_statement_call_proc":
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{label(c, c.F(k, "procedure"))}}}}
	case "goback_statement", "exit_statement":
		if strings.Contains(strings.ToUpper(c.Text(k)), "PERFORM") {
			return []core.Stmt{&core.Break{}}
		}
		return []core.Stmt{&core.Return{}}
	case "stop_statement":
		return []core.Stmt{&core.Keyword{Word: "STOP"}}
	case "goto_statement":
		return []core.Stmt{&core.Keyword{Word: "GOTO"}}
	case "continue_statement", "next_sentence_statement", "copy_statement":
		return nil
	}
	return nil
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "start", "program_definition", "function_definition":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "identification_division", "environment_division", "end_program", "configuration_section", "input_output_section":
		return nil, true
	case "data_division", "working_storage_section", "local_storage_section", "linkage_section", "file_section":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "data_description":
		name := c.Text(c.KidOf(n, "entry_name"))
		if name == "" || strings.EqualFold(name, "FILLER") {
			return nil, true
		}
		var val core.Expr
		if vc := c.KidOf(n, "value_clause"); vc != nil {
			if vi := c.KidOf(vc, "value_item"); vi != nil {
				val = c.ValueOfKids(vi)
			}
		}
		return []core.Stmt{&core.VarInit{Names: []string{name}, Value: val}}, true
	case "procedure_division":
		b := &builder{c: c}
		b.stack = []*frame{{kind: "root", target: &b.root}}
		b.procedure(n)
		return b.root, true
	}
	return nil, false
}

var prec = map[string]int{"OR": 1, "AND": 2, "==": 4, "!=": 4, "<": 4, ">": 4, "<=": 4, ">=": 4, "+": 5, "-": 5, "*": 6, "/": 6, "**": 7}

func opText(c *tsconv.Conv, n *tsconv.Node) string {
	switch n.Kind() {
	case "gt":
		return ">"
	case "lt":
		return "<"
	case "ge":
		return ">="
	case "le":
		return "<="
	case "eq":
		return "=="
	case "ne":
		return "!="
	case "AND":
		return "AND"
	case "OR":
		return "OR"
	}
	return core.NormOp(c.Text(n))
}

func isOp(n *tsconv.Node) bool {
	switch n.Kind() {
	case "gt", "lt", "ge", "le", "eq", "ne", "AND", "OR", "+", "-", "*", "/", "**":
		return true
	}
	return false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "qualified_word", "WORD", "arithmetic_x", "label":
		t := strings.TrimSpace(c.Text(n))
		if n.Kind() == "arithmetic_x" {
			if q := c.KidOf(n, "qualified_word"); q != nil {
				t = c.Text(q)
			}
		}
		return core.Var(t), true
	case "number", "integer", "decimal":
		return core.Num(strings.TrimSpace(c.Text(n))), true
	case "string", "x_string", "n_string":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "expr", "evaluate_subject":
		var operands []core.Expr
		var ops []string
		neg := false
		for _, ch := range c.All(n) {
			if isOp(ch) {
				ops = append(ops, opText(c, ch))
				continue
			}
			if !ch.IsNamed() {
				t := ch.Kind()
				if t == "NOT" || strings.EqualFold(t, "not") {
					neg = true
				} else if t == "(" || t == ")" {
				} else if t != "" {
					ops = append(ops, core.NormOp(t))
				}
				continue
			}
			if ch.Kind() == "NOT" {
				neg = true
				continue
			}
			e := c.Expr(ch)
			if neg {
				e = &core.Unary{Op: "NOT", X: e}
				neg = false
			}
			operands = append(operands, e)
		}
		return climb(operands, ops), true
	}
	return nil, false
}

// climb builds a tree from operands and binary operators by precedence.
func climb(operands []core.Expr, ops []string) core.Expr {
	if len(operands) == 0 {
		return &core.Opaque{}
	}
	if len(ops) >= len(operands) {
		ops = ops[len(ops)-len(operands)+1:]
	}
	var outStack []core.Expr
	var opStack []string
	reduce := func() {
		op := opStack[len(opStack)-1]
		opStack = opStack[:len(opStack)-1]
		r := outStack[len(outStack)-1]
		l := outStack[len(outStack)-2]
		outStack = append(outStack[:len(outStack)-2], &core.Binary{Op: op, L: l, R: r})
	}
	outStack = append(outStack, operands[0])
	for i := 1; i < len(operands); i++ {
		op := "?"
		if i-1 < len(ops) {
			op = ops[i-1]
		}
		for len(opStack) > 0 && prec[opStack[len(opStack)-1]] >= prec[op] {
			reduce()
		}
		opStack = append(opStack, op)
		outStack = append(outStack, operands[i])
	}
	for len(opStack) > 0 {
		reduce()
	}
	return outStack[0]
}
