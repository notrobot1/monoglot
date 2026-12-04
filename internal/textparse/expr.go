// Package textparse is a small configurable tokenizer and Pratt expression
// parser used by the hand-written front-ends (VB.NET, DM, Robot Framework
// conditions, ...). It produces core.Expr values directly.
package textparse

import (
	"strings"
	"unicode"

	"github.com/notrobot1/monoglot/core"
)

// Config tunes the expression syntax.
type Config struct {
	CaseInsensitive bool              // keywords and word operators ignore case
	WordOps         map[string]string // lower-case word -> canonical operator
	Self            []string          // receiver keywords
	Nil             []string          // null literals
	EqualIsCompare  bool              // '=' inside expressions compares (VB, Pascal)
	AmpConcat       bool              // '&' concatenates strings (VB)
	ColonMember     bool              // a:b is member access (DM)
	SingleQuoteStr  bool              // 'text' is a string (otherwise a comment / char)
	VarSigils       string            // characters stripped from names ("$@")
	RobotVars       bool              // ${name} / @{name} / &{name} are variables
	NewKeyword      string            // "new" / "New"
	Lambda          func(p *Parser) core.Expr
}

// Token kinds.
const (
	tEOF = iota
	tIdent
	tNum
	tStr
	tOp
)

// Token is a lexical token.
type Token struct {
	Kind  int
	Text  string
	Pos   int
	Space bool // preceded by white space
}

