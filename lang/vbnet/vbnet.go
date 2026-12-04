// Package vbnet registers the Visual Basic .NET front-end. There is no
// maintained tree-sitter grammar for VB.NET, so this package contains a
// hand-written block parser; expressions are parsed by internal/textparse.
package vbnet

import (
	"strings"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/internal/textparse"
)

func init() {
	core.Register(core.Language{
		Name:       "vbnet",
		Aliases:    []string{"vb", "vb.net", "visualbasic"},
		Extensions: []string{".vb", ".vbs", ".bas"},
		Parser:     core.ParserFunc(Parse),
	})
}

var cfg = &textparse.Config{
	CaseInsensitive: true,
	WordOps: map[string]string{
		"and": "AND", "andalso": "AND", "or": "OR", "orelse": "OR", "xor": "XOR",
		"not": "NOT", "mod": "%", "is": "IS", "isnot": "IS NOT", "like": "MATCH",
	},
	Self:           []string{"Me", "MyBase", "MyClass"},
	Nil:            []string{"Nothing"},
	EqualIsCompare: true,
	AmpConcat:      true,
	NewKeyword:     "New",
}

func init() {
	cfg.Lambda = func(p *textparse.Parser) core.Expr {
		w := strings.ToLower(p.Peek().Text)
		if (w != "function" && w != "sub") || p.PeekN(1).Text != "(" {
			return nil
		}
		p.Next()
		p.Next()
		var params []string
		depth := 1
		var cur []string
		for !p.AtEOF() && depth > 0 {
			t := p.Next()
			switch t.Text {
			case "(":
				depth++
			case ")":
				depth--
			case ",":
				if depth == 1 {
					params = append(params, paramName(strings.Join(cur, " ")))
					cur = nil
					continue
				}
			}
			if depth > 0 {
				cur = append(cur, t.Text)
			}
		}
		if len(cur) > 0 {
			params = append(params, paramName(strings.Join(cur, " ")))
		}
		body := p.Expr(0)
		if w == "sub" {
			return &core.Lambda{Params: params, Body: core.ExprStmtOf(body)}
		}
		return &core.Lambda{Params: params, Body: []core.Stmt{&core.Return{X: body}}}
	}
}

func expr(s string) core.Expr { return textparse.ParseExpr(s, cfg) }

// Parse converts VB.NET source.
func Parse(src []byte) (*core.Module, error) {
	lines := textparse.Lines(string(src), stripComment, continues)
	// split "a : b" statement separators
	var ls []textparse.Line
	for _, l := range lines {
		for _, part := range textparse.SplitTop(l.Text, ':', `"`) {
			part = strings.TrimSpace(part)
			if part != "" {
				ls = append(ls, textparse.Line{Text: part, Indent: l.Indent, No: l.No})
			}
		}
	}
	p := &parser{lines: ls}
	body, _ := p.block(nil)
	core.PromoteAssignments(body)
	return &core.Module{Language: "vbnet", Body: core.LowerIteration(body)}, nil
}

func stripComment(l string) string {
	t := strings.TrimSpace(l)
	if strings.HasPrefix(strings.ToLower(t), "rem ") || strings.EqualFold(t, "rem") {
		return ""
	}
	return textparse.StripComment(l, []string{"'"}, `"`)
}

func continues(acc string) bool {
	t := strings.TrimSpace(acc)
	if strings.HasSuffix(t, " _") || t == "_" {
		return true
	}
	lt := strings.ToLower(t)
	for _, suf := range []string{",", "(", "&", "+", " and", " or", " andalso", " orelse", "=", "{"} {
		if strings.HasSuffix(lt, suf) {
			return true
		}
	}
	return false
}

type parser struct {
	lines []textparse.Line
	i     int
}

// words returns the lower-cased first words of a line (modifiers removed).
var modifiers = map[string]bool{
	"public": true, "private": true, "protected": true, "friend": true, "shared": true, "static": true,
	"overrides": true, "overridable": true, "mustoverride": true, "notoverridable": true, "overloads": true,
	"shadows": true, "readonly": true, "writeonly": true, "partial": true, "mustinherit": true,
	"notinheritable": true, "async": true, "iterator": true, "default": true, "widening": true,
	"narrowing": true, "withevents": true, "protected friend": true, "private protected": true,
}

func cleanLine(t string) string {
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), " _"))
	// attributes <Foo()> at line start
	for strings.HasPrefix(t, "<") {
		j := strings.Index(t, ">")
		if j < 0 {
			break
		}
		t = strings.TrimSpace(t[j+1:])
	}
	return t
}

