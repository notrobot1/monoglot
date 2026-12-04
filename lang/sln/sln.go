// Package sln registers the Visual Studio solution (.sln) front-end.
//
//	Project("{type}") = "Name", "Path.csproj", "{guid}"  -> BLOCK PROJECT name STR STR
//	GlobalSection(Name) = preSolution                     -> BLOCK SECTION STR
//	key = value                                           -> VAR_INIT key = STR
package sln

import (
	"regexp"
	"strings"

	"github.com/notrobot1/monoglot/core"
)

func init() {
	core.Register(core.Language{
		Name:       "sln",
		Aliases:    []string{"solution", "vssolution"},
		Extensions: []string{".sln"},
		Parser:     core.ParserFunc(Parse),
	})
}

var (
	projectRe = regexp.MustCompile(`^Project\("([^"]*)"\)\s*=\s*"([^"]*)"\s*,\s*"([^"]*)"\s*,\s*"([^"]*)"`)
	sectionRe = regexp.MustCompile(`^(\w+)Section\(([^)]*)\)\s*=\s*(\w+)`)
)

type frame struct {
	end  string
	body *[]core.Stmt
}

// Parse converts a solution file.
func Parse(src []byte) (*core.Module, error) {
	var root []core.Stmt
	stack := []frame{{body: &root}}
	add := func(s core.Stmt) {
		f := stack[len(stack)-1]
		*f.body = append(*f.body, s)
	}
	push := func(b *core.Block, end string) {
		add(b)
		stack = append(stack, frame{end: end, body: &b.Body})
	}
	for _, raw := range strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if len(stack) > 1 && strings.EqualFold(t, stack[len(stack)-1].end) {
			stack = stack[:len(stack)-1]
			continue
		}
		switch {
		case strings.HasPrefix(t, "Microsoft Visual Studio Solution File"):
			continue
		case projectRe.MatchString(t):
			m := projectRe.FindStringSubmatch(t)
			b := &core.Block{Kind: "PROJECT", Name: m[2], Labels: []core.Expr{core.Str(m[3]), core.Str(m[1])}}
			push(b, "EndProject")
		case sectionRe.MatchString(t):
			m := sectionRe.FindStringSubmatch(t)
			b := &core.Block{Kind: "SECTION", Labels: []core.Expr{core.Str(m[2]), core.Str(m[3])}}
			push(b, "End"+m[1]+"Section")
		case t == "Global":
			push(&core.Block{Kind: "GLOBAL"}, "EndGlobal")
		default:
			if i := strings.Index(t, "="); i > 0 {
				k := strings.TrimSpace(t[:i])
				v := strings.TrimSpace(t[i+1:])
				var val core.Expr = core.Str(v)
				if isNum(v) {
					val = core.Num(v)
				}
				add(&core.VarInit{Names: []string{k}, Value: val})
			}
		}
	}
	return &core.Module{Language: "sln", Body: root}, nil
}

func isNum(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}
