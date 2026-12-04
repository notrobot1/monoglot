// Package commonlisp registers the Common Lisp front-end.
package commonlisp

import (
	"strings"

	grammar "github.com/notrobot1/monoglot/internal/grammars/commonlisp"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for commonlisp.
var Spec = &tsconv.Spec{
	Name:     "commonlisp",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "commonlisp",
		Aliases:    []string{"lisp", "cl", "common-lisp"},
		Extensions: []string{".lisp", ".lsp", ".cl", ".asd", ".l"},
		Shebangs:   []string{"sbcl", "clisp"},
		Parser:     Spec,
	})
}

// items returns the value children of a list node.
func items(c *tsconv.Conv, n *tsconv.Node) []*tsconv.Node {
	var out []*tsconv.Node
	for _, k := range c.Kids(n) {
		switch k.Kind() {
		case "defun_header":
			continue
		}
		out = append(out, k)
	}
	return out
}

func head(c *tsconv.Conv, n *tsconv.Node) (string, []*tsconv.Node) {
	if n == nil || n.Kind() != "list_lit" {
		return "", nil
	}
	it := items(c, n)
	if len(it) == 0 {
		return "", nil
	}
	if it[0].Kind() == "sym_lit" {
		return strings.ToLower(c.Text(it[0])), it[1:]
	}
	if it[0].Kind() == "defun" {
		return "", it
	}
	return "", it
}

func names(c *tsconv.Conv, n *tsconv.Node) []string {
	var out []string
	for _, k := range items(c, n) {
		t := c.Text(k)
		if strings.HasPrefix(t, "&") {
			continue
		}
		if k.Kind() == "list_lit" {
			if it := items(c, k); len(it) > 0 {
				out = append(out, c.Text(it[0]))
			}
			continue
		}
		out = append(out, t)
	}
	return out
}

// body converts forms; with tail the last value is returned.
func body(c *tsconv.Conv, forms []*tsconv.Node, tail bool) []core.Stmt {
	var out []core.Stmt
	for i, f := range forms {
		out = append(out, form(c, f, tail && i == len(forms)-1)...)
	}
	return out
}