func stripMods(t string) (string, bool) {
	had := false
	for {
		f := strings.Fields(t)
		if len(f) == 0 {
			return t, had
		}
		if !modifiers[strings.ToLower(f[0])] {
			return t, had
		}
		had = true
		t = strings.TrimSpace(t[len(f[0]):])
	}
}

func lowerWords(t string, n int) []string {
	f := strings.Fields(strings.ToLower(t))
	if len(f) > n {
		f = f[:n]
	}
	return f
}

func hasPrefixWords(t string, words ...string) bool {
	f := lowerWords(t, len(words))
	if len(f) < len(words) {
		return false
	}
	for i, w := range words {
		if f[i] != w {
			return false
		}
	}
	return true
}

// block parses statements until a line matching one of the terminators
// (each a list of leading words). It returns the terminating line.
func (p *parser) block(terms [][]string) ([]core.Stmt, string) {
	var out []core.Stmt
	for p.i < len(p.lines) {
		t := cleanLine(p.lines[p.i].Text)
		for _, term := range terms {
			if hasPrefixWords(t, term...) {
				return out, t
			}
		}
		p.i++
		out = append(out, p.statement(t)...)
	}
	return out, ""
}

func isEnd(kind string) [][]string { return [][]string{{"end", kind}} }

func (p *parser) statement(t string) []core.Stmt {
	if t == "" {
		return nil
	}
	body, _ := stripMods(t)
	lw := lowerWords(body, 3)
	if len(lw) == 0 {
		return nil
	}
	switch lw[0] {
	case "option":
		return nil
	case "imports":
		var out []core.Stmt
		for _, part := range strings.Split(body[len("imports"):], ",") {
			name := strings.TrimSpace(part)
			if i := strings.Index(name, "="); i >= 0 {
				name = strings.TrimSpace(name[i+1:])
			}
			out = append(out, &core.Import{Name: name})
		}
		return out
	case "namespace":
		inner, _ := p.block(isEnd("namespace"))
		p.i++
		return inner
	case "module":
		inner, _ := p.block(isEnd("module"))
		p.i++
		return inner
	case "class", "structure", "interface", "enum":
		name := strings.Fields(body)[1]
		if i := strings.IndexAny(name, "(<"); i > 0 {
			name = name[:i]
		}
		inner, _ := p.block(isEnd(lw[0]))
		p.i++
		cl := &core.Class{Name: name}
		for _, s := range inner {
			switch v := s.(type) {
			case *core.VarInit:
				if v.Value == nil {
					for _, n := range v.Names {
						cl.Body = append(cl.Body, &core.Field{Name: n})
					}
					continue
				}
			case *core.ExprStmt:
				if lw[0] == "enum" {
					if id, ok := v.X.(*core.Call); ok && len(id.Args) == 0 {
						cl.Body = append(cl.Body, &core.Field{Name: core.JoinName(id.Name)})
						continue
					}
				}
			case *core.Assign:
				if lw[0] == "enum" && len(v.Targets) == 1 {
					cl.Body = append(cl.Body, &core.Field{Name: core.IdentName(v.Targets[0])})
					continue
				}
			}
			cl.Body = append(cl.Body, s)
		}
		return []core.Stmt{cl}
	case "inherits", "implements", "event", "declare", "delegate":
		return nil
	case "sub", "function", "operator":
		return []core.Stmt{p.function(body, lw[0])}
	case "property":
		rest := strings.TrimSpace(body[len("property"):])
		name := firstIdent(rest)
		low := strings.ToLower(t)
		if strings.Contains(low, "readonly") || strings.Contains(low, "writeonly") || p.nextIs("get", "set") {
			inner, _ := p.block(isEnd("property"))
			p.i++
			f := &core.Func{Name: name, Body: inner}
			return []core.Stmt{f}
		}
		return []core.Stmt{&core.Field{Name: name}}
	case "get", "set":
		if len(lw) == 1 || strings.HasPrefix(lw[1], "(") || strings.HasPrefix(lw[0], "set(") {
			inner, _ := p.block(isEnd(lw[0]))
			p.i++
			return inner
		}
	case "dim", "const", "static":
		return dim(strings.TrimSpace(body[len(lw[0]):]))
	case "if":
		return []core.Stmt{p.ifStmt(body)}
	case "for":
		return []core.Stmt{p.forStmt(body)}
	case "while":
		cond := expr(body[len("while"):])
		inner, _ := p.block([][]string{{"end", "while"}, {"wend"}})
		p.i++
		return []core.Stmt{&core.While{Cond: cond, Body: inner}}
	case "do":
		return []core.Stmt{p.doLoop(body)}
	case "select":
		return []core.Stmt{p.selectCase(body)}
	case "try":
		return []core.Stmt{p.try()}
	case "using":
		res := strings.TrimSpace(body[len("using"):])
		inner, _ := p.block(isEnd("using"))
		p.i++
		return append(dim(res), inner...)
	case "with":
		inner, _ := p.block(isEnd("with"))
		p.i++
		return inner
	case "synclock":
		inner, _ := p.block(isEnd("synclock"))
		p.i++
		return inner
	case "return":
		r := strings.TrimSpace(body[len("return"):])
		if r == "" {
			return []core.Stmt{&core.Return{}}
		}
		return []core.Stmt{&core.Return{X: expr(r)}}
	case "exit":
		if len(lw) > 1 && (lw[1] == "sub" || lw[1] == "function" || lw[1] == "property") {
			return []core.Stmt{&core.Return{}}
		}
		return []core.Stmt{&core.Break{}}
	case "continue":
		return []core.Stmt{&core.Continue{}}
	case "throw":
		r := strings.TrimSpace(body[len("throw"):])
		if r == "" {
			return []core.Stmt{&core.Throw{}}
		}
		return []core.Stmt{&core.Throw{X: expr(r)}}
	case "call":
		return core.ExprStmtOf(callExpr(strings.TrimSpace(body[len("call"):])))
	case "raiseevent":
		return core.ExprStmtOf(callExpr(strings.TrimSpace(body[len("raiseevent"):])))
	case "addhandler", "removehandler":
		args := textparse.SplitTop(strings.TrimSpace(body[len(lw[0]):]), ',', `"`)
		var es []core.Expr
		for _, a := range args {
			es = append(es, expr(a))
		}
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{lw[0]}, Args: es}}}
	case "goto":
		return []core.Stmt{&core.Keyword{Word: "GOTO"}}
	case "end", "next", "loop", "wend", "else", "elseif", "case", "catch", "finally":
		return nil // stray terminators
	}
	// private fields: "Private x As Integer" (modifier stripped)
	if body != t && looksLikeDecl(body) {
		return dim(body)
	}
	return assignOrCall(body)
}

