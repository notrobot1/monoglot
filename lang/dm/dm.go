// Package dm registers the BYOND Dream Maker (DM) front-end. DM has no
// tree-sitter grammar in Go, so this package parses its indentation based
// object tree by hand; expressions go through internal/textparse.
package dm

import (
	"strings"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/internal/textparse"
)

func init() {
	core.Register(core.Language{
		Name:       "dm",
		Aliases:    []string{"byond", "dreammaker"},
		Extensions: []string{".dm", ".dme"},
		Parser:     core.ParserFunc(Parse),
	})
}

var cfg = &textparse.Config{
	WordOps:        map[string]string{"in": "IN"},
	Self:           []string{"src"},
	Nil:            []string{"null"},
	ColonMember:    true,
	SingleQuoteStr: true,
	NewKeyword:     "new",
}

func expr(s string) core.Expr {
	s = strings.TrimSpace(s)
	// new /obj/item(args) -> new item(args)
	if strings.HasPrefix(s, "new ") || strings.HasPrefix(s, "new/") {
		rest := strings.TrimSpace(s[3:])
		typ := rest
		args := ""
		if i := strings.Index(rest, "("); i >= 0 {
			typ, args = rest[:i], rest[i:]
		}
		parts := strings.Split(strings.Trim(typ, "/ "), "/")
		var as []core.Expr
		if args != "" {
			if c, ok := textparse.ParseExpr("f"+args, cfg).(*core.Call); ok {
				as = c.Args
			}
		}
		return &core.Call{Name: []string{parts[len(parts)-1]}, Args: as, New: true}
	}
	if s == "TRUE" {
		return core.Bool("true")
	}
	if s == "FALSE" {
		return core.Bool("false")
	}
	return textparse.ParseExpr(s, cfg)
}

type parser struct {
	lines []textparse.Line
	i     int
}

// Parse converts DM source.
func Parse(src []byte) (*core.Module, error) {
	lines := textparse.Lines(string(src), func(l string) string {
		return textparse.StripComment(l, []string{"//"}, `"'`)
	}, func(acc string) bool { return strings.HasSuffix(acc, "\\") })
	lines = stripBlockComments(lines)
	p := &parser{lines: lines}
	body := p.objects(-1, nil)
	return &core.Module{Language: "dm", Body: core.LowerIteration(body)}, nil
}

func stripBlockComments(ls []textparse.Line) []textparse.Line {
	var out []textparse.Line
	in := false
	for _, l := range ls {
		t := l.Text
		for {
			if in {
				j := strings.Index(t, "*/")
				if j < 0 {
					t = ""
					break
				}
				t = t[j+2:]
				in = false
				continue
			}
			j := strings.Index(t, "/*")
			if j < 0 {
				break
			}
			k := strings.Index(t[j+2:], "*/")
			if k < 0 {
				t = t[:j]
				in = true
				break
			}
			t = t[:j] + t[j+2+k+2:]
		}
		t = strings.TrimSpace(t)
		if t != "" && !strings.HasPrefix(t, "#") {
			l.Text = t
			out = append(out, l)
		}
	}
	return out
}

// children returns the index range of lines indented deeper than ind.
func (p *parser) childEnd(ind int) int {
	j := p.i
	for j < len(p.lines) && p.lines[j].Indent > ind {
		j++
	}
	return j
}

