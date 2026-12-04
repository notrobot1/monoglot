package textparse

import "strings"

// Line is one logical source line.
type Line struct {
	Text   string // trimmed text without comments
	Indent int    // indentation width (tabs count as 4)
	No     int    // 1-based line number
}

// Lines splits src into logical lines. comment strips a trailing comment
// from a line (it receives the raw line and returns the code part).
// cont reports whether a line continues on the next one.
func Lines(src string, comment func(string) string, cont func(string) bool) []Line {
	raw := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []Line
	var acc string
	accIndent, accNo := 0, 0
	for i, r := range raw {
		code := r
		if comment != nil {
			code = comment(code)
		}
		ind := indentOf(code)
		t := strings.TrimSpace(code)
		if acc != "" {
			acc += " " + t
		} else {
			if t == "" {
				continue
			}
			acc, accIndent, accNo = t, ind, i+1
		}
		if cont != nil && cont(acc) {
			continue
		}
		out = append(out, Line{Text: acc, Indent: accIndent, No: accNo})
		acc = ""
	}
	if acc != "" {
		out = append(out, Line{Text: acc, Indent: accIndent, No: accNo})
	}
	return out
}

func indentOf(s string) int {
	n := 0
	for _, r := range s {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// StripComment cuts a line at the first comment marker found outside string
// literals. quotes lists the string delimiters.
func StripComment(line string, markers []string, quotes string) string {
	inStr := byte(0)
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inStr != 0 {
			if ch == '\\' && inStr != '"' {
				i++
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if strings.IndexByte(quotes, ch) >= 0 {
			inStr = ch
			continue
		}
		for _, m := range markers {
			if strings.HasPrefix(line[i:], m) {
				return line[:i]
			}
		}
	}
	return line
}

// SplitTop splits s at sep when it is outside brackets and strings.
func SplitTop(s string, sep byte, quotes string) []string {
	var out []string
	depth := 0
	inStr := byte(0)
	last := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr != 0 {
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		switch {
		case strings.IndexByte(quotes, ch) >= 0:
			inStr = ch
		case ch == '(' || ch == '[' || ch == '{':
			depth++
		case ch == ')' || ch == ']' || ch == '}':
			depth--
		case ch == sep && depth == 0:
			out = append(out, s[last:i])
			last = i + 1
		}
	}
	return append(out, s[last:])
}

// IndexTop returns the index of sub in s outside brackets and strings, or -1.
// When word is set, sub must be a whole word (case-insensitive).
func IndexTop(s, sub string, quotes string, word bool) int {
	depth := 0
	inStr := byte(0)
	ls, lsub := strings.ToLower(s), strings.ToLower(sub)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr != 0 {
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		switch {
		case strings.IndexByte(quotes, ch) >= 0:
			inStr = ch
			continue
		case ch == '(' || ch == '[' || ch == '{':
			depth++
			continue
		case ch == ')' || ch == ']' || ch == '}':
			depth--
			continue
		}
		if depth == 0 && strings.HasPrefix(ls[i:], lsub) {
			if word {
				if i > 0 && isWord(rune(s[i-1])) {
					continue
				}
				if j := i + len(sub); j < len(s) && isWord(rune(s[j])) {
					continue
				}
			}
			return i
		}
	}
	return -1
}

// Balanced returns the index just after the bracket that closes the one at
// s[open] ('(' '[' or '{'), skipping strings; -1 if unbalanced.
func Balanced(s string, open int, quotes string) int {
	o := s[open]
	c := map[byte]byte{'(': ')', '[': ']', '{': '}'}[o]
	depth := 0
	inStr := byte(0)
	for i := open; i < len(s); i++ {
		ch := s[i]
		if inStr != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if strings.IndexByte(quotes, ch) >= 0 {
			inStr = ch
			continue
		}
		if ch == o {
			depth++
		} else if ch == c {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
