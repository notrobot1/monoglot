// Package razor registers the ASP.NET Razor / Blazor (.cshtml, .razor)
// front-end. The template is lowered to C# (markup becomes __output(expr)
// calls, @code / @functions blocks become class members) and parsed with the
// real C# grammar; the wrapper is removed again afterwards, so the result is
// the same IR the C# front-end produces plus OUTPUT statements.
package razor

import (
	"strings"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/internal/textparse"
	"github.com/notrobot1/monoglot/lang/csharp"
)

func init() {
	core.Register(core.Language{
		Name:       "razor",
		Aliases:    []string{"cshtml", "blazor"},
		Extensions: []string{".cshtml", ".razor", ".vbhtml"},
		Parser:     core.ParserFunc(Parse),
	})
}

const (
	pageClass  = "__RazorPage"
	renderFunc = "__Render"
	outputFunc = "__output"
	quotes     = `"'`
)

type lowerer struct {
	usings  strings.Builder
	members strings.Builder
}

// Lower converts Razor source to an equivalent C# program (exported for
// debugging).
func Lower(src string) string {
	l := &lowerer{}
	body := l.markup(src)
	var out strings.Builder
	out.WriteString(l.usings.String())
	out.WriteString("class " + pageClass + " {\n")
	out.WriteString(l.members.String())
	out.WriteString("\nvoid " + renderFunc + "() {\n")
	out.WriteString(body)
	out.WriteString("\n}\n}\n")
	return out.String()
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func readIdent(s string, i int) string {
	j := i
	for j < len(s) && isIdentByte(s[j]) {
		j++
	}
	return s[i:j]
}

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

var controlWords = map[string]bool{
	"if": true, "foreach": true, "for": true, "while": true, "switch": true, "lock": true,
	"try": true, "do": true, "using": true,
}

var directives = map[string]bool{
	"page": true, "model": true, "inject": true, "inherits": true, "layout": true, "namespace": true,
	"attribute": true, "implements": true, "addTagHelper": true, "removeTagHelper": true,
	"tagHelperPrefix": true, "rendermode": true, "typeparam": true, "preservewhitespace": true,
	"using": true, "section": true,
}

// markup converts markup-mode text into C# statements.
func (l *lowerer) markup(s string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		j := strings.IndexByte(s[i:], '@')
		if j < 0 {
			break
		}
		j += i
		if j > 0 && isIdentByte(s[j-1]) { // e-mail address
			i = j + 1
			continue
		}
		if j+1 >= len(s) {
			break
		}
		next := s[j+1]
		switch {
		case next == '@':
			i = j + 2
		case next == '*':
			k := strings.Index(s[j+2:], "*@")
			if k < 0 {
				return b.String()
			}
			i = j + 2 + k + 2
		case next == ':':
			// @: text line
			k := strings.IndexByte(s[j:], '\n')
			if k < 0 {
				k = len(s) - j
			}
			b.WriteString(l.markup(s[j+2 : j+k]))
			i = j + k
		case next == '{':
			k := textparse.Balanced(s, j+1, quotes)
			if k < 0 {
				k = len(s)
			}
			b.WriteString(l.code(s[j+2 : max(j+2, k-1)]))
			b.WriteString("\n")
			i = k
		case next == '(':
			k := textparse.Balanced(s, j+1, quotes)
			if k < 0 {
				k = len(s)
			}
			b.WriteString(outputFunc + "(" + s[j+2:max(j+2, k-1)] + ");\n")
			i = k
		case isIdentByte(next):
			w := readIdent(s, j+1)
			after := j + 1 + len(w)
			switch {
			case w == "code" || w == "functions":
				k := strings.IndexByte(s[after:], '{')
				if k < 0 {
					i = after
					continue
				}
				open := after + k
				end := textparse.Balanced(s, open, quotes)
				if end < 0 {
					end = len(s)
				}
				l.members.WriteString(l.code(s[open+1 : max(open+1, end-1)]))
				l.members.WriteString("\n")
				i = end
			case controlWords[w] && !(w == "using" && !strings.HasPrefix(strings.TrimLeft(s[after:], " \t"), "(")):
				stmt, end := l.control(s, j+1)
				b.WriteString(stmt)
				i = end
			case directives[w]:
				k := strings.IndexByte(s[after:], '\n')
				if k < 0 {
					k = len(s) - after
				}
				arg := strings.TrimSpace(s[after : after+k])
				switch w {
				case "using":
					l.usings.WriteString("using " + strings.TrimSuffix(arg, ";") + ";\n")
				case "inject":
					l.members.WriteString(arg + ";\n")
				case "section":
					if o := strings.IndexByte(s[after:], '{'); o >= 0 {
						open := after + o
						end := textparse.Balanced(s, open, quotes)
						if end < 0 {
							end = len(s)
						}
						b.WriteString(l.markup(s[open+1 : max(open+1, end-1)]))
						i = end
						continue
					}
				}
				i = after + k
			default:
				// implicit expression: @a.b(c)[d]
				k := after
				for k < len(s) {
					switch {
					case s[k] == '.' && k+1 < len(s) && isIdentByte(s[k+1]):
						k = k + 1 + len(readIdent(s, k+1))
					case s[k] == '(' || s[k] == '[':
						e := textparse.Balanced(s, k, quotes)
						if e < 0 {
							k = len(s)
						} else {
							k = e
						}
					default:
						goto done
					}
				}
			done:
				b.WriteString(outputFunc + "(" + s[j+1:k] + ");\n")
				i = k
			}
		default:
			i = j + 1
		}
	}
	return b.String()
}

