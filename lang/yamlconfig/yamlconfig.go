// Package yamlconfig registers the YAML front-end.
package yamlconfig

import (
	"strings"

	grammar "github.com/tree-sitter-grammars/tree-sitter-yaml/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/internal/cfg"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for yaml.
var Spec = &tsconv.Spec{
	Name:     "yaml",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt},
}

func init() {
	core.Register(core.Language{
		Name:       "yaml",
		Aliases:    []string{"yml"},
		Extensions: []string{".yaml", ".yml"},
		Parser:     Spec,
	})
}

func value(c *tsconv.Conv, n *tsconv.Node) cfg.Value {
	if n == nil {
		return cfg.Value{Scalar: core.Nil()}
	}
	switch n.Kind() {
	case "block_node", "flow_node", "plain_scalar", "document":
		var last *tsconv.Node
		for _, k := range c.Kids(n) {
			if k.Kind() == "tag" || k.Kind() == "anchor" {
				continue
			}
			last = k
		}
		if last == nil {
			return cfg.Value{Scalar: core.Nil()}
		}
		return value(c, last)
	case "block_mapping", "flow_mapping":
		v := cfg.Value{IsMap: true}
		for _, p := range c.KidsOf(n, "block_mapping_pair", "flow_pair") {
			v.Map = append(v.Map, cfg.KV{Key: key(c, c.F(p, "key")), Value: value(c, c.F(p, "value"))})
		}
		return v
	case "block_sequence", "flow_sequence":
		v := cfg.Value{IsList: true}
		for _, it := range c.Kids(n) {
			if it.Kind() == "block_sequence_item" {
				ks := c.Kids(it)
				if len(ks) > 0 {
					v.List = append(v.List, value(c, ks[0]))
				}
				continue
			}
			v.List = append(v.List, value(c, it))
		}
		return v
	case "integer_scalar", "float_scalar":
		return cfg.Value{Scalar: core.Num(c.Text(n))}
	case "boolean_scalar":
		return cfg.Value{Scalar: core.Bool(strings.ToLower(c.Text(n)))}
	case "null_scalar":
		return cfg.Value{Scalar: core.Nil()}
	case "alias":
		return cfg.Value{Scalar: core.Var(strings.TrimPrefix(c.Text(n), "*"))}
	}
	return cfg.Value{Scalar: core.Str(tsconv.Unquote(c.Text(n)))}
}

func key(c *tsconv.Conv, n *tsconv.Node) string {
	return strings.TrimSpace(tsconv.Unquote(c.Text(n)))
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "stream":
		var out []core.Stmt
		for _, d := range c.KidsOf(n, "document") {
			out = append(out, cfg.Stmts(value(c, d))...)
		}
		return out, true
	}
	return nil, false
}
