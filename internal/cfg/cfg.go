// Package cfg maps configuration data (JSON, YAML, ...) onto the IR in one
// shared way:
//
//	key: scalar        -> VAR_INIT key = value
//	key: [scalars]     -> VAR_INIT key = [a, b]
//	key: {map}         -> BLOCK key ... END
//	key: [maps]        -> BLOCK LIST key / BLOCK ITEM ... END / END
package cfg

import "github.com/notrobot1/monoglot/core"

// Value is a configuration value.
type Value struct {
	Scalar core.Expr
	Map    []KV
	List   []Value
	IsMap  bool
	IsList bool
}

// KV is one key/value pair of a map.
type KV struct {
	Key   string
	Value Value
}

func (v Value) simple() bool {
	if v.IsMap {
		return false
	}
	if v.IsList {
		for _, it := range v.List {
			if !it.simple() {
				return false
			}
		}
	}
	return true
}

// Expr converts a simple value (scalar or list of scalars) to an expression.
func (v Value) Expr() core.Expr {
	if v.IsList {
		l := &core.List{}
		for _, it := range v.List {
			l.Items = append(l.Items, it.Expr())
		}
		return l
	}
	if v.IsMap {
		m := &core.Map{}
		for _, kv := range v.Map {
			m.Pairs = append(m.Pairs, core.Pair{K: core.Var(kv.Key), V: kv.Value.Expr()})
		}
		return m
	}
	if v.Scalar == nil {
		return core.Nil()
	}
	return v.Scalar
}

// Stmts converts a document root.
func Stmts(v Value) []core.Stmt {
	switch {
	case v.IsMap:
		var out []core.Stmt
		for _, kv := range v.Map {
			out = append(out, Pair(kv.Key, kv.Value)...)
		}
		return out
	case v.IsList:
		return items(v.List)
	case v.Scalar != nil:
		return []core.Stmt{&core.ExprStmt{X: v.Scalar}}
	}
	return nil
}

func items(list []Value) []core.Stmt {
	var out []core.Stmt
	for _, it := range list {
		if it.simple() {
			out = append(out, &core.Keyword{Word: "ITEM", X: it.Expr()})
			continue
		}
		out = append(out, &core.Block{Kind: "ITEM", Body: Stmts(it)})
	}
	return out
}

// Pair converts one key/value pair.
func Pair(key string, v Value) []core.Stmt {
	switch {
	case v.simple():
		return []core.Stmt{&core.VarInit{Names: []string{key}, Value: v.Expr()}}
	case v.IsMap:
		return []core.Stmt{&core.Block{Name: key, Body: Stmts(v)}}
	default:
		return []core.Stmt{&core.Block{Kind: "LIST", Name: key, Body: items(v.List)}}
	}
}
