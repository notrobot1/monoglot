// Package jsonconfig registers the JSON front-end.
package jsonconfig

import (
	grammar "github.com/tree-sitter/tree-sitter-json/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/internal/cfg"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for json.
var Spec = &tsconv.Spec{
	Name:     "json",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt},
}

func init() {
	core.Register(core.Language{
		Name:       "json",
		Aliases:    []string{"jsonc", "json5"},
		Extensions: []string{".json", ".jsonc", ".json5", ".geojson"},
		Filenames:  []string{".babelrc", ".eslintrc"},
		Parser:     Spec,
	})
}

func value(c *tsconv.Conv, n *tsconv.Node) cfg.Value {
	if n == nil {
		return cfg.Value{}
	}
	switch n.Kind() {
	case "object":
		v := cfg.Value{IsMap: true}
		for _, p := range c.KidsOf(n, "pair") {
			v.Map = append(v.Map, cfg.KV{Key: tsconv.Unquote(c.Text(c.F(p, "key"))), Value: value(c, c.F(p, "value"))})
		}
		return v
	case "array":
		v := cfg.Value{IsList: true}
		for _, k := range c.Kids(n) {
			v.List = append(v.List, value(c, k))
		}
		return v
	case "string":
		return cfg.Value{Scalar: core.Str(tsconv.Unquote(c.Text(n)))}
	case "number":
		return cfg.Value{Scalar: core.Num(c.Text(n))}
	case "true", "false":
		return cfg.Value{Scalar: core.Bool(n.Kind())}
	case "null":
		return cfg.Value{Scalar: core.Nil()}
	}
	return cfg.Value{Scalar: core.Str(c.Text(n))}
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	if n.Kind() == "document" {
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, cfg.Stmts(value(c, k))...)
		}
		return out, true
	}
	return nil, false
}