// control lowers "@if (...) { ... } else { ... }" starting at s[at] (the
// keyword) and returns the C# text and the index after it.
func (l *lowerer) control(s string, at int) (string, int) {
	var b strings.Builder
	i := at
	for {
		w := readIdent(s, i)
		b.WriteString(w)
		i += len(w)
		i = skipSpace(s, i)
		// "else if"
		if w == "else" && strings.HasPrefix(s[i:], "if") {
			b.WriteString(" if")
			i += 2
			i = skipSpace(s, i)
		}
		if i < len(s) && s[i] == '(' {
			e := textparse.Balanced(s, i, quotes)
			if e < 0 {
				return b.String(), len(s)
			}
			b.WriteString(" " + s[i:e])
			i = skipSpace(s, e)
		}
		if i >= len(s) || s[i] != '{' {
			if w == "while" { // do { } while (x);
				if i < len(s) && s[i] == ';' {
					i++
				}
				b.WriteString(";\n")
			}
			return b.String() + "\n", i
		}
		e := textparse.Balanced(s, i, quotes)
		if e < 0 {
			e = len(s)
		}
		b.WriteString(" {\n" + l.code(s[i+1:max(i+1, e-1)]) + "\n}\n")
		i = e
		k := skipSpace(s, i)
		nw := readIdent(s, k)
		if nw == "else" || nw == "catch" || nw == "finally" || (w == "" && nw == "while") || (strings.HasPrefix(b.String(), "do") && nw == "while") {
			i = k
			continue
		}
		return b.String(), i
	}
}

var voidTags = map[string]bool{"br": true, "img": true, "input": true, "hr": true, "meta": true, "link": true, "area": true, "base": true, "col": true, "source": true, "wbr": true, "track": true, "embed": true, "param": true}

func startsMarkup(t string) bool {
	if len(t) < 2 || t[0] != '<' {
		return false
	}
	c := t[1]
	return c == '/' || c == '!' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// depthDelta counts opened minus closed elements on a markup line.
func depthDelta(t string) int {
	d := 0
	for i := 0; i < len(t); i++ {
		if t[i] != '<' || i+1 >= len(t) {
			continue
		}
		if t[i+1] == '/' {
			d--
			continue
		}
		if !isIdentByte(t[i+1]) {
			continue
		}
		name := strings.ToLower(readIdent(t, i+1))
		end := strings.IndexByte(t[i:], '>')
		if end < 0 {
			d++
			continue
		}
		if voidTags[name] || t[i+end-1] == '/' {
			continue
		}
		d++
	}
	return d
}

// code converts code-mode text (C# with embedded markup) into C#.
func (l *lowerer) code(s string) string {
	var b strings.Builder
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(t, "@:"):
			b.WriteString(l.markup(t[2:]))
		case startsMarkup(t):
			chunk := []string{t}
			depth := depthDelta(t)
			for depth > 0 && i+1 < len(lines) {
				i++
				nt := strings.TrimSpace(lines[i])
				chunk = append(chunk, nt)
				depth += depthDelta(nt)
			}
			b.WriteString(l.markup(strings.Join(chunk, "\n")))
		default:
			b.WriteString(lines[i])
			b.WriteString("\n")
		}
	}
	return b.String()
}

// Parse converts a Razor template.
func Parse(src []byte) (*core.Module, error) {
	cs := Lower(string(src))
	m, err := csharp.Spec.Parse([]byte(cs))
	if err != nil {
		return nil, err
	}
	var out []core.Stmt
	var render []core.Stmt
	for _, s := range m.Body {
		cl, ok := s.(*core.Class)
		if !ok || cl.Name != pageClass {
			out = append(out, s)
			continue
		}
		for _, mem := range cl.Body {
			if f, ok := mem.(*core.Func); ok && f.Name == renderFunc {
				render = f.Body
				continue
			}
			out = append(out, mem)
		}
	}
	body := append(render, out...)
	// imports first
	var imports, rest []core.Stmt
	for _, s := range body {
		if _, ok := s.(*core.Import); ok {
			imports = append(imports, s)
		} else {
			rest = append(rest, s)
		}
	}
	body = rewrite(append(imports, rest...))
	return &core.Module{Language: "razor", Body: body}, nil
}

// rewrite turns __output(x) calls into Output statements.
func rewrite(body []core.Stmt) []core.Stmt {
	for i, s := range body {
		switch s := s.(type) {
		case *core.ExprStmt:
			if c, ok := s.X.(*core.Call); ok && len(c.Name) == 1 && c.Name[0] == outputFunc {
				var x core.Expr
				if len(c.Args) > 0 {
					x = c.Args[0]
				}
				body[i] = &core.Output{X: x}
			}
		case *core.Func:
			s.Body = rewrite(s.Body)
		case *core.Class:
			s.Body = rewrite(s.Body)
		case *core.If:
			for j := range s.Branches {
				s.Branches[j].Body = rewrite(s.Branches[j].Body)
			}
			s.Else = rewrite(s.Else)
		case *core.For:
			s.Body = rewrite(s.Body)
		case *core.While:
			s.Body = rewrite(s.Body)
		case *core.Switch:
			for j := range s.Cases {
				s.Cases[j].Body = rewrite(s.Cases[j].Body)
			}
			s.Default = rewrite(s.Default)
		case *core.Try:
			s.Body = rewrite(s.Body)
			for j := range s.Catches {
				s.Catches[j].Body = rewrite(s.Catches[j].Body)
			}
			s.Finally = rewrite(s.Finally)
		case *core.Block:
			s.Body = rewrite(s.Body)
		}
	}
	return body
}
