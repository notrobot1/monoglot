// Package julia registers the Julia front-end.
package julia

import (
	grammar "github.com/tree-sitter/tree-sitter-julia/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for julia.
var Spec = &tsconv.Spec{
	Name:     "julia",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr, Params: params},
	Dynamic:  true,
}

func init() {
	core.Register(core.Language{
		Name:       "julia",
		Aliases:    []string{"jl"},
		Extensions: []string{".jl"},
		Shebangs:   []string{"julia"},
		Parser:     Spec,
	})
}

func params(c *tsconv.Conv, n *tsconv.Node) ([]string, bool) {
	var out []string
	for _, p := range c.Kids(n) {
		switch p.Kind() {
		case "identifier":
			out = append(out, c.Text(p))
		case "typed_expression", "optional_parameter", "keyword_parameters", "slurp_parameter", "typed_parameter":
			if p.Kind() == "keyword_parameters" {
				ps, _ := params(c, p)
				out = append(out, ps...)
				continue
			}
			if id := c.Find(p, "identifier"); id != nil {
				out = append(out, c.Text(id))
			}
		}
	}
	return out, true
}

// signature returns name and parameter list of "f(a, b)::T where T".
func signature(c *tsconv.Conv, sig *tsconv.Node) (string, []string) {
	call := sig
	if sig != nil && sig.Kind() != "call_expression" {
		call = c.Find(sig, "call_expression")
	}
	if call == nil {
		return c.FirstIdentText(sig), nil
	}
	ks := c.Kids(call)
	if len(ks) == 0 {
		return "", nil
	}
	name := c.Text(ks[0])
	if fe := ks[0]; fe.Kind() == "field_expression" {
		name = c.Text(fe)
	}
	var ps []string
	if al := c.KidOf(call, "argument_list"); al != nil {
		ps, _ = params(c, al)
	}
	return name, ps
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "function_definition", "macro_definition":
		name, ps := signature(c, c.KidOf(n, "signature"))
		var body []core.Stmt
		if b := c.KidOf(n, "block"); b != nil {
			body = c.Body(b)
		}
		return []core.Stmt{&core.Func{Name: name, Params: ps, Body: body}}, true
	case "assignment":
		ks := c.Kids(n)
		if len(ks) >= 2 && (ks[0].Kind() == "call_expression" || (ks[0].Kind() == "typed_expression" && c.KidOf(ks[0], "call_expression") != nil)) {
			// short function form: f(x) = x + 1
			name, ps := signature(c, ks[0])
			return []core.Stmt{&core.Func{Name: name, Params: ps, Body: []core.Stmt{&core.Return{X: c.Expr(ks[len(ks)-1])}}}}, true
		}
		if len(ks) >= 2 {
			return []core.Stmt{core.AssignOp(c.Targets(ks[0]), "=", c.Expr(ks[len(ks)-1]))}, true
		}
	case "compound_assignment_expression":
		ks := c.Kids(n)
		if len(ks) >= 2 {
			return []core.Stmt{core.AssignOp([]core.Expr{c.Expr(ks[0])}, c.Op(n), c.Expr(ks[len(ks)-1]))}, true
		}
	case "struct_definition", "abstract_definition", "module_definition", "primitive_definition":
		cl := &core.Class{}
		if th := c.KidOf(n, "type_head"); th != nil {
			cl.Name = c.FirstIdentText(th)
			if id := c.KidOf(th, "identifier"); id != nil {
				cl.Name = c.Text(id)
			}
		} else if nm := c.F(n, "name"); nm != nil {
			cl.Name = c.Text(nm)
		} else {
			cl.Name = c.FirstIdentText(n)
		}
		if b := c.KidOf(n, "block"); b != nil {
			for _, m := range c.Kids(b) {
				switch m.Kind() {
				case "typed_expression":
					cl.Body = append(cl.Body, &core.Field{Name: c.FirstIdentText(m)})
				case "identifier":
					cl.Body = append(cl.Body, &core.Field{Name: c.Text(m)})
				default:
					cl.Body = append(cl.Body, c.Stmt(m)...)
				}
			}
		}
		if n.Kind() == "module_definition" {
			// modules: just their contents
			return cl.Body, true
		}
		return []core.Stmt{cl}, true
	case "for_statement":
		var out []core.Stmt
		body := c.LoopBody(n)
		bs := c.KidsOf(n, "for_binding")
		if len(bs) == 0 {
			return nil, false
		}
		// nested bindings: for i in a, j in b
		var loop core.Stmt
		for i := len(bs) - 1; i >= 0; i-- {
			ks := c.Kids(bs[i])
			if len(ks) < 2 {
				continue
			}
			f := &core.For{Vars: c.PatternNames(ks[0]), Iter: c.Expr(ks[len(ks)-1])}
			if loop == nil {
				f.Body = body
			} else {
				f.Body = []core.Stmt{loop}
			}
			loop = f
		}
		if loop != nil {
			out = append(out, loop)
		}
		return out, true
	case "using_statement", "import_statement", "export_statement":
		if n.Kind() == "export_statement" {
			return nil, true
		}
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			out = append(out, &core.Import{Name: c.Text(k)})
		}
		return out, true
	case "const_statement", "local_statement", "global_statement":
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			sts := c.Stmt(k)
			for _, s := range sts {
				if a, ok := s.(*core.Assign); ok && len(a.Targets) == 1 {
					out = append(out, &core.VarInit{Names: []string{core.IdentName(a.Targets[0])}, Value: a.Value})
					continue
				}
				out = append(out, s)
			}
			if k.Kind() == "identifier" {
				out = append(out, &core.VarInit{Names: []string{c.Text(k)}})
			}
		}
		return out, true
	}
	return nil, false
}

func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "field_expression":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Member{X: c.Expr(ks[0]), Field: c.Text(ks[1])}, true
		}
	case "call_expression", "broadcast_call_expression", "macrocall_expression":
		ks := c.Kids(n)
		if len(ks) == 0 {
			return nil, false
		}
		var args []core.Expr
		for _, al := range c.KidsOf(n, "argument_list", "macro_argument_list") {
			args = append(args, c.Args(al)...)
		}
		if n.Kind() == "macrocall_expression" {
			return &core.Call{Name: []string{c.Text(ks[0])}, Args: args}, true
		}
		return core.MakeCall(c.Callee(ks[0]), args), true
	case "argument_list", "macro_argument_list":
		return nil, false
	case "typed_expression":
		if ks := c.Kids(n); len(ks) > 0 {
			return c.Expr(ks[0]), true
		}
	case "string_literal", "command_literal", "prefixed_string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "vector_expression", "matrix_expression", "tuple_expression", "comprehension_expression":
		return &core.List{Items: c.Exprs(c.Kids(n))}, true
	case "pair_expression":
		ks := c.Kids(n)
		if len(ks) == 2 {
			return &core.Map{Pairs: []core.Pair{{K: c.Expr(ks[0]), V: c.Expr(ks[1])}}}, true
		}
	case "arrow_function_expression":
		ks := c.Kids(n)
		if len(ks) >= 2 {
			l := &core.Lambda{Params: c.PatternNames(ks[0]), Body: []core.Stmt{&core.Return{X: c.Expr(ks[len(ks)-1])}}}
			return l, true
		}
	}
	return nil, false
}