// Lex splits s into tokens.
func Lex(s string, cfg *Config) []Token {
	var out []Token
	ops := []string{"===", "!==", "**=", "//=", ">>=", "<<=", "...", "?.", "?:", "??", "==", "!=", "<>", "<=", ">=", "&&", "||", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<", ">>", "->", "=>", "::", "**", "//", "++", "--", ":=", "..", "~=", "in", "+", "-", "*", "/", "%", "<", ">", "=", "!", "&", "|", "^", "~", "?", ":", ".", ",", "(", ")", "[", "]", "{", "}", ";", "\\"}
	i := 0
	space := false
	for i < len(s) {
		r := rune(s[i])
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			i++
			space = true
			continue
		}
		start := i
		switch {
		case cfg.RobotVars && (r == '$' || r == '@' || r == '&' || r == '%') && i+1 < len(s) && s[i+1] == '{':
			j := strings.IndexByte(s[i:], '}')
			if j < 0 {
				j = len(s) - i - 1
			}
			name := s[i+2 : i+j]
			out = append(out, Token{Kind: tIdent, Text: name, Pos: start, Space: space})
			i += j + 1
		case r == '"' || r == '`' || (r == '\'' && cfg.SingleQuoteStr):
			q := s[i]
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' && q != '"' || s[j] == '\\' && !cfg.CaseInsensitive {
					j += 2
					continue
				}
				if s[j] == q {
					if j+1 < len(s) && s[j+1] == q { // "" escape
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(s) {
				j = len(s) - 1
			}
			out = append(out, Token{Kind: tStr, Text: s[i+1 : j], Pos: start, Space: space})
			i = j + 1
		case unicode.IsDigit(r) || (r == '.' && i+1 < len(s) && unicode.IsDigit(rune(s[i+1]))):
			j := i
			for j < len(s) && (isWord(rune(s[j])) || s[j] == '.' && j+1 < len(s) && unicode.IsDigit(rune(s[j+1]))) {
				j++
			}
			out = append(out, Token{Kind: tNum, Text: s[i:j], Pos: start, Space: space})
			i = j
		case isWordStart(r) || strings.ContainsRune(cfg.VarSigils, r):
			j := i + 1
			for j < len(s) && isWord(rune(s[j])) {
				j++
			}
			out = append(out, Token{Kind: tIdent, Text: s[i:j], Pos: start, Space: space})
			i = j
		default:
			matched := false
			for _, op := range ops {
				if op == "in" {
					continue
				}
				if strings.HasPrefix(s[i:], op) {
					out = append(out, Token{Kind: tOp, Text: op, Pos: start, Space: space})
					i += len(op)
					matched = true
					break
				}
			}
			if !matched {
				i++ // skip unknown rune
			}
		}
		space = false
	}
	return append(out, Token{Kind: tEOF, Pos: len(s)})
}

func isWordStart(r rune) bool { return r == '_' || unicode.IsLetter(r) || r > 127 }
func isWord(r rune) bool      { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || r > 127 }

// Parser is a Pratt parser over a token slice.
type Parser struct {
	Toks []Token
	I    int
	Cfg  *Config
	Src  string
}

// New creates a parser for s.
func New(s string, cfg *Config) *Parser {
	return &Parser{Toks: Lex(s, cfg), Cfg: cfg, Src: s}
}

// ParseExpr parses a whole string as one expression.
func ParseExpr(s string, cfg *Config) core.Expr {
	p := New(s, cfg)
	e := p.Expr(0)
	if e == nil {
		return &core.Opaque{}
	}
	return e
}

// Peek returns the current token.
func (p *Parser) Peek() Token { return p.Toks[p.I] }

// PeekN returns the token n positions ahead.
func (p *Parser) PeekN(n int) Token {
	if p.I+n < len(p.Toks) {
		return p.Toks[p.I+n]
	}
	return Token{Kind: tEOF}
}

// Next consumes a token.
func (p *Parser) Next() Token {
	t := p.Toks[p.I]
	if t.Kind != tEOF {
		p.I++
	}
	return t
}

// AtEOF reports end of input.
func (p *Parser) AtEOF() bool { return p.Peek().Kind == tEOF }

// Is reports whether the current token is op/word w.
func (p *Parser) Is(w string) bool {
	t := p.Peek()
	if t.Kind == tOp {
		return t.Text == w
	}
	if t.Kind == tIdent {
		if p.Cfg.CaseInsensitive {
			return strings.EqualFold(t.Text, w)
		}
		return t.Text == w
	}
	return false
}

// Accept consumes w if present.
func (p *Parser) Accept(w string) bool {
	if p.Is(w) {
		p.Next()
		return true
	}
	return false
}

// Rest returns the unparsed source text.
func (p *Parser) Rest() string {
	if p.AtEOF() {
		return ""
	}
	return p.Src[p.Peek().Pos:]
}

func (p *Parser) word(t Token) string {
	if t.Kind != tIdent {
		return ""
	}
	w := t.Text
	if p.Cfg.CaseInsensitive {
		w = strings.ToLower(w)
	}
	return w
}

// infix returns the canonical operator and binding power of the current
// token when it is a binary operator.
func (p *Parser) infix() (string, int) {
	t := p.Peek()
	if t.Kind == tIdent {
		if op, ok := p.Cfg.WordOps[strings.ToLower(t.Text)]; ok {
			switch op {
			case "OR", "XOR":
				return op, 1
			case "AND":
				return op, 2
			case "==", "!=", "IS", "IS NOT", "IN", "NOT IN", "MATCH", "<", ">", "<=", ">=":
				return op, 4
			case "%", "//", "*", "/":
				return op, 6
			case "<<", ">>":
				return op, 5
			case "+", "-":
				return op, 5
			case "TO":
				return op, 3
			}
		}
		return "", 0
	}
	if t.Kind != tOp {
		return "", 0
	}
	switch t.Text {
	case "||", "??":
		return core.NormOp(t.Text), 1
	case "&&":
		return "AND", 2
	case "?":
		return "?", 2
	case "==", "!=", "===", "!==", "<", ">", "<=", ">=", "<>", "~=":
		return core.NormOp(t.Text), 4
	case "=":
		if p.Cfg.EqualIsCompare {
			return "==", 4
		}
		return "", 0
	case "|":
		return "|", 3
	case "^":
		return "^", 3
	case "&":
		if p.Cfg.AmpConcat {
			return "+", 5
		}
		return "&", 3
	case "<<", ">>":
		return t.Text, 5
	case "+", "-":
		return t.Text, 5
	case "..":
		return "..", 4
	case "*", "/", "%", "//", "\\":
		if t.Text == "\\" {
			return "//", 6
		}
		return t.Text, 6
	case "**":
		return "**", 7
	}
	return "", 0
}

// Expr parses an expression with minimum binding power min.
func (p *Parser) Expr(min int) core.Expr {
	left := p.unary()
	if left == nil {
		return nil
	}
	for {
		op, bp := p.infix()
		if bp == 0 || bp <= min {
			return left
		}
		p.Next()
		if op == "?" {
			a := p.Expr(0)
			p.Accept(":")
			b := p.Expr(1)
			left = &core.Ternary{C: left, A: a, B: b}
			continue
		}
		if op == "IS" && p.Accept("not") {
			op = "IS NOT"
		}
		if op == "NOT IN" {
			p.Accept("in")
		}
		right := p.Expr(bp)
		if right == nil {
			return left
		}
		left = &core.Binary{Op: op, L: left, R: right}
	}
}

func (p *Parser) unary() core.Expr {
	t := p.Peek()
	if t.Kind == tOp {
		switch t.Text {
		case "-", "+", "~":
			p.Next()
			x := p.unary()
			if t.Text == "+" {
				return x
			}
			return &core.Unary{Op: t.Text, X: x}
		case "!":
			p.Next()
			return &core.Unary{Op: "NOT", X: p.unary()}
		case "++", "--", "&", "*":
			p.Next()
			return p.unary()
		}
	}
	if t.Kind == tIdent {
		w := strings.ToLower(t.Text)
		if op, ok := p.Cfg.WordOps[w]; ok && op == "NOT" {
			p.Next()
			return &core.Unary{Op: "NOT", X: p.Expr(3)}
		}
		if w == "await" {
			p.Next()
			return &core.Unary{Op: "AWAIT", X: p.unary()}
		}
	}
	return p.postfix(p.primary())
}

func (p *Parser) primary() core.Expr {
	t := p.Peek()
	switch t.Kind {
	case tNum:
		p.Next()
		return core.Num(t.Text)
	case tStr:
		p.Next()
		return core.Str(t.Text)
	case tIdent:
		w := strings.ToLower(t.Text)
		if p.Cfg.Lambda != nil {
			if e := p.Cfg.Lambda(p); e != nil {
				return e
			}
		}
		if p.Cfg.NewKeyword != "" && w == strings.ToLower(p.Cfg.NewKeyword) {
			p.Next()
			name := p.typeName()
			var args []core.Expr
			if p.Is("(") {
				p.Next()
				args = p.Args(")")
			}
			// object initialisers: New T With {...} / new T {...}
			if p.Accept("with") || p.Is("{") {
				p.skipBalanced()
			}
			return &core.Call{Name: []string{name}, Args: args, New: true}
		}
		p.Next()
		switch w {
		case "true", "#t", "$true":
			return core.Bool("true")
		case "false", "#f", "$false":
			return core.Bool("false")
		}
		for _, n := range p.Cfg.Nil {
			if w == strings.ToLower(n) {
				return core.Nil()
			}
		}
		for _, s := range p.Cfg.Self {
			if (p.Cfg.CaseInsensitive && w == strings.ToLower(s)) || t.Text == s {
				return &core.Self{}
			}
		}
		return core.Var(strings.TrimLeft(t.Text, p.Cfg.VarSigils))
	case tOp:
		switch t.Text {
		case "(":
			p.Next()
			e := p.Expr(0)
			if p.Is(",") {
				items := []core.Expr{e}
				for p.Accept(",") {
					items = append(items, p.Expr(0))
				}
				e = &core.List{Items: items}
			}
			p.Accept(")")
			return e
		case "[":
			p.Next()
			return &core.List{Items: p.Args("]")}
		case "{":
			p.Next()
			return &core.List{Items: p.Args("}")}
		case ".":
			// leading-dot member (VB With blocks): .Name
			p.Next()
			if p.Peek().Kind == tIdent {
				return &core.Member{X: &core.Self{}, Field: p.Next().Text}
			}
		}
	}
	if t.Kind != tEOF {
		p.Next()
		return &core.Opaque{}
	}
	return nil
}

func (p *Parser) typeName() string {
	var parts []string
	for p.Peek().Kind == tIdent {
		parts = append(parts, p.Next().Text)
		if !p.Accept(".") {
			break
		}
	}
	if p.Is("(") && p.PeekN(1).Kind == tIdent && strings.EqualFold(p.PeekN(1).Text, "of") {
		p.skipBalanced()
	}
	if p.Is("<") {
		p.skipBalanced()
	}
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

func (p *Parser) skipBalanced() {
	open := p.Next().Text
	close := map[string]string{"(": ")", "[": "]", "{": "}", "<": ">"}[open]
	depth := 1
	for !p.AtEOF() && depth > 0 {
		t := p.Next()
		if t.Kind == tOp {
			if t.Text == open {
				depth++
			} else if t.Text == close {
				depth--
			}
		}
	}
}

// Args parses a comma separated list up to the closing token.
func (p *Parser) Args(close string) []core.Expr {
	var out []core.Expr
	for !p.AtEOF() && !p.Is(close) {
		// named arguments: name := value / name: value
		if p.Peek().Kind == tIdent && (p.PeekN(1).Text == ":=" || (p.PeekN(1).Text == ":" && !p.Cfg.ColonMember)) && p.PeekN(1).Kind == tOp {
			p.Next()
			p.Next()
		}
		e := p.Expr(0)
		if e == nil {
			break
		}
		out = append(out, e)
		if !p.Accept(",") {
			break
		}
	}
	p.Accept(close)
	return out
}

func (p *Parser) postfix(e core.Expr) core.Expr {
	for e != nil {
		t := p.Peek()
		if t.Kind != tOp {
			return e
		}
		switch {
		case t.Text == "(" && !t.Space || t.Text == "(" && isCallable(e):
			p.Next()
			// VB generic call: f(Of T)(x)
			if p.Peek().Kind == tIdent && strings.EqualFold(p.Peek().Text, "of") {
				for !p.AtEOF() && !p.Is(")") {
					p.Next()
				}
				p.Accept(")")
				continue
			}
			args := p.Args(")")
			e = core.MakeCall(e, args)
		case t.Text == "[":
			p.Next()
			args := p.Args("]")
			var idx core.Expr
			if len(args) == 1 {
				idx = args[0]
			} else {
				idx = &core.List{Items: args}
			}
			e = &core.Index{X: e, I: idx}
		case t.Text == "." || t.Text == "?." || t.Text == "->" || t.Text == "::" || (t.Text == ":" && p.Cfg.ColonMember && !t.Space && p.PeekN(1).Kind == tIdent && !p.PeekN(1).Space):
			p.Next()
			n := p.Peek()
			if n.Kind != tIdent {
				return e
			}
			p.Next()
			e = &core.Member{X: e, Field: n.Text}
		case t.Text == "++" || t.Text == "--" || t.Text == "!" && !t.Space:
			p.Next()
		default:
			return e
		}
	}
	return e
}

func isCallable(e core.Expr) bool {
	switch e.(type) {
	case *core.Ident, *core.Member:
		return true
	}
	return false
}
