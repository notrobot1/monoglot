// Package token splits monoglot pseudocode into a flat list of tokens for
// training models.
//
//	FUN FUNC_NAME ARG VAR_NAME          ->  FUN FUNC_NAME ARG VAR_NAME NEWLINE
//	  VAR_INIT rows = CALL dbQuery(STR) ->  VAR_INIT row = CALL db queri ( STR ) NEWLINE
//
// Keywords, placeholders (VAR_NAME, FUNC_1, ...), literals markers (NUM, STR)
// and every operator or punctuation mark are separate tokens. Real names
// (present when the pseudocode was rendered with WithVarNames, WithFuncNames,
// ...) are split into sub-words (camelCase, snake_case, kebab-case, digits),
// lower-cased and stemmed with the Snowball stemmers, so that
// "loadUsers", "load_user" and "LoadedUsers" all become "load" "user".
package token

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kljensen/snowball/english"
	"github.com/kljensen/snowball/russian"
)

// Special tokens.
const (
	Newline    = "NEWLINE" // end of a pseudocode line (statement boundary)
	Indent     = "INDENT"  // indentation increased (WithIndentTokens)
	Dedent     = "DEDENT"  // indentation decreased (WithIndentTokens)
	IdentStart = "<ID>"    // start of the sub-words of one name (WithIdentMarkers)
	IdentEnd   = "</ID>"   // end of the sub-words of one name (WithIdentMarkers)
	StrQuote   = `"`       // delimits the words of a kept string literal
)

// Keywords are the words of the pseudocode itself. They are emitted as-is.
var Keywords = map[string]bool{
	"FUN": true, "ARG": true, "END": true, "CLASS": true, "FIELD": true,
	"VAR_INIT": true, "ASSIGN": true, "CALL": true, "NEW": true, "EXPR": true,
	"IF": true, "ELIF": true, "ELSE": true, "SWITCH": true, "CASE": true, "DEFAULT": true,
	"FOR": true, "IN": true, "WHILE": true, "DO": true,
	"RETURN": true, "BREAK": true, "CONTINUE": true, "THROW": true,
	"TRY": true, "CATCH": true, "FINALLY": true,
	"IMPORT": true, "OUTPUT": true, "BLOCK": true, "QUERY": true, "LAMBDA": true, "ITEM": true,
	"AND": true, "OR": true, "NOT": true, "XOR": true, "IS": true, "MATCH": true,
	"TRUE": true, "FALSE": true, "NIL": true, "NUM": true, "STR": true, "SELF": true,
	"AWAIT": true, "DEFER": true, "SPAWN": true, "YIELD": true, "ASSERT": true, "GOTO": true, "STOP": true,
}

// SQLKeywords are recognised as keywords on QUERY lines.
var SQLKeywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "JOIN": true, "ON": true, "ORDER": true, "GROUP": true,
	"BY": true, "HAVING": true, "LIMIT": true, "OFFSET": true, "INSERT": true, "INTO": true, "VALUES": true,
	"UPDATE": true, "SET": true, "DELETE": true, "CREATE": true, "DROP": true, "ALTER": true, "TABLE": true,
	"INDEX": true, "VIEW": true, "PARTITION": true, "WITH": true, "UNION": true, "TRUNCATE": true,
}

var placeholder = regexp.MustCompile(`^(VAR|FUNC|CALL|TYPE|MODULE)_(NAME|\d+)$`)

// operators, longest first.
var operators = []string{
	"...", "=>", "==", "!=", "<=", ">=", ":=", "**", "//", "..", "??", "<<", ">>", "&&", "||", "->",
	"+", "-", "*", "/", "%", "<", ">", "=", "!", "&", "|", "^", "~", "?", ":", ".", ",",
	"(", ")", "[", "]", "{", "}", ";", "#", "@", "\\",
}

// Options control tokenisation. The zero value is the recommended setting.
type Options struct {
	NoStem        bool // keep sub-words unstemmed ("users" stays "users")
	NoSplit       bool // keep a name as one (lower-cased, stemmed) token
	KeepCase      bool // do not lower-case sub-words
	NoNewlines    bool // do not emit NEWLINE tokens
	IndentTokens  bool // emit INDENT / DEDENT when the nesting changes
	IdentMarkers  bool // wrap the sub-words of each name in <ID> ... </ID>
	SplitLiterals bool // split kept string literals into stemmed words between " tokens (default: one STR token)
	KeepNumbers   bool // keep kept numeric literals as they are (default: NUM)
}

