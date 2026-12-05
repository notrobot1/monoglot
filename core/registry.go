package core

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Parser turns source code into a Module.
type Parser interface {
	Parse(src []byte) (*Module, error)
}

// ParserFunc adapts a function to Parser.
type ParserFunc func(src []byte) (*Module, error)

// Parse implements Parser.
func (f ParserFunc) Parse(src []byte) (*Module, error) { return f(src) }

// Language describes a registered front-end.
type Language struct {
	// Name is the canonical id, e.g. "go", "python", "csharp".
	Name string
	// Aliases are other accepted ids ("golang", "py", "c#").
	Aliases []string
	// Extensions are matched case-insensitively and may contain several
	// dots (".blade.php"). The longest match wins.
	Extensions []string
	// Filenames are exact base names (e.g. "Dockerfile").
	Filenames []string
	// Shebangs are interpreter names recognised in a "#!" first line.
	Shebangs []string
	Parser   Parser
	// Refine may redirect a detected file to another language after looking
	// at its content (a C++ header with a .h extension). It returns the name
	// of the language to use, or "" to keep this one. Optional.
	Refine func(filename string, src []byte) string
}

var (
	mu    sync.RWMutex
	langs = map[string]*Language{}
	alias = map[string]string{}
)

// Register adds a language. Language packages call it from init().
func Register(l Language) {
	mu.Lock()
	defer mu.Unlock()
	lc := l
	key := strings.ToLower(l.Name)
	langs[key] = &lc
	alias[key] = key
	for _, a := range l.Aliases {
		alias[strings.ToLower(a)] = key
	}
}

// Lookup finds a language by name or alias.
func Lookup(name string) (*Language, bool) {
	mu.RLock()
	defer mu.RUnlock()
	k, ok := alias[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return nil, false
	}
	return langs[k], true
}

// Languages lists the canonical names of all registered languages.
func Languages() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(langs))
	for k := range langs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Detect guesses the language from a file name, and when that fails from a
// shebang line in src (src may be nil).
func Detect(filename string, src []byte) (*Language, bool) {
	mu.RLock()
	defer mu.RUnlock()
	base := filepath.Base(filename)
	lower := strings.ToLower(base)
	var best *Language
	bestLen := 0
	for _, l := range langs {
		for _, f := range l.Filenames {
			if strings.EqualFold(f, base) {
				return l, true
			}
		}
		for _, e := range l.Extensions {
			e = strings.ToLower(e)
			if strings.HasSuffix(lower, e) && len(e) > bestLen {
				best, bestLen = l, len(e)
			}
		}
	}
	if best != nil {
		if best.Refine != nil && src != nil {
			if alt := best.Refine(filename, src); alt != "" {
				if l, ok := langs[alias[strings.ToLower(alt)]]; ok {
					return l, true
				}
			}
		}
		return best, true
	}
	if bytes.HasPrefix(src, []byte("#!")) {
		first := string(src)
		if i := strings.IndexByte(first, '\n'); i >= 0 {
			first = first[:i]
		}
		fields := strings.Fields(strings.TrimPrefix(first, "#!"))
		for _, f := range fields {
			interp := filepath.Base(f)
			for _, l := range langs {
				for _, s := range l.Shebangs {
					if interp == s || strings.HasPrefix(interp, s) {
						return l, true
					}
				}
			}
		}
	}
	return nil, false
}

// ParseAs parses src with a named language.
func ParseAs(lang string, src []byte) (*Module, error) {
	l, ok := Lookup(lang)
	if !ok {
		return nil, fmt.Errorf("monoglot: unknown language %q", lang)
	}
	m, err := l.Parser.Parse(src)
	if m != nil && m.Language == "" {
		m.Language = l.Name
	}
	return m, err
}
