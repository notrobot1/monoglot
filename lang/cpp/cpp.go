// Package cpp registers the C++ front-end.
package cpp

import (
	"strings"

	grammar "github.com/tree-sitter/tree-sitter-cpp/bindings/go"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/lang/c"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for C++.
var Spec = &tsconv.Spec{
	Name:     "cpp",
	Language: grammar.Language,
	Wrappers: append(tsconv.ClassWrappers("class", "void "+tsconv.SnippetFunc+"()"), tsconv.Wrapper{Prefix: "void " + tsconv.SnippetFunc + "() {\n", Suffix: "\n}\n"}),
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
	Prepare:  c.Prepare,
}

func init() {
	core.Register(core.Language{
		Name:       "cpp",
		Aliases:    []string{"c++", "cxx", "cc"},
		Extensions: []string{".cpp", ".cc", ".cxx", ".c++", ".hpp", ".hh", ".hxx", ".h++", ".ipp", ".tpp", ".ino", ".cu", ".cuh"},
		Parser:     Spec,
	})
}

func stmt(cv *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "template_declaration":
		var out []core.Stmt
		for _, k := range cv.Kids(n) {
			if k.Kind() == "template_parameter_list" {
				continue
			}
			out = append(out, cv.Stmt(k)...)
		}
		return out, true
	case "function_definition":
		f := cv.Func(n)
		// Foo::bar -> bar
		if i := strings.LastIndex(f.Name, "::"); i >= 0 {
			f.Name = f.Name[i+2:]
		}
		if d := cv.Find(n, "qualified_identifier", "destructor_name", "operator_name"); d != nil && (f.Name == "" || strings.Contains(cv.Text(d), f.Name)) {
			t := cv.Text(d)
			if i := strings.LastIndex(t, "::"); i >= 0 {
				t = t[i+2:]
			}
			f.Name = strings.TrimSpace(t)
		}
		return []core.Stmt{f}, true
	case "class_specifier", "struct_specifier", "union_specifier":
		if cv.F(n, "body") == nil {
			return nil, true
		}
		cl := cv.Class(n)
		cl.Name = tsconv.TypeName(cv.Text(cv.F(n, "name")))
		return []core.Stmt{cl}, true
	case "access_specifier", "using_declaration", "alias_declaration", "static_assert_declaration", "friend_declaration", "concept_definition":
		if n.Kind() == "using_declaration" && strings.Contains(cv.Text(n), "namespace") {
			return []core.Stmt{&core.Import{Name: strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(cv.Text(n), "using namespace")), ";")}}, true
		}
		return nil, true
	case "field_declaration":
		if d := cv.F(n, "declarator"); d != nil && d.Kind() == "function_declarator" {
			return nil, true // method prototype
		}
	case "linkage_specification":
		return cv.Body(cv.F(n, "body")), true
	case "for_range_loop":
		return []core.Stmt{&core.For{Vars: cv.PatternNames(cv.F(n, "declarator")), Iter: cv.Expr(cv.F(n, "right")), Body: cv.Body(cv.F(n, "body"))}}, true
	case "expression_statement":
		// std::cout << a << b;  ->  CALL cout(a, b)
		ks := cv.Kids(n)
		if len(ks) == 1 && ks[0].Kind() == "binary_expression" {
			if call := streamCall(cv, ks[0]); call != nil {
				return []core.Stmt{&core.ExprStmt{X: call}}, true
			}
		}
	case "delete_expression":
		return []core.Stmt{&core.ExprStmt{X: &core.Call{Name: []string{"delete"}, Args: []core.Expr{cv.ValueOfKids(n)}}}}, true
	}
	return c.Stmt(cv, n)
}

func expr(cv *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "qualified_identifier":
		parts := strings.Split(cv.Text(n), "::")
		var e core.Expr
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if i := strings.Index(p, "<"); i > 0 {
				p = p[:i]
			}
			if p == "" {
				continue
			}
			if e == nil {
				e = core.Var(p)
			} else {
				e = &core.Member{X: e, Field: p}
			}
		}
		if e == nil {
			return &core.Opaque{}, true
		}
		return e, true
	case "template_function", "template_type":
		return cv.Expr(cv.F(n, "name")), true
	case "lambda_expression":
		l := &core.Lambda{}
		if d := cv.F(n, "declarator"); d != nil {
			l.Params = cv.Params(cv.F(d, "parameters"))
		}
		l.Body = cv.Body(cv.F(n, "body"))
		return l, true
	case "new_expression":
		var args []core.Expr
		if a := cv.F(n, "arguments"); a != nil {
			args = cv.Exprs(cv.Kids(a))
		}
		return &core.Call{Name: []string{tsconv.TypeName(cv.Text(cv.F(n, "type")))}, Args: args, New: true}, true
	case "this":
		return &core.Self{}, true
	case "nullptr":
		return core.Nil(), true
	case "initializer_list":
		return &core.List{Items: cv.Exprs(cv.Kids(n))}, true
	}
	return c.Expr(cv, n)
}

// streamCall flattens "stream << a << b" / "stream >> a" chains.
func streamCall(cv *tsconv.Conv, n *tsconv.Node) *core.Call {
	var args []core.Expr
	cur := n
	op := ""
	for cur != nil && cur.Kind() == "binary_expression" {
		o := cv.Op(cur)
		if o != "<<" && o != ">>" {
			return nil
		}
		if op != "" && o != op {
			return nil
		}
		op = o
		r := cv.F(cur, "right")
		if t := cv.Text(r); !strings.HasSuffix(t, "endl") && !strings.HasSuffix(t, "flush") {
			args = append([]core.Expr{cv.Expr(r)}, args...)
		}
		cur = cv.F(cur, "left")
	}
	if cur == nil {
		return nil
	}
	name := cv.Text(cur)
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name = name[i+2:]
	}
	switch name {
	case "cout", "cerr", "clog", "cin", "wcout", "wcerr":
		return &core.Call{Name: []string{name}, Args: args}
	}
	return nil
}