// Option is a functional option.
type Option func(*Options)

func WithoutStemming() Option        { return func(o *Options) { o.NoStem = true } }
func WithoutSplitting() Option       { return func(o *Options) { o.NoSplit = true } }
func WithCase() Option               { return func(o *Options) { o.KeepCase = true } }
func WithoutNewlines() Option        { return func(o *Options) { o.NoNewlines = true } }
func WithIndentTokens() Option       { return func(o *Options) { o.IndentTokens = true } }
func WithIdentMarkers() Option       { return func(o *Options) { o.IdentMarkers = true } }
func WithStringWords() Option        { return func(o *Options) { o.SplitLiterals = true } }
func WithNumbers() Option            { return func(o *Options) { o.KeepNumbers = true } }
func WithOptions(src Options) Option { return func(o *Options) { *o = src } }

// Tokenize converts pseudocode (the output of monoglot.Convert) into tokens.
func Tokenize(pseudo string, opts ...Option) []string {
	var o Options
	for _, f := range opts {
		if f != nil {
			f(&o)
		}
	}
	t := &tokenizer{o: o}
	var indents []int
	for _, line := range strings.Split(strings.ReplaceAll(pseudo, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if o.IndentTokens {
			ind := len(line) - len(strings.TrimLeft(line, " \t"))
			switch {
			case len(indents) == 0 || ind > indents[len(indents)-1]:
				if len(indents) > 0 {
					t.out = append(t.out, Indent)
				}
				indents = append(indents, ind)
			default:
				for len(indents) > 1 && ind < indents[len(indents)-1] {
					indents = indents[:len(indents)-1]
					t.out = append(t.out, Dedent)
				}
			}
		}
		t.line(line)
		if !o.NoNewlines {
			t.out = append(t.out, Newline)
		}
	}
	if o.IndentTokens {
		for len(indents) > 1 {
			indents = indents[:len(indents)-1]
			t.out = append(t.out, Dedent)
		}
	}
	return t.out
}

type tokenizer struct {
	o   Options
	out []string
}

func isWordStart(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) }
func isWordPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (t *tokenizer) line(s string) {
	prev := ""
	query := false
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == ' ' || r == '\t':
			i += size
			continue
		case r == '"':
			// Go-quoted string literal (rendered with strconv.Quote)
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' {
					j += 2
					continue
				}
				if s[j] == '"' {
					break
				}
				j++
			}
			if j >= len(s) {
				j = len(s) - 1
			}
			raw := s[i : j+1]
			val, err := strconv.Unquote(raw)
			if err != nil {
				val = strings.Trim(raw, `"`)
			}
			t.stringLit(val)
			i = j + 1
			prev = "STR"
			continue
		case unicode.IsDigit(r):
			j := i
			for j < len(s) {
				c := rune(s[j])
				if isWordPart(c) || (c == '.' && j+1 < len(s) && unicode.IsDigit(rune(s[j+1]))) {
					j++
					continue
				}
				break
			}
			if t.o.KeepNumbers {
				t.out = append(t.out, strings.ToLower(s[i:j]))
			} else {
				t.out = append(t.out, "NUM")
			}
			i = j
			prev = "NUM"
			continue
		case isWordStart(r) || r == '@':
			j := i + size
			for j < len(s) {
				c, cs := utf8.DecodeRuneInString(s[j:])
				if isWordPart(c) {
					j += cs
					continue
				}
				// kebab-case names (Lisp, Robot): letter-letter
				if c == '-' && j+1 < len(s) {
					n, _ := utf8.DecodeRuneInString(s[j+1:])
					p, _ := utf8.DecodeLastRuneInString(s[:j])
					if unicode.IsLetter(n) && unicode.IsLetter(p) {
						j += cs
						continue
					}
				}
				// predicate / bang suffix glued to a name: free? save!
				if (c == '?' || c == '!') && (j+1 >= len(s) || !isWordPart(rune(s[j+1])) && s[j+1] != '=' && s[j+1] != '.') {
					p, _ := utf8.DecodeLastRuneInString(s[:j])
					if unicode.IsLetter(p) {
						j += cs
						continue
					}
				}
				break
			}
			w := s[i:j]
			switch {
			case Keywords[w] || placeholder.MatchString(w):
				t.out = append(t.out, w)
				if w == "QUERY" {
					query = true
				}
			case prev == "BLOCK" && isUpper(w):
				t.out = append(t.out, w) // block kind: RESOURCE, SECTION, OBJECT ...
			case query && SQLKeywords[w]:
				t.out = append(t.out, w)
			default:
				t.name(w)
			}
			prev = w
			i = j
			continue
		}
		matched := false
		for _, op := range operators {
			if strings.HasPrefix(s[i:], op) {
				t.out = append(t.out, op)
				i += len(op)
				prev = op
				matched = true
				break
			}
		}
		if !matched {
			t.out = append(t.out, string(r))
			i += size
			prev = string(r)
		}
	}
}