// objects parses the object tree: type paths, var declarations and procs.
// path is the current type path (nil at top level).
func (p *parser) objects(ind int, path []string) []core.Stmt {
	var out []core.Stmt
	for p.i < len(p.lines) && p.lines[p.i].Indent > ind {
		l := p.lines[p.i]
		p.i++
		t := strings.TrimSpace(l.Text)
		segs, call := splitPath(t)
		// find "proc"/"verb" in the path
		procAt := -1
		varAt := -1
		for k, s := range segs {
			if s == "proc" || s == "verb" {
				procAt = k
			}
			if s == "var" && varAt < 0 {
				varAt = k
			}
		}
		switch {
		case procAt >= 0 && procAt+1 < len(segs):
			f := &core.Func{Name: segs[len(segs)-1], Params: params(call)}
			f.Body = p.block(l.Indent)
			out = append(out, f)
		case procAt >= 0:
			// "proc" header with procs nested below
			out = append(out, p.objects(l.Indent, append(path, segs...))...)
		case call != "" && len(segs) > 0 && path != nil:
			// short proc definition inside a type: name(args)
			f := &core.Func{Name: segs[len(segs)-1], Params: params(call)}
			f.Body = p.block(l.Indent)
			out = append(out, f)
		case varAt >= 0:
			out = append(out, varDecl(t)...)
			// "var" header with names nested below
			if varAt == len(segs)-1 && !strings.Contains(t, "=") {
				for p.i < len(p.lines) && p.lines[p.i].Indent > l.Indent {
					out = append(out, varDecl("var/"+p.lines[p.i].Text)...)
					p.i++
				}
			}
		case len(segs) > 0 && strings.HasPrefix(t, "/") || (path != nil && len(segs) > 0 && isPathLine(t)):
			cl := &core.Class{Name: segs[len(segs)-1]}
			cl.Body = p.objects(l.Indent, append(path, segs...))
			out = append(out, cl)
		default:
			// property override: name = value
			if eq := textparse.IndexTop(t, "=", `"'`, false); eq > 0 && !strings.ContainsAny(t[eq-1:eq], "=!<>") {
				out = append(out, &core.Assign{Targets: []core.Expr{expr(t[:eq])}, Value: expr(t[eq+1:])})
				continue
			}
			if isPathLine(t) {
				cl := &core.Class{Name: segs[len(segs)-1]}
				cl.Body = p.objects(l.Indent, append(path, segs...))
				out = append(out, cl)
			}
		}
	}
	return out
}