func (p *parser) nextIs(words ...string) bool {
	if p.i >= len(p.lines) {
		return false
	}
	t, _ := stripMods(cleanLine(p.lines[p.i].Text))
	for _, w := range words {
		if hasPrefixWords(t, w) || strings.HasPrefix(strings.ToLower(t), w+"(") {
			return true
		}
	}
	return false
}

func looksLikeDecl(s string) bool {
	f := strings.Fields(s)
	if len(f) >= 3 && strings.EqualFold(f[1], "as") {
		return true
	}
	return len(f) >= 1 && textparse.IndexTop(s, " As ", `"`, false) > 0
}

func firstIdent(s string) string {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127) {
			return s[:i]
		}
	}
	return s
}

// paramName extracts the name from "ByVal x As Integer = 1".
func paramName(s string) string {
	f := strings.Fields(s)
	for _, w := range f {
		switch strings.ToLower(w) {
		case "byval", "byref", "optional", "paramarray":
			continue
		}
		return strings.TrimSuffix(firstIdent(w), "()")
	}
	return ""
}

func (p *parser) function(body, kind string) core.Stmt {
	rest := strings.TrimSpace(body[len(kind):])
	name := firstIdent(rest)
	f := &core.Func{Name: name}
	if i := strings.Index(rest, "("); i >= 0 {
		// skip "(Of T)"
		j := textparse.Balanced(rest, i, `"`)
		inside := ""
		if j > 0 {
			inside = rest[i+1 : j-1]
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(inside)), "of ") {
				if k := strings.Index(rest[j:], "("); k >= 0 {
					i = j + k
					j = textparse.Balanced(rest, i, `"`)
					if j > 0 {
						inside = rest[i+1 : j-1]
					}
				}
			}
		}
		for _, a := range textparse.SplitTop(inside, ',', `"`) {
			if n := paramName(a); n != "" {
				f.Params = append(f.Params, n)
			}
		}
	}
	low := strings.ToLower(body)
	if strings.Contains(low, " lib ") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(p.prevMods())), "mustoverride") {
		return f
	}
	inner, _ := p.block(isEnd(kind))
	p.i++
	f.Body = inner
	return f
}

func (p *parser) prevMods() string {
	if p.i == 0 {
		return ""
	}
	return cleanLine(p.lines[p.i-1].Text)
}