func form(c *tsconv.Conv, n *tsconv.Node, tail bool) []core.Stmt {
	if n.Kind() == "defun" {
		return []core.Stmt{defun(c, n)}
	}
	h, args := head(c, n)
	if n.Kind() == "list_lit" && len(items(c, n)) == 1 && items(c, n)[0].Kind() == "defun" {
		return []core.Stmt{defun(c, items(c, n)[0])}
	}
	switch h {
	case "defpackage", "in-package", "declare", "declaim", "eval-when", "proclaim":
		return nil
	case "require", "use-package", "ql:quickload", "asdf:load-system", "load":
		var out []core.Stmt
		for _, a := range args {
			out = append(out, &core.Import{Name: strings.Trim(tsconv.Unquote(c.Text(a)), "':#")})
		}
		return out
	case "defvar", "defparameter", "defconstant":
		var v core.Expr
		if len(args) > 1 {
			v = fexpr(c, args[1])
		}
		if len(args) == 0 {
			return nil
		}
		return []core.Stmt{&core.VarInit{Names: []string{c.Text(args[0])}, Value: v}}
	case "defclass", "defstruct", "define-condition":
		cl := &core.Class{}
		if len(args) > 0 {
			nm := args[0]
			if nm.Kind() == "list_lit" {
				if it := items(c, nm); len(it) > 0 {
					nm = it[0]
				}
			}
			cl.Name = c.Text(nm)
		}
		var slots []*tsconv.Node
		if h == "defstruct" {
			slots = args[1:]
		} else if len(args) > 2 {
			slots = items(c, args[2])
		}
		for _, s := range slots {
			if s.Kind() == "list_lit" {
				if it := items(c, s); len(it) > 0 {
					cl.Body = append(cl.Body, &core.Field{Name: c.Text(it[0])})
				}
			} else if s.Kind() == "sym_lit" {
				cl.Body = append(cl.Body, &core.Field{Name: c.Text(s)})
			}
		}
		return []core.Stmt{cl}
	case "defmethod", "defmacro", "defgeneric":
		if len(args) < 2 {
			return nil
		}
		f := &core.Func{Name: c.Text(args[0])}
		rest := args[1:]
		for len(rest) > 0 && rest[0].Kind() != "list_lit" {
			rest = rest[1:] // method qualifiers
		}
		if len(rest) > 0 {
			f.Params = names(c, rest[0])
			f.Body = body(c, rest[1:], h != "defgeneric")
		}
		return []core.Stmt{f}
	case "let", "let*", "multiple-value-bind", "destructuring-bind":
		var out []core.Stmt
		if len(args) == 0 {
			return nil
		}
		if h == "let" || h == "let*" {
			for _, b := range items(c, args[0]) {
				if b.Kind() == "list_lit" {
					it := items(c, b)
					if len(it) == 0 {
						continue
					}
					var v core.Expr
					if len(it) > 1 {
						v = fexpr(c, it[1])
					}
					out = append(out, &core.VarInit{Names: []string{c.Text(it[0])}, Value: v})
				} else {
					out = append(out, &core.VarInit{Names: []string{c.Text(b)}})
				}
			}
			return append(out, body(c, args[1:], tail)...)
		}
		if len(args) < 2 {
			return nil
		}
		out = append(out, &core.VarInit{Names: names(c, args[0]), Value: fexpr(c, args[1])})
		return append(out, body(c, args[2:], tail)...)
	case "setf", "setq", "psetf", "psetq":
		var out []core.Stmt
		for i := 0; i+1 < len(args); i += 2 {
			out = append(out, &core.Assign{Targets: []core.Expr{fexpr(c, args[i])}, Value: fexpr(c, args[i+1])})
		}
		return out
	case "incf", "decf":
		if len(args) == 0 {
			return nil
		}
		t := fexpr(c, args[0])
		var d core.Expr = core.Num("1")
		if len(args) > 1 {
			d = fexpr(c, args[1])
		}
		op := "+"
		if h == "decf" {
			op = "-"
		}
		return []core.Stmt{&core.Assign{Targets: []core.Expr{t}, Value: &core.Binary{Op: op, L: t, R: d}}}
	case "push":
		if len(args) == 2 {
			return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{"push"}, Args: []core.Expr{fexpr(c, args[1]), fexpr(c, args[0])}}}}
		}
	case "if":
		if len(args) < 2 {
			return nil
		}
		s := &core.If{Branches: []core.Branch{{Cond: fexpr(c, args[0]), Body: form(c, args[1], tail)}}}
		if len(args) > 2 {
			s.Else = form(c, args[2], tail)
		}
		return []core.Stmt{s}
	case "when", "unless":
		if len(args) == 0 {
			return nil
		}
		cond := fexpr(c, args[0])
		if h == "unless" {
			cond = &core.Unary{Op: "NOT", X: cond}
		}
		return []core.Stmt{&core.If{Branches: []core.Branch{{Cond: cond, Body: body(c, args[1:], tail)}}}}
	case "cond":
		s := &core.If{}
		for _, cl := range args {
			it := items(c, cl)
			if len(it) == 0 {
				continue
			}
			if strings.EqualFold(c.Text(it[0]), "t") || strings.EqualFold(c.Text(it[0]), "otherwise") {
				s.Else = body(c, it[1:], tail)
				continue
			}
			s.Branches = append(s.Branches, core.Branch{Cond: fexpr(c, it[0]), Body: body(c, it[1:], tail)})
		}
		return []core.Stmt{s}
	case "case", "ecase", "typecase", "etypecase":
		if len(args) == 0 {
			return nil
		}
		s := &core.Switch{Subject: fexpr(c, args[0])}
		for _, cl := range args[1:] {
			it := items(c, cl)
			if len(it) == 0 {
				continue
			}
			k := strings.ToLower(c.Text(it[0]))
			if k == "t" || k == "otherwise" {
				s.HasDef = true
				s.Default = body(c, it[1:], tail)
				continue
			}
			var vals []core.Expr
			if it[0].Kind() == "list_lit" {
				for _, v := range items(c, it[0]) {
					vals = append(vals, fexpr(c, v))
				}
			} else {
				vals = []core.Expr{fexpr(c, it[0])}
			}
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: body(c, it[1:], tail)})
		}
		return []core.Stmt{s}
	case "progn", "block", "prog1", "locally":
		if h == "block" && len(args) > 0 {
			args = args[1:]
		}
		return body(c, args, tail)
	case "dolist", "dotimes":
		if len(args) == 0 {
			return nil
		}
		spec := items(c, args[0])
		if len(spec) < 2 {
			return nil
		}
		var it core.Expr = fexpr(c, spec[1])
		if h == "dotimes" {
			it = &core.Binary{Op: "..", L: core.Num("0"), R: it}
		}
		return []core.Stmt{&core.For{Vars: []string{c.Text(spec[0])}, Iter: it, Body: body(c, args[1:], false)}}
	case "loop":
		// (loop for x in xs do ...) / (loop while c do ...) / (loop ...)
		if len(args) >= 4 && strings.EqualFold(c.Text(args[0]), "for") && strings.EqualFold(c.Text(args[2]), "in") {
			rest := args[4:]
			if len(rest) > 0 && strings.EqualFold(c.Text(rest[0]), "do") {
				rest = rest[1:]
			}
			return []core.Stmt{&core.For{Vars: []string{c.Text(args[1])}, Iter: fexpr(c, args[3]), Body: body(c, rest, false)}}
		}
		if len(args) >= 2 && (strings.EqualFold(c.Text(args[0]), "while") || strings.EqualFold(c.Text(args[0]), "until")) {
			cond := fexpr(c, args[1])
			if strings.EqualFold(c.Text(args[0]), "until") {
				cond = &core.Unary{Op: "NOT", X: cond}
			}
			rest := args[2:]
			if len(rest) > 0 && strings.EqualFold(c.Text(rest[0]), "do") {
				rest = rest[1:]
			}
			return []core.Stmt{&core.While{Cond: cond, Body: body(c, rest, false)}}
		}
		return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: body(c, args, false)}}
	case "return", "return-from":
		if h == "return-from" && len(args) > 0 {
			args = args[1:]
		}
		var x core.Expr
		if len(args) > 0 {
			x = fexpr(c, args[0])
		}
		return []core.Stmt{&core.Return{X: x}}
	case "error", "signal", "cerror":
		var x core.Expr
		if len(args) > 0 {
			x = fexpr(c, args[0])
		}
		return []core.Stmt{&core.Throw{X: x}}
	case "handler-case", "ignore-errors", "unwind-protect":
		if len(args) == 0 {
			return nil
		}
		t := &core.Try{Body: form(c, args[0], tail)}
		if h == "unwind-protect" {
			t.HasFinally = true
			t.Finally = body(c, args[1:], false)
		} else {
			for _, cl := range args[1:] {
				it := items(c, cl)
				if len(it) == 0 {
					continue
				}
				v := ""
				if len(it) > 1 {
					if ns := names(c, it[1]); len(ns) > 0 {
						v = ns[0]
					}
				}
				var b []core.Stmt
				if len(it) > 2 {
					b = body(c, it[2:], tail)
				}
				t.Catches = append(t.Catches, core.Catch{Var: v, Body: b})
			}
		}
		return []core.Stmt{t}
	}
	e := fexpr(c, n)
	if tail {
		return []core.Stmt{&core.Return{X: e}}
	}
	return core.ExprStmtOf(e)
}