func isPathLine(t string) bool {
	for _, r := range t {
		if !(r == '/' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return t != ""
}

// splitPath splits "/mob/proc/attack(target)" into segments and the call part.
func splitPath(t string) ([]string, string) {
	call := ""
	if i := strings.Index(t, "("); i >= 0 && !strings.Contains(t[:i], "=") && !strings.Contains(t[:i], " ") {
		call = t[i:]
		t = t[:i]
	}
	if strings.ContainsAny(t, " =") {
		t = strings.Fields(t)[0]
		if i := strings.Index(t, "="); i >= 0 {
			t = t[:i]
		}
	}
	var segs []string
	for _, s := range strings.Split(t, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	return segs, call
}

func params(call string) []string {
	call = strings.TrimSpace(call)
	if len(call) < 2 {
		return nil
	}
	inner := call[1 : len(call)-1]
	var out []string
	for _, a := range textparse.SplitTop(inner, ',', `"'`) {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if i := strings.IndexAny(a, "= "); i >= 0 {
			a = a[:i]
		}
		segs := strings.Split(a, "/")
		out = append(out, segs[len(segs)-1])
	}
	return out
}

// varDecl converts "var/list/x = expr" / "var/x, y".
func varDecl(t string) []core.Stmt {
	var value core.Expr
	decl := t
	if eq := textparse.IndexTop(t, "=", `"'`, false); eq >= 0 {
		decl, value = strings.TrimSpace(t[:eq]), expr(t[eq+1:])
	}
	decl = strings.TrimSpace(strings.Split(decl, " as ")[0])
	segs := strings.Split(strings.Trim(decl, "/"), "/")
	name := segs[len(segs)-1]
	if i := strings.Index(name, "["); i >= 0 {
		name = name[:i]
	}
	return []core.Stmt{&core.VarInit{Names: []string{name}, Value: value}}
}

// block parses the statements nested under a line with indentation ind.
func (p *parser) block(ind int) []core.Stmt {
	var out []core.Stmt
	for p.i < len(p.lines) && p.lines[p.i].Indent > ind {
		l := p.lines[p.i]
		p.i++
		out = append(out, p.statement(l)...)
	}
	return out
}

// header splits "if(cond) rest" into the parenthesised part and the rest.
func header(t, kw string) (string, string) {
	rest := strings.TrimSpace(t[len(kw):])
	if !strings.HasPrefix(rest, "(") {
		return rest, ""
	}
	j := textparse.Balanced(rest, 0, `"'`)
	if j < 0 {
		return rest[1:], ""
	}
	return rest[1 : j-1], strings.TrimSpace(rest[j:])
}

func startsWord(t, w string) bool {
	if !strings.HasPrefix(t, w) {
		return false
	}
	if len(t) == len(w) {
		return true
	}
	c := t[len(w)]
	return c == '(' || c == ' ' || c == '\t'
}

// sub returns the body of a compound statement: an inline remainder or the
// indented lines below.
func (p *parser) sub(l textparse.Line, inline string) []core.Stmt {
	if inline != "" {
		return p.statement(textparse.Line{Text: inline, Indent: l.Indent})
	}
	return p.block(l.Indent)
}

func (p *parser) statement(l textparse.Line) []core.Stmt {
	t := strings.TrimSpace(strings.TrimSuffix(l.Text, ";"))
	switch {
	case t == "" || t == "{" || t == "}":
		return nil
	case startsWord(t, "if"):
		cond, rest := header(t, "if")
		res := &core.If{Branches: []core.Branch{{Cond: expr(cond), Body: p.sub(l, rest)}}}
		for p.i < len(p.lines) && p.lines[p.i].Indent == l.Indent && startsWord(p.lines[p.i].Text, "else") {
			el := p.lines[p.i]
			p.i++
			et := strings.TrimSpace(el.Text[len("else"):])
			if startsWord(et, "if") {
				c2, r2 := header(et, "if")
				res.Branches = append(res.Branches, core.Branch{Cond: expr(c2), Body: p.sub(el, r2)})
				continue
			}
			res.Else = p.sub(el, et)
			break
		}
		return []core.Stmt{res}
	case startsWord(t, "for"):
		h, rest := header(t, "for")
		body := p.sub(l, rest)
		parts := textparse.SplitTop(h, ',', `"'`)
		if len(parts) == 1 {
			parts = textparse.SplitTop(h, ';', `"'`)
		}
		if len(parts) >= 2 {
			// C-style: for(var/i = 0, i < 10, i++)
			var out []core.Stmt
			out = append(out, p.statement(textparse.Line{Text: parts[0]})...)
			var cond core.Expr = core.Bool("true")
			if strings.TrimSpace(parts[1]) != "" {
				cond = expr(parts[1])
			}
			if len(parts) > 2 {
				body = append(body, p.statement(textparse.Line{Text: parts[2]})...)
			}
			return append(out, &core.While{Cond: cond, Body: body})
		}
		in := textparse.IndexTop(h, " in ", `"'`, false)
		if in < 0 {
			// for(x) iterates world contents
			return []core.Stmt{&core.For{Vars: []string{lastSeg(h)}, Iter: core.Var("world"), Body: body}}
		}
		target := strings.TrimSpace(h[:in])
		iter := strings.TrimSpace(h[in+4:])
		if to := textparse.IndexTop(iter, " to ", `"'`, false); to >= 0 {
			return []core.Stmt{&core.For{Vars: []string{lastSeg(target)}, Iter: &core.Binary{Op: "..", L: expr(iter[:to]), R: expr(iter[to+4:])}, Body: body}}
		}
		return []core.Stmt{&core.For{Vars: []string{lastSeg(target)}, Iter: expr(iter), Body: body}}
	case startsWord(t, "while"):
		cond, rest := header(t, "while")
		return []core.Stmt{&core.While{Cond: expr(cond), Body: p.sub(l, rest)}}
	case startsWord(t, "do"):
		body := p.sub(l, strings.TrimSpace(t[2:]))
		var cond core.Expr = core.Bool("true")
		if p.i < len(p.lines) && p.lines[p.i].Indent == l.Indent && startsWord(p.lines[p.i].Text, "while") {
			c, _ := header(p.lines[p.i].Text, "while")
			cond = expr(c)
			p.i++
		}
		return []core.Stmt{&core.While{Cond: cond, Body: body, Do: true}}
	case startsWord(t, "switch"):
		subj, _ := header(t, "switch")
		s := &core.Switch{Subject: expr(subj)}
		for p.i < len(p.lines) && p.lines[p.i].Indent > l.Indent {
			cl := p.lines[p.i]
			p.i++
			ct := strings.TrimSpace(cl.Text)
			if startsWord(ct, "if") {
				vals, rest := header(ct, "if")
				var vs []core.Expr
				for _, v := range textparse.SplitTop(vals, ',', `"'`) {
					if to := textparse.IndexTop(v, " to ", `"'`, false); to >= 0 {
						vs = append(vs, &core.Binary{Op: "..", L: expr(v[:to]), R: expr(v[to+4:])})
						continue
					}
					vs = append(vs, expr(v))
				}
				s.Cases = append(s.Cases, core.Case{Values: vs, Body: p.sub(cl, rest)})
			} else if startsWord(ct, "else") {
				s.HasDef = true
				s.Default = p.sub(cl, strings.TrimSpace(ct[4:]))
			}
		}
		return []core.Stmt{s}
	case startsWord(t, "spawn"):
		_, rest := header(t, "spawn")
		return []core.Stmt{&core.Block{Kind: "SPAWN", Body: p.sub(l, rest)}}
	case startsWord(t, "try"):
		tr := &core.Try{Body: p.sub(l, strings.TrimSpace(t[3:]))}
		if p.i < len(p.lines) && p.lines[p.i].Indent == l.Indent && startsWord(p.lines[p.i].Text, "catch") {
			cl := p.lines[p.i]
			p.i++
			v, rest := header(cl.Text, "catch")
			tr.Catches = []core.Catch{{Var: lastSeg(v), Body: p.sub(cl, rest)}}
		}
		return []core.Stmt{tr}
	case startsWord(t, "return"):
		r := strings.TrimSpace(t[len("return"):])
		if r == "" {
			return []core.Stmt{&core.Return{}}
		}
		return []core.Stmt{&core.Return{X: expr(r)}}
	case t == "break" || startsWord(t, "break"):
		return []core.Stmt{&core.Break{}}
	case t == "continue" || startsWord(t, "continue"):
		return []core.Stmt{&core.Continue{}}
	case startsWord(t, "throw"):
		return []core.Stmt{&core.Throw{X: expr(t[len("throw"):])}}
	case startsWord(t, "del"):
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{"del"}, Args: []core.Expr{expr(strings.Trim(strings.TrimSpace(t[3:]), "()"))}}}}
	case startsWord(t, "sleep"):
		_, _ = header(t, "sleep")
		return []core.Stmt{&core.ExprStmt{X: expr(t)}}
	case strings.HasPrefix(t, "var/"):
		return varDecl(t)
	case strings.HasPrefix(t, "set "):
		return nil
	}
	// output: world << "x"
	if i := textparse.IndexTop(t, "<<", `"'`, false); i > 0 && !strings.Contains(t[:i], "=") {
		return []core.Stmt{&core.Output{X: expr(t[i+2:])}}
	}
	if strings.HasSuffix(t, "++") || strings.HasSuffix(t, "--") {
		return []core.Stmt{core.IncDec(expr(t[:len(t)-2]), t[len(t)-2:])}
	}
	for _, op := range []string{"+=", "-=", "*=", "/=", "%=", "|=", "&=", "^=", "<<=", ">>="} {
		if i := textparse.IndexTop(t, op, `"'`, false); i > 0 {
			return []core.Stmt{core.AssignOp([]core.Expr{expr(t[:i])}, op, expr(t[i+len(op):]))}
		}
	}
	if i := textparse.IndexTop(t, "=", `"'`, false); i > 0 && !strings.ContainsAny(t[i-1:i], "=!<>") && !strings.HasPrefix(t[i:], "==") {
		return []core.Stmt{&core.Assign{Targets: []core.Expr{expr(t[:i])}, Value: expr(t[i+1:])}}
	}
	return core.ExprStmtOf(expr(t))
}

func lastSeg(s string) string {
	s = strings.TrimSpace(s)
	segs := strings.Split(s, "/")
	return strings.TrimSpace(segs[len(segs)-1])
}
