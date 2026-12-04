// Package pascalforms registers the Delphi / Lazarus form file front-end
// (.dfm, .lfm, .fmx in text form).
//
//	object Name: TType ... end   -> BLOCK OBJECT name TYPE_NAME ... END
//	Prop = value                 -> VAR_INIT prop = value
//	OnClick = Handler            -> VAR_INIT prop = FUNC_NAME
package pascalforms

import (
	"strings"

	"github.com/notrobot1/monoglot/core"
)

func init() {
	core.Register(core.Language{
		Name:       "pascalforms",
		Aliases:    []string{"dfm", "lfm", "delphi-form", "pascal_forms"},
		Extensions: []string{".dfm", ".lfm", ".fmx", ".xfm"},
		Parser:     core.ParserFunc(Parse),
	})
}

type parser struct {
	lines []string
	i     int
}

// Parse converts a text form file.
func Parse(src []byte) (*core.Module, error) {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	p := &parser{lines: lines}
	return &core.Module{Language: "pascalforms", Body: p.body()}, nil
}

func isObjectLine(t string) (kind string, ok bool) {
	low := strings.ToLower(t)
	for _, k := range []string{"object ", "inherited ", "inline "} {
		if strings.HasPrefix(low, k) {
			return strings.ToUpper(strings.TrimSpace(k)), true
		}
	}
	return "", false
}

func (p *parser) body() []core.Stmt {
	var out []core.Stmt
	for p.i < len(p.lines) {
		t := p.lines[p.i]
		if strings.EqualFold(t, "end") || strings.HasPrefix(strings.ToLower(t), "end>") || strings.HasPrefix(t, ">") {
			return out
		}
		p.i++
		if kind, ok := isObjectLine(t); ok {
			rest := strings.TrimSpace(t[len(kind):])
			name, typ := rest, ""
			if i := strings.Index(rest, ":"); i >= 0 {
				name, typ = strings.TrimSpace(rest[:i]), strings.TrimSpace(rest[i+1:])
			}
			if i := strings.Index(typ, "["); i >= 0 {
				typ = strings.TrimSpace(typ[:i])
			}
			b := &core.Block{Kind: "OBJECT", Name: name}
			if typ != "" {
				b.Labels = []core.Expr{&core.Ident{Name: typ, Role: core.RoleType}}
			}
			b.Body = p.body()
			if p.i < len(p.lines) {
				p.i++ // end
			}
			out = append(out, b)
			continue
		}
		if i := strings.Index(t, "="); i > 0 {
			key := strings.TrimSpace(t[:i])
			val := strings.TrimSpace(t[i+1:])
			out = append(out, &core.VarInit{Names: []string{key}, Value: p.value(key, val)})
		}
	}
	return out
}

// value converts a property value; multi-line values ((...), {...}, <...>)
// consume the following lines.
func (p *parser) value(key, v string) core.Expr {
	switch {
	case v == "":
		return core.Nil()
	case strings.HasPrefix(v, "'") || strings.HasPrefix(v, "#"):
		s := v
		for strings.HasSuffix(s, "+") && p.i < len(p.lines) {
			s = strings.TrimSuffix(s, "+") + p.lines[p.i]
			p.i++
		}
		return core.Str(strings.Trim(s, "'"))
	case v == "(":
		var items []core.Expr
		for p.i < len(p.lines) {
			t := p.lines[p.i]
			p.i++
			done := strings.HasSuffix(t, ")")
			t = strings.TrimSuffix(t, ")")
			if t != "" {
				items = append(items, p.value("", t))
			}
			if done {
				break
			}
		}
		return &core.List{Items: items}
	case v == "{" || strings.HasPrefix(v, "{"):
		for !strings.HasSuffix(v, "}") && p.i < len(p.lines) {
			v = p.lines[p.i]
			p.i++
		}
		return core.Str("binary")
	case v == "<":
		var items []core.Expr
		for p.i < len(p.lines) {
			t := p.lines[p.i]
			p.i++
			if strings.HasPrefix(t, ">") || strings.HasSuffix(t, ">") && strings.EqualFold(strings.TrimSuffix(t, ">"), "end") {
				break
			}
			if strings.EqualFold(t, "item") {
				var props []core.Pair
				for p.i < len(p.lines) {
					it := p.lines[p.i]
					p.i++
					if strings.EqualFold(it, "end") {
						break
					}
					if strings.EqualFold(it, "end>") {
						items = append(items, &core.Map{Pairs: props})
						return &core.List{Items: items}
					}
					if j := strings.Index(it, "="); j > 0 {
						k := strings.TrimSpace(it[:j])
						props = append(props, core.Pair{K: core.Var(k), V: p.value(k, strings.TrimSpace(it[j+1:]))})
					}
				}
				items = append(items, &core.Map{Pairs: props})
			}
		}
		return &core.List{Items: items}
	case strings.HasPrefix(v, "["):
		var items []core.Expr
		for _, s := range strings.Split(strings.Trim(v, "[]"), ",") {
			if s = strings.TrimSpace(s); s != "" {
				items = append(items, core.Var(s))
			}
		}
		return &core.List{Items: items}
	case strings.EqualFold(v, "true") || strings.EqualFold(v, "false"):
		return core.Bool(strings.ToLower(v))
	case v[0] == '-' || v[0] >= '0' && v[0] <= '9' || v[0] == '$':
		return core.Num(v)
	}
	if strings.HasPrefix(strings.ToLower(key), "on") {
		return &core.Ident{Name: v, Role: core.RoleFunc}
	}
	return core.Var(v)
}