func defun(c *tsconv.Conv, n *tsconv.Node) core.Stmt {
	hd := c.KidOf(n, "defun_header")
	f := &core.Func{Name: c.Text(c.F(hd, "function_name"))}
	if ll := c.F(hd, "lambda_list"); ll != nil {
		f.Params = names(c, ll)
	}
	var forms []*tsconv.Node
	for _, k := range items(c, n) {
		forms = append(forms, k)
	}
	// docstring
	if len(forms) > 1 && forms[0].Kind() == "str_lit" {
		forms = forms[1:]
	}
	kw := strings.ToLower(c.Text(c.F(hd, "keyword")))
	if kw == "lambda" {
		return &core.ExprStmt{X: &core.Lambda{Params: f.Params, Body: body(c, forms, true)}}
	}
	f.Body = body(c, forms, true)
	return f
}

var binops = map[string]string{
	"+": "+", "-": "-", "*": "*", "/": "/", "<": "<", ">": ">", "<=": "<=", ">=": ">=",
	"=": "==", "/=": "!=", "eq": "==", "eql": "==", "equal": "==", "equalp": "==", "string=": "==",
	"and": "AND", "or": "OR", "mod": "%", "rem": "%", "expt": "**",
}

func fexpr(c *tsconv.Conv, n *tsconv.Node) core.Expr {
	if n == nil {
		return nil
	}
	switch n.Kind() {
	case "sym_lit":
		t := c.Text(n)
		switch strings.ToLower(t) {
		case "t":
			return core.Bool("true")
		case "nil":
			return core.Nil()
		}
		return core.Var(t)
	case "num_lit":
		return core.Num(c.Text(n))
	case "str_lit", "char_lit", "kwd_lit", "quoting_lit", "syn_quoting_lit":
		if n.Kind() == "quoting_lit" {
			if ks := c.Kids(n); len(ks) == 1 && ks[0].Kind() == "list_lit" {
				var it []core.Expr
				for _, x := range items(c, ks[0]) {
					it = append(it, fexpr(c, x))
				}
				return &core.List{Items: it}
			}
		}
		return core.Str(tsconv.Unquote(c.Text(n)))
	case "defun":
		s := defun(c, n)
		if es, ok := s.(*core.ExprStmt); ok {
			return es.X
		}
		return &core.Opaque{}
	case "list_lit":
		h, args := head(c, n)
		if h == "" {
			it := items(c, n)
			if len(it) == 1 && it[0].Kind() == "defun" {
				return fexpr(c, it[0])
			}
			return &core.Opaque{}
		}
		if op, ok := binops[h]; ok && len(args) >= 2 {
			e := fexpr(c, args[0])
			for _, a := range args[1:] {
				e = &core.Binary{Op: op, L: e, R: fexpr(c, a)}
			}
			return e
		}
		switch h {
		case "not", "null":
			if len(args) == 1 {
				return &core.Unary{Op: "NOT", X: fexpr(c, args[0])}
			}
		case "-":
			if len(args) == 1 {
				return &core.Unary{Op: "-", X: fexpr(c, args[0])}
			}
		case "list", "vector":
			var it []core.Expr
			for _, a := range args {
				it = append(it, fexpr(c, a))
			}
			return &core.List{Items: it}
		case "quote":
			return core.Str(c.Text(n))
		case "aref", "nth", "gethash", "elt":
			if len(args) >= 2 {
				if h == "nth" {
					return &core.Index{X: fexpr(c, args[1]), I: fexpr(c, args[0])}
				}
				return &core.Index{X: fexpr(c, args[0]), I: fexpr(c, args[1])}
			}
		case "slot-value":
			if len(args) == 2 {
				return &core.Member{X: fexpr(c, args[0]), Field: strings.Trim(c.Text(args[1]), "'")}
			}
		case "if":
			if len(args) >= 2 {
				var b core.Expr = core.Nil()
				if len(args) > 2 {
					b = fexpr(c, args[2])
				}
				return &core.Ternary{C: fexpr(c, args[0]), A: fexpr(c, args[1]), B: b}
			}
		case "lambda":
			if len(args) > 0 {
				return &core.Lambda{Params: names(c, args[0]), Body: body(c, args[1:], true)}
			}
		case "make-instance":
			if len(args) > 0 {
				var as []core.Expr
				for i := 2; i < len(args); i += 2 {
					as = append(as, fexpr(c, args[i]))
				}
				return &core.Call{Name: []string{strings.Trim(c.Text(args[0]), "'")}, Args: as, New: true}
			}
		case "funcall", "apply":
			if len(args) > 0 {
				var as []core.Expr
				for _, a := range args[1:] {
					as = append(as, fexpr(c, a))
				}
				return &core.Call{Name: []string{strings.Trim(c.Text(args[0]), "#'")}, Args: as}
			}
		case "progn", "let", "let*", "cond", "when", "unless", "case", "block":
			return &core.Lambda{Body: form(c, n, true)}
		}
		var as []core.Expr
		for _, a := range args {
			as = append(as, fexpr(c, a))
		}
		return &core.Call{Name: []string{h}, Args: as}
	}
	return c.GenericExpr(n)
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "source":
		return body(c, c.Kids(n), false), true
	case "list_lit", "defun":
		return form(c, n, false), true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "list_lit", "sym_lit", "num_lit", "str_lit", "kwd_lit", "defun", "quoting_lit":
		return fexpr(c, n), true
	}
	return nil, false
}
