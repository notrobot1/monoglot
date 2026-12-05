// Command monoglot prints the uniform pseudocode of source files.
//
//	go install github.com/notrobot1/monoglot/cmd/monoglot@latest
//	monoglot [-vars] [-funcs] [-calls] [-types] [-literals] [-numbered] [-lang NAME] FILE...
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/notrobot1/monoglot"
	"github.com/notrobot1/monoglot/core"
)

func main() {
	lang := flag.String("lang", "", "force a language instead of detecting it")
	vars := flag.Bool("vars", false, "keep variable names")
	funcs := flag.Bool("funcs", false, "keep declared function names")
	calls := flag.Bool("calls", false, "keep called function names")
	types := flag.Bool("types", false, "keep type / class names")
	all := flag.Bool("names", false, "keep all names (vars, funcs, calls, types)")
	lits := flag.Bool("literals", false, "keep literal values")
	num := flag.Bool("numbered", false, "numbered placeholders (VAR_1, VAR_2, ...)")
	tree := flag.Bool("tree", false, "print the raw syntax tree (tree-sitter languages)")
	list := flag.Bool("list", false, "list supported languages")
	toks := flag.Bool("tokens", false, "print the tokens of the pseudocode as a JSON array")
	flag.Parse()

	if *list {
		for _, l := range monoglot.Languages() {
			fmt.Println(l)
		}
		return
	}
	var opts []monoglot.Option
	if *vars {
		opts = append(opts, monoglot.WithVarNames())
	}
	if *funcs {
		opts = append(opts, monoglot.WithFuncNames())
	}
	if *calls {
		opts = append(opts, monoglot.WithCallNames())
	}
	if *types {
		opts = append(opts, monoglot.WithTypeNames())
	}
	if *all {
		opts = append(opts, monoglot.WithAllNames())
	}
	if *lits {
		opts = append(opts, monoglot.WithLiterals())
	}
	if *num {
		opts = append(opts, monoglot.WithNumbering())
	}
	files := flag.Args()
	if len(files) == 0 {
		files = []string{"-"}
	}
	code := 0
	for _, f := range files {
		var src []byte
		var err error
		if f == "-" {
			src, err = io.ReadAll(os.Stdin)
		} else {
			src, err = os.ReadFile(f)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
			continue
		}
		name := *lang
		if name == "" {
			l, ok := core.Detect(f, src)
			if !ok {
				fmt.Fprintf(os.Stderr, "%s: unknown language (use -lang)\n", f)
				code = 1
				continue
			}
			name = l.Name
		}
		if *tree {
			l, _ := core.Lookup(name)
			if t, ok := l.Parser.(interface{ Tree([]byte) (string, error) }); ok {
				s, err := t.Tree(src)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
				fmt.Print(s)
			} else {
				fmt.Fprintf(os.Stderr, "%s: no syntax tree dump for %s\n", f, name)
			}
			continue
		}
		out, err := monoglot.ConvertLang(name, src, opts...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", f, err)
			code = 1
			continue
		}
		if *toks {
			enc := json.NewEncoder(os.Stdout)
			enc.SetEscapeHTML(false)
			enc.Encode(monoglot.Tokenize(out))
			continue
		}
		if len(files) > 1 {
			fmt.Printf("// %s (%s)\n", f, name)
		}
		fmt.Print(out)
	}
	os.Exit(code)
}