// dim converts "x As T = expr", "a, b As T", "x = expr", "x As New T()".
func dim(s string) []core.Stmt {
	var out []core.Stmt
	var pendingNames []string
	for _, part := range textparse.SplitTop(s, ',', `"`) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var value core.Expr
		decl := part
		if eq := textparse.IndexTop(part, "=", `"`, false); eq >= 0 {
			decl = strings.TrimSpace(part[:eq])
			value = expr(part[eq+1:])
		}
		name := firstIdent(decl)
		if as := textparse.IndexTop(decl, " as ", `"`, false); as >= 0 {
			typ := strings.TrimSpace(decl[as+4:])
			if strings.HasPrefix(strings.ToLower(typ), "new ") {
				value = expr(typ)
			}
		}
		pendingNames = append(pendingNames, name)
		if value != nil || textparse.IndexTop(decl, " as ", `"`, false) >= 0 {
			out = append(out, &core.VarInit{Names: pendingNames, Value: value})
			pendingNames = nil
		}
	}
	if len(pendingNames) > 0 {
		out = append(out, &core.VarInit{Names: pendingNames})
	}
	return out
}

func callExpr(s string) core.Expr {
	e := expr(s)
	switch x := e.(type) {
	case *core.Ident:
		return &core.Call{Name: []string{x.Name}}
	case *core.Member:
		return core.MakeCall(x, nil)
	}
	return e
}

func assignOrCall(s string) []core.Stmt {
	for _, op := range []string{"+=", "-=", "*=", "/=", "&=", "\\=", "^=", "<<=", ">>="} {
		if i := textparse.IndexTop(s, op, `"`, false); i > 0 {
			bop := strings.TrimSuffix(op, "=")
			if bop == "&" {
				bop = "+"
			}
			return []core.Stmt{core.AssignOp([]core.Expr{expr(s[:i])}, bop+"=", expr(s[i+len(op):]))}
		}
	}
	if i := textparse.IndexTop(s, "=", `"`, false); i > 0 && s[i-1] != '<' && s[i-1] != '>' && !strings.HasPrefix(s[i:], "==") {
		return []core.Stmt{&core.Assign{Targets: []core.Expr{expr(s[:i])}, Value: expr(s[i+1:])}}
	}
	// "Foo arg1, arg2" call without parentheses
	if f := strings.Fields(s); len(f) > 1 && !strings.ContainsAny(f[0], "(") {
		head := f[0]
		rest := strings.TrimSpace(s[len(head):])
		if !strings.HasPrefix(rest, "(") && !strings.ContainsAny(rest[:1], "=+-*/<>&.") {
			var args []core.Expr
			for _, a := range textparse.SplitTop(rest, ',', `"`) {
				args = append(args, expr(a))
			}
			return []core.Stmt{&core.ExprStmt{X: core.MakeCall(expr(head), args)}}
		}
	}
	return core.ExprStmtOf(callExpr(s))
}

func (p *parser) ifStmt(body string) core.Stmt {
	rest := strings.TrimSpace(body[len("if"):])
	thenAt := textparse.IndexTop(rest, "then", `"`, true)
	if thenAt < 0 {
		// "If x" without Then (rare)
		thenAt = len(rest)
	}
	cond := expr(rest[:thenAt])
	after := ""
	if thenAt < len(rest) {
		after = strings.TrimSpace(rest[thenAt+4:])
	}
	res := &core.If{Branches: []core.Branch{{Cond: cond}}}
	if after != "" {
		// single-line If ... Then stmt [Else stmt]
		if e := textparse.IndexTop(after, "else", `"`, true); e >= 0 {
			res.Branches[0].Body = p.statement(cleanLine(after[:e]))
			res.Else = p.statement(cleanLine(after[e+4:]))
		} else {
			res.Branches[0].Body = p.statement(cleanLine(after))
		}
		return res
	}
	terms := [][]string{{"elseif"}, {"else", "if"}, {"else"}, {"end", "if"}}
	inner, term := p.block(terms)
	res.Branches[0].Body = inner
	for term != "" {
		p.i++
		lt := strings.ToLower(term)
		switch {
		case strings.HasPrefix(lt, "elseif") || hasPrefixWords(term, "else", "if"):
			c := term
			if strings.HasPrefix(lt, "elseif") {
				c = c[len("elseif"):]
			} else {
				c = strings.TrimSpace(c[len("else"):])[len("if"):]
			}
			if k := textparse.IndexTop(c, "then", `"`, true); k >= 0 {
				c = c[:k]
			}
			b, t2 := p.block(terms)
			res.Branches = append(res.Branches, core.Branch{Cond: expr(c), Body: b})
			term = t2
		case strings.HasPrefix(lt, "else"):
			b, t2 := p.block([][]string{{"end", "if"}})
			res.Else = b
			term = t2
		default:
			return res // End If
		}
	}
	return res
}

