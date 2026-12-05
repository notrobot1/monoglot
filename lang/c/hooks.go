package c

import (
	"regexp"

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// annotationMacros are calling-convention / parameter-direction macros
// (EDK2, Win32, GCC) that look like identifiers and confuse the grammar.
// They are replaced by spaces before parsing, keeping byte offsets.
var annotationMacros = regexp.MustCompile(`\b(IN|OUT|OPTIONAL|EFIAPI|EFIAPI_CALLBACK|WINAPI|APIENTRY|CALLBACK|STDCALL|CDECL|__cdecl|__stdcall|__fastcall|__declspec\([^)]*\)|__attribute__\(\([^)]*\)\)|_In_|_Out_|_Inout_|_In_opt_|_Out_opt_|__in|__out|__inout|ASMLINKAGE|GLOBAL_REMOVE_IF_UNREFERENCED)\b`)

// Prepare blanks annotation macros.
func Prepare(src []byte) []byte {
	return annotationMacros.ReplaceAllFunc(src, func(m []byte) []byte {
		out := make([]byte, len(m))
		for i := range out {
			out[i] = ' '
		}
		return out
	})
}

// Stmt holds the statement hooks shared by C and C++.
func Stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "type_definition":
		// typedef struct {...} NAME;  -> CLASS NAME
		t := c.F(n, "type")
		if t != nil && (t.Kind() == "struct_specifier" || t.Kind() == "union_specifier" || t.Kind() == "class_specifier") && c.F(t, "body") != nil {
			cl := c.Class(t)
			if d := c.F(n, "declarator"); d != nil {
				cl.Name = c.DeclName(d)
			}
			return []core.Stmt{cl}, true
		}
		if t != nil && t.Kind() == "enum_specifier" && c.F(t, "body") != nil {
			cl := c.Class(t)
			if d := c.F(n, "declarator"); d != nil {
				cl.Name = c.DeclName(d)
			}
			return []core.Stmt{cl}, true
		}
		return nil, true
	case "struct_specifier", "union_specifier", "enum_specifier":
		if c.F(n, "body") == nil {
			return nil, true
		}
	case "preproc_def", "preproc_function_def", "preproc_call", "type_definition_list", "linkage_specification_empty":
		return nil, true
	case "preproc_ifdef", "preproc_if", "preproc_else", "preproc_elif", "preproc_elifdef":
		// keep the code of every branch
		var out []core.Stmt
		for _, k := range c.Kids(n) {
			switch {
			case k.Id() == idOf(c.F(n, "name")), k.Id() == idOf(c.F(n, "condition")):
				continue
			}
			out = append(out, c.Stmt(k)...)
		}
		return out, true
	case "declaration":
		// function prototypes: int f(int a);  -> nothing
		if d := c.F(n, "declarator"); d != nil && isProto(c, d) {
			return nil, true
		}
	}
	return nil, false
}

func idOf(n *tsconv.Node) uintptr {
	if n == nil {
		return 0
	}
	return n.Id()
}

func isProto(c *tsconv.Conv, d *tsconv.Node) bool {
	for d != nil {
		switch d.Kind() {
		case "function_declarator":
			return true
		case "pointer_declarator", "attributed_declarator", "parenthesized_declarator":
			d = c.F(d, "declarator")
			if d == nil {
				return false
			}
		default:
			return false
		}
	}
	return false
}

// Expr holds the expression hooks shared by C and C++.
func Expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool) {
	switch n.Kind() {
	case "sizeof_expression", "alignof_expression", "offsetof_expression":
		v := c.F(n, "value", "type")
		var arg core.Expr
		if v != nil {
			arg = c.Expr(v)
		}
		return &core.Call{Name: []string{"sizeof"}, Args: []core.Expr{arg}}, true
	case "pointer_expression":
		// *p / &p: the value itself
		return c.Expr(c.F(n, "argument")), true
	case "type_descriptor":
		return &core.Ident{Name: c.Text(n), Role: core.RoleType}, true
	case "concatenated_string", "string_literal", "char_literal", "raw_string_literal":
		return core.Str(tsconv.Unquote(c.Text(n))), true
	case "compound_literal_expression":
		return c.Expr(c.F(n, "value")), true
	case "comma_expression":
		return &core.List{Items: []core.Expr{c.Expr(c.F(n, "left")), c.Expr(c.F(n, "right"))}}, true
	}
	return nil, false
}