func isUpper(w string) bool {
	for _, r := range w {
		if unicode.IsLower(r) {
			return false
		}
	}
	return true
}

// name emits the sub-word tokens of a real identifier.
func (t *tokenizer) name(w string) {
	var parts []string
	if t.o.NoSplit {
		parts = []string{t.norm(strings.Trim(w, "$@?!"))}
	} else {
		for _, p := range Subwords(w) {
			parts = append(parts, t.norm(p))
		}
	}
	if len(parts) == 0 {
		return
	}
	if t.o.IdentMarkers {
		t.out = append(t.out, IdentStart)
		t.out = append(t.out, parts...)
		t.out = append(t.out, IdentEnd)
		return
	}
	t.out = append(t.out, parts...)
}

func (t *tokenizer) norm(p string) string {
	if !t.o.KeepCase {
		p = strings.ToLower(p)
	}
	if !t.o.NoStem {
		p = Stem(p)
	}
	return p
}

func (t *tokenizer) stringLit(v string) {
	if !t.o.SplitLiterals {
		t.out = append(t.out, "STR")
		return
	}
	t.out = append(t.out, StrQuote)
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		for _, p := range Subwords(w) {
			t.out = append(t.out, t.norm(p))
		}
	}
	t.out = append(t.out, StrQuote)
}

// Subwords splits an identifier into its words:
//
//	loadUsers -> load Users, HTTPServerError -> HTTP Server Error,
//	db_exec -> db exec, load-users -> load users, utf8Decode -> utf 8 Decode
func Subwords(name string) []string {
	var out []string
	for _, chunk := range strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		rs := []rune(chunk)
		start := 0
		for i := 1; i < len(rs); i++ {
			prev, cur := rs[i-1], rs[i]
			split := false
			switch {
			case unicode.IsLower(prev) && unicode.IsUpper(cur):
				split = true // loadUsers
			case unicode.IsUpper(prev) && unicode.IsUpper(cur) && i+1 < len(rs) && unicode.IsLower(rs[i+1]):
				split = true // HTTPServer
			case unicode.IsDigit(prev) != unicode.IsDigit(cur):
				split = true // utf8Decode
			}
			if split {
				out = append(out, string(rs[start:i]))
				start = i
			}
		}
		out = append(out, string(rs[start:]))
	}
	return out
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

// Stem reduces a lower-case word to its stem with the Snowball stemmer of its
// script (English for Latin letters, Russian for Cyrillic). Numbers and words
// in other scripts are returned unchanged.
func Stem(w string) string {
	if w == "" {
		return w
	}
	if hasCyrillic(w) {
		return russian.Stem(w, false)
	}
	for _, r := range w {
		if r > unicode.MaxASCII || unicode.IsDigit(r) {
			return w
		}
	}
	lower := strings.ToLower(w)
	s := english.Stem(lower, false)
	if lower != w && strings.EqualFold(s, lower[:min(len(lower), len(s))]) {
		return w[:len(s)] // KeepCase: keep the original letters of the stem
	}
	return s
}