func (p *parser) forStmt(body string) core.Stmt {
	rest := strings.TrimSpace(body[len("for"):])
	if hasPrefixWords(rest, "each") {
		rest = strings.TrimSpace(rest[len("each"):])
		in := textparse.IndexTop(rest, " in ", `"`, false)
		if in < 0 {
			in = len(rest)
		}
		name := firstIdent(rest[:in])
		inner, _ := p.block([][]string{{"next"}})
		p.i++
		var it core.Expr
		if in < len(rest) {
			it = expr(rest[in+4:])
		}
		return &core.For{Vars: []string{name}, Iter: it, Body: inner}
	}
	eq := textparse.IndexTop(rest, "=", `"`, false)
	to := textparse.IndexTop(rest, "to", `"`, true)
	name := firstIdent(rest)
	var from, until core.Expr
	if eq >= 0 && to > eq {
		from = expr(rest[eq+1 : to])
		lim := rest[to+2:]
		if st := textparse.IndexTop(lim, "step", `"`, true); st >= 0 {
			lim = lim[:st]
		}
		until = expr(lim)
	}
	inner, _ := p.block([][]string{{"next"}})
	p.i++
	return &core.For{Vars: []string{name}, Iter: &core.Binary{Op: "..", L: from, R: until}, Body: inner}
}

func (p *parser) doLoop(body string) core.Stmt {
	rest := strings.TrimSpace(body[len("do"):])
	var pre core.Expr
	lr := strings.ToLower(rest)
	switch {
	case strings.HasPrefix(lr, "while"):
		pre = expr(rest[len("while"):])
	case strings.HasPrefix(lr, "until"):
		pre = &core.Unary{Op: "NOT", X: expr(rest[len("until"):])}
	}
	inner, term := p.block([][]string{{"loop"}})
	p.i++
	post := strings.TrimSpace(term[min(len(term), len("loop")):])
	lp := strings.ToLower(post)
	switch {
	case pre != nil:
		return &core.While{Cond: pre, Body: inner}
	case strings.HasPrefix(lp, "while"):
		return &core.While{Cond: expr(post[len("while"):]), Body: inner, Do: true}
	case strings.HasPrefix(lp, "until"):
		return &core.While{Cond: &core.Unary{Op: "NOT", X: expr(post[len("until"):])}, Body: inner, Do: true}
	}
	return &core.While{Cond: core.Bool("true"), Body: inner}
}

func (p *parser) selectCase(body string) core.Stmt {
	rest := strings.TrimSpace(body[len("select"):])
	if hasPrefixWords(rest, "case") {
		rest = strings.TrimSpace(rest[len("case"):])
	}
	s := &core.Switch{Subject: expr(rest)}
	subj := rest
	terms := [][]string{{"case"}, {"end", "select"}}
	_, term := p.block(terms)
	for term != "" && hasPrefixWords(term, "case") {
		p.i++
		label := strings.TrimSpace(term[len("case"):])
		b, t2 := p.block(terms)
		if strings.EqualFold(label, "else") {
			s.HasDef = true
			s.Default = b
		} else {
			var vals []core.Expr
			for _, v := range textparse.SplitTop(label, ',', `"`) {
				v = strings.TrimSpace(v)
				if strings.HasPrefix(strings.ToLower(v), "is ") {
					v = subj + " " + strings.TrimSpace(v[3:])
				}
				if to := textparse.IndexTop(v, "to", `"`, true); to > 0 {
					vals = append(vals, &core.Binary{Op: "..", L: expr(v[:to]), R: expr(v[to+2:])})
					continue
				}
				vals = append(vals, expr(v))
			}
			s.Cases = append(s.Cases, core.Case{Values: vals, Body: b})
		}
		term = t2
	}
	p.i++
	return s
}

func (p *parser) try() core.Stmt {
	t := &core.Try{}
	terms := [][]string{{"catch"}, {"finally"}, {"end", "try"}}
	b, term := p.block(terms)
	t.Body = b
	for term != "" {
		p.i++
		lt := strings.ToLower(term)
		switch {
		case strings.HasPrefix(lt, "catch"):
			v := firstIdent(strings.TrimSpace(term[len("catch"):]))
			cb, t2 := p.block(terms)
			t.Catches = append(t.Catches, core.Catch{Var: v, Body: cb})
			term = t2
		case strings.HasPrefix(lt, "finally"):
			fb, t2 := p.block([][]string{{"end", "try"}})
			t.HasFinally = true
			t.Finally = fb
			term = t2
		default:
			return t
		}
	}
	return t
}
