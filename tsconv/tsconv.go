// Package tsconv converts tree-sitter syntax trees into the core IR.
//
// Most tree-sitter grammars follow the same naming conventions (kinds such as
// if_statement / call_expression, fields such as name, parameters, body,
// condition, left, right). The Conv type implements those conventions once;
// every language package supplies a Spec with hooks that override only the
// constructs that differ in its grammar.
package tsconv

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/notrobot1/monoglot/core"
)

// Node is a tree-sitter node.
type Node = ts.Node

// Hooks let a language override the generic conversion. Each hook returns
// handled=false to fall back to the generic rules.
type Hooks struct {
	Stmt   func(c *Conv, n *Node) ([]core.Stmt, bool)
	Expr   func(c *Conv, n *Node) (core.Expr, bool)
	Params func(c *Conv, n *Node) ([]string, bool)
}

// Spec describes one tree-sitter based language.
type Spec struct {
	Name     string
	Language func() unsafe.Pointer
	Hooks
	// Ops maps language specific operator spellings before core.NormOp.
	Ops map[string]string
	// Self lists receiver names that are dropped from member chains
	// (default: this, self, me, base, super).
	Self []string
	// Skip lists node kinds ignored entirely.
	Skip []string
	// Prepare may rewrite the source before parsing (it must keep it valid
	// for the grammar). Optional.
	Prepare func(src []byte) []byte
	// Dynamic turns the first assignment to a name in each scope into a
	// VarInit (languages without declarations).
	Dynamic bool
	// Post may rewrite the converted module. Optional.
	Post func(m *core.Module)
	// Wrappers are tried, in order, when the source does not parse cleanly
	// (a method or a few statements cut out of a file). Each is a prefix and
	// suffix put around the source; the wrapper class SnippetClass and
	// wrapper function SnippetFunc are removed from the result again.
	Wrappers []Wrapper

	once sync.Once
	lang *ts.Language
	skip map[string]bool
	self map[string]bool
}

func (s *Spec) init() {
	s.once.Do(func() {
		s.lang = ts.NewLanguage(s.Language())
		s.skip = map[string]bool{}
		for _, k := range s.Skip {
			s.skip[k] = true
		}
		s.self = map[string]bool{}
		names := s.Self
		if names == nil {
			names = []string{"this", "self", "me", "base", "super", "$this", "Me", "MyBase", "MyClass", "src"}
		}
		for _, k := range names {
			s.self[k] = true
		}
	})
}

// Wrapper is a prefix / suffix pair used to make a code snippet parseable.
type Wrapper struct{ Prefix, Suffix string }

// Names of the synthetic wrappers; they never appear in the output.
const (
	SnippetClass = "__MonoglotSnippet"
	SnippetFunc  = "__MonoglotBody"
)

// ClassWrappers returns the usual wrappers for brace languages: the snippet
// as class members, then as statements of a method.
func ClassWrappers(classKw, method string) []Wrapper {
	return []Wrapper{
		{Prefix: classKw + " " + SnippetClass + " {\n", Suffix: "\n}\n"},
		{Prefix: classKw + " " + SnippetClass + " {\n" + method + " {\n", Suffix: "\n}\n}\n"},
	}
}

func errorCount(n *Node) int {
	if !n.HasError() {
		return 0
	}
	c := 0
	if n.IsError() || n.IsMissing() {
		c++
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		c += errorCount(n.Child(i))
	}
	return c
}

// Parse implements core.Parser.
func (s *Spec) Parse(src []byte) (m *core.Module, err error) {
	s.init()
	orig := src
	if s.Prepare != nil {
		src = s.Prepare(src)
	}
	p := ts.NewParser()
	defer p.Close()
	if err := p.SetLanguage(s.lang); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name, err)
	}
	tree := p.Parse(src, nil)
	if tree == nil {
		return nil, fmt.Errorf("%s: parse failed", s.Name)
	}
	wrapped := false
	if errs := errorCount(tree.RootNode()); errs > 0 && len(s.Wrappers) > 0 {
		for _, w := range s.Wrappers {
			alt := append(append([]byte(w.Prefix), orig...), w.Suffix...)
			if s.Prepare != nil {
				alt = s.Prepare(alt)
			}
			t2 := p.Parse(alt, nil)
			if t2 == nil {
				continue
			}
			// accept a wrapper only when it makes the snippet parse cleanly:
			// a whole file with a few broken macros must stay as it is
			if errorCount(t2.RootNode()) == 0 {
				tree.Close()
				tree, src, wrapped = t2, alt, true
				break
			}
			t2.Close()
		}
	}
	defer tree.Close()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s: conversion panic: %v", s.Name, r)
		}
	}()
	c := &Conv{Spec: s, Src: src}
	root := tree.RootNode()
	m = &core.Module{Language: s.Name, Body: c.Body(root)}
	if wrapped {
		m.Body = Unwrap(m.Body)
	}
	m.Body = core.SimplifySwitch(core.LowerIteration(m.Body))
	if s.Dynamic {
		core.PromoteAssignments(m.Body)
	}
	if s.Post != nil {
		s.Post(m)
	}
	return m, nil
}

// Unwrap removes the synthetic snippet class / function, keeping their body.
func Unwrap(body []core.Stmt) []core.Stmt {
	var out []core.Stmt
	for _, st := range body {
		switch x := st.(type) {
		case *core.Class:
			if x.Name == SnippetClass {
				out = append(out, Unwrap(x.Body)...)
				continue
			}
		case *core.Func:
			if x.Name == SnippetFunc {
				out = append(out, x.Body...)
				continue
			}
		case *core.Block:
			if x.Name == SnippetClass {
				out = append(out, Unwrap(x.Body)...)
				continue
			}
		}
		out = append(out, st)
	}
	return out
}

// Tree returns the S-expression of the syntax tree (debugging aid).
func (s *Spec) Tree(src []byte) (string, error) {
	s.init()
	if s.Prepare != nil {
		src = s.Prepare(src)
	}
	p := ts.NewParser()
	defer p.Close()
	if err := p.SetLanguage(s.lang); err != nil {
		return "", err
	}
	tree := p.Parse(src, nil)
	defer tree.Close()
	return Pretty(tree.RootNode(), src), nil
}

// Pretty prints a node as an indented tree with field names and leaf text.
func Pretty(n *Node, src []byte) string {
	var sb strings.Builder
	var walk func(n *Node, field string, d int)
	walk = func(n *Node, field string, d int) {
		sb.WriteString(strings.Repeat("  ", d))
		if field != "" {
			sb.WriteString(field + ": ")
		}
		if n.IsNamed() {
			sb.WriteString(n.Kind())
		} else {
			sb.WriteString(fmt.Sprintf("%q", n.Kind()))
		}
		if n.ChildCount() == 0 && n.IsNamed() {
			t := n.Utf8Text(src)
			if len(t) > 40 {
				t = t[:40] + "…"
			}
			sb.WriteString(fmt.Sprintf(" %q", t))
		}
		sb.WriteByte('\n')
		for i := uint(0); i < n.ChildCount(); i++ {
			ch := n.Child(i)
			walk(ch, n.FieldNameForChild(uint32(i)), d+1)
		}
	}
	walk(n, "", 0)
	return sb.String()
}

// Conv holds the state of one conversion.
type Conv struct {
	Spec  *Spec
	Src   []byte
	depth int
	// Data is free for language hooks.
	Data map[string]any
}

// ------------------------------------------------------------------ helpers

// Text returns the source text of n.
func (c *Conv) Text(n *Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(c.Src)
}

// F returns the child for a field name (nil-safe, tries several names).
func (c *Conv) F(n *Node, fields ...string) *Node {
	if n == nil {
		return nil
	}
	for _, f := range fields {
		if ch := n.ChildByFieldName(f); ch != nil {
			return ch
		}
	}
	return nil
}

// FAll returns all children for a field.
func (c *Conv) FAll(n *Node, field string) []*Node {
	if n == nil {
		return nil
	}
	var out []*Node
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.FieldNameForChild(uint32(i)) == field {
			out = append(out, n.Child(i))
		}
	}
	return out
}

// IsComment reports whether a node is a comment or other trivia.
func (c *Conv) IsComment(n *Node) bool {
	k := n.Kind()
	return strings.Contains(k, "comment") || k == "line_continuation" || k == "pod" || k == "shebang" || k == "hash_bang_line"
}

// Kids returns the named, non-comment children of n.
func (c *Conv) Kids(n *Node) []*Node {
	if n == nil {
		return nil
	}
	out := make([]*Node, 0, n.NamedChildCount())
	for i := uint(0); i < n.NamedChildCount(); i++ {
		ch := n.NamedChild(i)
		if ch == nil || c.IsComment(ch) || c.Spec.skip[ch.Kind()] {
			continue
		}
		out = append(out, ch)
	}
	return out
}

// All returns every child, named or not, except comments.
func (c *Conv) All(n *Node) []*Node {
	if n == nil {
		return nil
	}
	out := make([]*Node, 0, n.ChildCount())
	for i := uint(0); i < n.ChildCount(); i++ {
		ch := n.Child(i)
		if ch == nil || (ch.IsNamed() && c.IsComment(ch)) {
			continue
		}
		out = append(out, ch)
	}
	return out
}

// KidOf returns the first named child whose kind matches one of kinds
// (exact match, or substring match when a kind starts with '~').
func (c *Conv) KidOf(n *Node, kinds ...string) *Node {
	for _, ch := range c.Kids(n) {
		if KindIs(ch.Kind(), kinds...) {
			return ch
		}
	}
	return nil
}

// KidsOf returns all named children matching kinds (see KidOf).
func (c *Conv) KidsOf(n *Node, kinds ...string) []*Node {
	var out []*Node
	for _, ch := range c.Kids(n) {
		if KindIs(ch.Kind(), kinds...) {
			out = append(out, ch)
		}
	}
	return out
}

// Find returns the first named descendant (breadth first) matching kinds.
func (c *Conv) Find(n *Node, kinds ...string) *Node {
	if n == nil {
		return nil
	}
	q := []*Node{n}
	for len(q) > 0 {
		x := q[0]
		q = q[1:]
		for _, ch := range c.Kids(x) {
			if KindIs(ch.Kind(), kinds...) {
				return ch
			}
			q = append(q, ch)
		}
	}
	return nil
}

// KindIs matches k against patterns: exact names, "~sub" for substring,
// "^pre" for prefix and "$suf" for suffix.
func KindIs(k string, pats ...string) bool {
	for _, p := range pats {
		switch {
		case strings.HasPrefix(p, "~"):
			if strings.Contains(k, p[1:]) {
				return true
			}
		case strings.HasPrefix(p, "^"):
			if strings.HasPrefix(k, p[1:]) {
				return true
			}
		case strings.HasPrefix(p, "$"):
			if strings.HasSuffix(k, p[1:]) {
				return true
			}
		default:
			if k == p {
				return true
			}
		}
	}
	return false
}

// Find2 returns the variable_declaration children of a declaration statement.
func (c *Conv) Find2(n *Node) []*Node {
	var out []*Node
	for _, ch := range c.Kids(n) {
		if ch.Kind() == "variable_declaration" {
			out = append(out, ch)
		} else if ch.Kind() == "variable_declaration_tuple" {
			out = append(out, c.KidsOf(ch, "variable_declaration")...)
		}
	}
	return out
}

// Find2Stmts returns the statement-like descendants of n (breadth first,
// not descending into the statements found).
func (c *Conv) Find2Stmts(n *Node) []*Node {
	var out []*Node
	for _, ch := range c.Kids(n) {
		if strings.Contains(ch.Kind(), "statement") {
			out = append(out, ch)
			continue
		}
		out = append(out, c.Find2Stmts(ch)...)
	}
	return out
}

// Find2Params returns the names of parameter-like children (class
// parameters of a primary constructor, ...).
func (c *Conv) Find2Params(n *Node) []string {
	var out []string
	var walk func(x *Node)
	walk = func(x *Node) {
		for _, ch := range c.Kids(x) {
			if KindIs(ch.Kind(), "~parameter") && !KindIs(ch.Kind(), "~parameters", "~type_parameter") {
				if nm := c.F(ch, "name"); nm != nil {
					out = append(out, c.Text(nm))
				} else if id := c.FirstIdentText(ch); id != "" {
					out = append(out, id)
				}
				continue
			}
			walk(ch)
		}
	}
	walk(n)
	return out
}

// FindAllKind returns every descendant of kind (not descending into matches).
func (c *Conv) FindAllKind(n *Node, kinds ...string) []*Node {
	if n == nil {
		return nil
	}
	var out []*Node
	for _, ch := range c.Kids(n) {
		if KindIs(ch.Kind(), kinds...) {
			out = append(out, ch)
			continue
		}
		out = append(out, c.FindAllKind(ch, kinds...)...)
	}
	return out
}

// HasToken reports whether n has a direct anonymous child with this text.
func (c *Conv) HasToken(n *Node, tok string) bool {
	for _, ch := range c.All(n) {
		if !ch.IsNamed() && strings.EqualFold(ch.Kind(), tok) {
			return true
		}
	}
	return false
}

// Op returns the operator of a binary/unary/assignment node: the "operator"
// field, or the first anonymous child that is not punctuation.
func (c *Conv) Op(n *Node) string {
	if o := c.F(n, "operator", "op"); o != nil {
		return c.Text(o)
	}
	for _, ch := range c.All(n) {
		if ch.IsNamed() {
			if KindIs(ch.Kind(), "~operator", "^op_", "$_op", "binop", "unop") {
				return c.Text(ch)
			}
			continue
		}
		t := ch.Kind()
		if t == "(" || t == ")" || t == "," || t == ";" {
			continue
		}
		return t
	}
	return ""
}

// NormOp normalises an operator, applying Spec.Ops first.
func (c *Conv) NormOp(op string) string {
	if c.Spec.Ops != nil {
		if v, ok := c.Spec.Ops[op]; ok {
			return v
		}
		if v, ok := c.Spec.Ops[strings.ToLower(op)]; ok {
			return v
		}
	}
	return core.NormOp(op)
}

// IsSelf reports whether a name is a receiver keyword.
func (c *Conv) IsSelf(name string) bool { return c.Spec.self[name] }

// Unquote strips string delimiters.
func Unquote(s string) string {
	s = strings.TrimSpace(s)
	for _, pre := range []string{`"""`, `'''`, "@\"", "$\"", "r#\"", "r\"", "b\"", "f\"", "u8\""} {
		if strings.HasPrefix(s, pre) && len(s) > len(pre) {
			s = s[len(pre):]
			s = strings.TrimSuffix(strings.TrimSuffix(s, `"#`), pre[len(pre)-1:])
			s = strings.TrimSuffix(s, strings.Repeat(pre[len(pre)-1:], len(pre)-1))
			return s
		}
	}
	if len(s) >= 2 {
		f, l := s[0], s[len(s)-1]
		if (f == '"' || f == '\'' || f == '`') && f == l {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// ------------------------------------------------------------ classification

var identKinds = []string{
	"identifier", "$identifier", "name", "variable_name", "simple_identifier", "word",
	"symbol", "variable", "var", "field_identifier", "property_identifier",
	"shorthand_property_identifier", "shorthand_property_identifier_pattern", "sym_lit", "simple_name", "bareword",
	"identifier_name", "constant", "alias", "global_variable",
	"instance_variable", "class_variable", "simple_variable_name", "special_variable_name",
	"variable_reference", "type_identifier", "namespace_identifier",
}

// IsIdent reports whether a kind is an identifier-like leaf.
func IsIdent(k string) bool { return KindIs(k, identKinds...) && !strings.Contains(k, "string") }

func isBlockKind(k string) bool {
	switch k {
	case "block", "compound_statement", "statement_block", "statements", "statement_list",
		"source_file", "program", "module", "translation_unit", "declaration_list",
		"class_body", "field_declaration_list", "body", "block_statement", "suite",
		"compilation_unit", "source", "document", "stream", "chunk", "file", "unit",
		"code_block", "do_block", "braced_block", "body_statement", "then", "else_body",
		"interface_body", "enum_body", "struct_body", "contract_body", "trait_body",
		"class_definition_body", "enum_member_declaration_list", "script_block",
		"script_block_body", "block_body", "_block", "namespace_body", "statement_block_body":
		return true
	}
	return strings.HasSuffix(k, "_body") || strings.HasSuffix(k, "_block") && !strings.Contains(k, "comment") && !strings.Contains(k, "string")
}

var funcSuffixes = []string{"_declaration", "_definition", "_item", "_statement", "_def", "_decl", "_specifier"}

func hasAnySuffix(k string, sufs []string) bool {
	for _, s := range sufs {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}

func isFuncKind(k string) bool {
	switch k {
	case "function", "method", "subroutine", "procedure", "func", "function_signature_item":
		return false // usually types or keywords; languages map them explicitly
	}
	if strings.Contains(k, "call") || strings.Contains(k, "type") || strings.Contains(k, "pointer") || strings.Contains(k, "signature") || strings.Contains(k, "prototype") {
		return false
	}
	return KindIs(k, "~function", "~method", "~constructor", "~destructor", "~procedure", "~subroutine", "~operator_declaration", "~accessor_declaration", "~modifier_definition", "~fallback_receive") &&
		hasAnySuffix(k, funcSuffixes)
}

func isClassKind(k string) bool {
	if strings.Contains(k, "expression") || strings.Contains(k, "type_") || strings.Contains(k, "_type") || strings.Contains(k, "import") || strings.Contains(k, "pattern") {
		return false
	}
	return KindIs(k, "~class", "~struct", "~interface", "~trait", "~enum", "^impl", "~contract", "~record", "~protocol", "~object_declaration", "~union", "~library_declaration", "~module_declaration", "~module_definition", "~category_interface", "~implementation") &&
		hasAnySuffix(k, append(funcSuffixes, "_interface", "_implementation"))
}

func isNamespaceKind(k string) bool {
	return KindIs(k, "~namespace", "package_clause", "package_declaration", "file_scoped_namespace_declaration")
}

func isImportKind(k string) bool {
	return KindIs(k, "~import", "use_declaration", "using_directive", "extern_crate_declaration", "using_declaration", "require_statement", "include_statement", "preproc_include", "use_statement")
}

func isVarDeclKind(k string) bool {
	if strings.Contains(k, "type") || strings.Contains(k, "function") || strings.Contains(k, "method") {
		return false
	}
	if KindIs(k, "short_var_declaration", "var_declaration", "const_declaration", "let_declaration",
		"lexical_declaration", "variable_declaration", "local_declaration_statement",
		"local_variable_declaration", "variable_declaration_statement", "const_item", "static_item",
		"field_declaration", "property_declaration", "variable_definition", "variable_statement",
		"local_variable_declaration_statement", "state_variable_declaration", "constant_declaration",
		"event_field_declaration", "initialized_variable_definition", "let_statement",
		"var_statement", "const_statement", "local_statement", "val_definition", "var_definition",
		"declaration", "field_definition", "variable_declarator_list") {
		return true
	}
	return false
}

func isIfKind(k string) bool {
	return KindIs(k, "if_statement", "if_expression", "if_let_expression", "if", "if_stmt", "conditional_statement", "if_clause_statement")
}

// --------------------------------------------------------------- statements

// Body converts a node whose children are statements (a block). nil-safe.
func (c *Conv) Body(n *Node) []core.Stmt {
	if n == nil {
		return nil
	}
	if c.Spec.Hooks.Stmt != nil && isBlockKind(n.Kind()) {
		if st, ok := c.Spec.Hooks.Stmt(c, n); ok {
			return st
		}
	}
	if !isBlockKind(n.Kind()) && n.Kind() != "ERROR" {
		// a single statement used as body, or a block-like node with an
		// unusual kind: try it as a statement first
		if st := c.Stmt(n); st != nil {
			return st
		}
	}
	var out []core.Stmt
	for _, ch := range c.Kids(n) {
		out = append(out, c.Stmt(ch)...)
	}
	return out
}

// BodyOf converts the children of n starting at index from.
func (c *Conv) BodyOf(nodes []*Node) []core.Stmt {
	var out []core.Stmt
	for _, ch := range nodes {
		out = append(out, c.Stmt(ch)...)
	}
	return out
}

// Stmt converts one node into statements.
func (c *Conv) Stmt(n *Node) (out []core.Stmt) {
	if n == nil || c.IsComment(n) || c.Spec.skip[n.Kind()] {
		return nil
	}
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > 1500 {
		return nil
	}
	if c.Spec.Hooks.Stmt != nil {
		if st, ok := c.Spec.Hooks.Stmt(c, n); ok {
			return st
		}
	}
	return c.GenericStmt(n)
}

// GenericStmt applies the shared conventions (callable from hooks).
func (c *Conv) GenericStmt(n *Node) []core.Stmt {
	k := n.Kind()
	switch {
	case k == "ERROR":
		return c.BodyOf(c.Kids(n))
	case isBlockKind(k):
		return c.BodyOf(c.Kids(n))
	case k == "statement" || k == "simple_statement" || k == "_statement" || k == "global_statement":
		return c.BodyOf(c.Kids(n))
	case k == "expression_statement" || k == "expr_stmt" || k == "expression_stmt" || k == "pipeline":
		var out []core.Stmt
		for _, ch := range c.Kids(n) {
			out = append(out, c.ExprAsStmt(ch)...)
		}
		return out
	case isFuncKind(k):
		return []core.Stmt{c.Func(n)}
	case isClassKind(k):
		return []core.Stmt{c.Class(n)}
	case isNamespaceKind(k):
		if b := c.F(n, "body"); b != nil {
			return c.Body(b)
		}
		var out []core.Stmt
		for _, ch := range c.Kids(n) {
			if !IsIdent(ch.Kind()) && !KindIs(ch.Kind(), "~name", "~identifier", "package_identifier") {
				out = append(out, c.Stmt(ch)...)
			}
		}
		return out
	case isImportKind(k):
		return c.Import(n)
	case isIfKind(k):
		return []core.Stmt{c.If(n)}
	case KindIs(k, "while_statement", "while_expression", "while_loop", "while", "while_stmt", "until_statement"):
		cond := c.Expr(c.F(n, "condition", "cond"))
		if k == "until_statement" {
			cond = &core.Unary{Op: "NOT", X: cond}
		}
		return []core.Stmt{&core.While{Cond: cond, Body: c.LoopBody(n)}}
	case KindIs(k, "do_statement", "do_while_statement", "do_while", "repeat_statement"):
		return []core.Stmt{&core.While{Cond: c.Expr(c.F(n, "condition", "cond")), Body: c.LoopBody(n), Do: true}}
	case KindIs(k, "loop_expression", "loop_statement", "infinite_loop"):
		return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: c.LoopBody(n)}}
	case KindIs(k, "for_statement", "for_expression", "for_in_statement", "foreach_statement", "for_each_statement", "enhanced_for_statement", "for_of_statement", "for_range_loop", "for_in_clause", "for", "range_statement", "for_each_in_statement", "foreach_loop"):
		return c.For(n)
	case KindIs(k, "return_statement", "return_expression", "return", "return_stmt"):
		return []core.Stmt{&core.Return{X: c.ValueOfKids(n)}}
	case KindIs(k, "break_statement", "break_expression", "break", "exit_statement"):
		return []core.Stmt{&core.Break{}}
	case KindIs(k, "continue_statement", "continue_expression", "continue", "next_statement", "cycle_statement"):
		return []core.Stmt{&core.Continue{}}
	case KindIs(k, "throw_statement", "throw_expression", "raise_statement", "throw", "revert_statement", "panic_statement"):
		return []core.Stmt{&core.Throw{X: c.ValueOfKids(n)}}
	case KindIs(k, "try_statement", "try_expression", "try_catch_statement", "try_block", "try"):
		return []core.Stmt{c.Try(n)}
	case KindIs(k, "switch_statement", "switch_expression", "match_statement", "match_expression", "expression_switch_statement", "type_switch_statement", "select_statement", "case_statement", "when_expression", "switch_block_statement"):
		return []core.Stmt{c.Switch(n)}
	case KindIs(k, "defer_statement"):
		return []core.Stmt{&core.Keyword{Word: "DEFER", X: c.ValueOfKids(n)}}
	case KindIs(k, "go_statement", "spawn_statement"):
		return []core.Stmt{&core.Keyword{Word: "SPAWN", X: c.ValueOfKids(n)}}
	case KindIs(k, "yield_statement", "yield_expression", "yield"):
		return []core.Stmt{&core.Keyword{Word: "YIELD", X: c.ValueOfKids(n)}}
	case KindIs(k, "assert_statement", "assert"):
		return []core.Stmt{&core.Keyword{Word: "ASSERT", X: c.ValueOfKids(n)}}
	case KindIs(k, "goto_statement"):
		return []core.Stmt{&core.Keyword{Word: "GOTO"}}
	case KindIs(k, "labeled_statement", "label_statement"):
		var out []core.Stmt
		for _, ch := range c.Kids(n) {
			if IsIdent(ch.Kind()) || KindIs(ch.Kind(), "label", "label_name", "statement_identifier") {
				continue
			}
			out = append(out, c.Stmt(ch)...)
		}
		return out
	case KindIs(k, "pass_statement", "empty_statement", "nop", "fallthrough_statement", "preproc_def", "preproc_call", "attribute_item", "attribute_list", "inner_attribute_item", "decorator", "annotation", "marker_annotation", "package_clause", "line_comment", "block_comment", "pragma_directive", "global_attribute", "extern_alias_directive", "using_statement_alias"):
		return nil
	case KindIs(k, "with_statement", "using_statement", "lock_statement", "unsafe_block", "checked_statement", "fixed_statement", "synchronized_statement", "async_block", "const_block"):
		return c.With(n)
	case KindIs(k, "inc_statement", "dec_statement", "update_expression", "postfix_expression", "prefix_expression", "postfix_unary_expression", "prefix_unary_expression") && (strings.Contains(c.Text(n), "++") || strings.Contains(c.Text(n), "--")):
		return c.ExprAsStmt(n)
	case isVarDeclKind(k):
		return c.VarDecl(n)
	case KindIs(k, "~assignment", "~assign", "inc_statement", "dec_statement", "update_expression", "augmented_assignment", "compound_assignment_expr"):
		return c.ExprAsStmt(n)
	case KindIs(k, "~call", "~invocation", "~_expression", "~application", "command", "macro_invocation", "identifier"):
		return c.ExprAsStmt(n)
	}
	// unknown wrapper: descend
	var out []core.Stmt
	for _, ch := range c.Kids(n) {
		out = append(out, c.Stmt(ch)...)
	}
	return out
}

// TailBody converts a sequence of nodes whose last value is the result of
// the enclosing function (Elixir, Erlang, Lisp, Rust blocks, ...).
func (c *Conv) TailBody(nodes []*Node) []core.Stmt {
	if len(nodes) == 0 {
		return nil
	}
	out := c.BodyOf(nodes[:len(nodes)-1])
	last := nodes[len(nodes)-1]
	sts := c.Stmt(last)
	if len(sts) == 0 {
		e := c.Expr(last)
		if e != nil && !isOpaque(e) {
			return append(out, &core.Return{X: e})
		}
		return out
	}
	return append(out, core.Tailify(sts)...)
}

// LoopBody returns the body of a loop node.
func (c *Conv) LoopBody(n *Node) []core.Stmt {
	if b := c.F(n, "body", "block", "consequence"); b != nil {
		return c.Body(b)
	}
	for _, ch := range c.Kids(n) {
		if isBlockKind(ch.Kind()) {
			return c.Body(ch)
		}
	}
	return nil
}

// ExprAsStmt converts an expression used as a statement: assignments become
// Assign, ++/-- become Assign, calls stay calls, bare names are dropped.
func (c *Conv) ExprAsStmt(n *Node) []core.Stmt {
	if n == nil {
		return nil
	}
	k := n.Kind()
	if c.Spec.Hooks.Stmt != nil && k != "expression_statement" {
		// give the hook a chance for statement-level forms inside wrappers
		if st, ok := c.Spec.Hooks.Stmt(c, n); ok {
			return st
		}
	}
	switch {
	case isBlockKind(k):
		return c.Body(n)
	case KindIs(k, "parenthesized_expression") && len(c.Kids(n)) == 1:
		return c.ExprAsStmt(c.Kids(n)[0])
	case KindIs(k, "~assignment", "~assign", "compound_assignment_expr") && !KindIs(k, "~pattern"):
		return []core.Stmt{c.Assign(n)}
	case KindIs(k, "inc_statement", "dec_statement", "update_expression", "postfix_expression", "prefix_expression", "postfix_unary_expression", "prefix_unary_expression", "unary_expression", "postfix_increment_expression", "prefix_increment_expression"):
		t := c.Text(n)
		if strings.Contains(t, "++") || strings.Contains(t, "--") {
			op := "++"
			if strings.Contains(t, "--") {
				op = "--"
			}
			target := c.Expr(c.F(n, "argument", "operand", "expression"))
			if target == nil || isOpaque(target) {
				if ks := c.Kids(n); len(ks) > 0 {
					target = c.Expr(ks[0])
				}
			}
			return []core.Stmt{core.IncDec(target, op)}
		}
	case isFuncKind(k) || isClassKind(k) || isIfKind(k) || isStmtLike(k):
		return c.GenericStmt(n)
	}
	e := c.Expr(n)
	return ExprStmt(e)
}

// ExprStmt wraps an expression as a statement, dropping no-op expressions.
func ExprStmt(e core.Expr) []core.Stmt {
	switch x := e.(type) {
	case nil, *core.Ident, *core.Lit, *core.Self, *core.Member:
		return nil
	case *core.Opaque:
		return nil
	case *core.Binary:
		if x.Op == ":=" {
			return []core.Stmt{&core.Assign{Targets: []core.Expr{x.L}, Value: x.R}}
		}
	case *core.Lambda:
		return nil
	}
	return []core.Stmt{&core.ExprStmt{X: e}}
}

func isStmtLike(k string) bool {
	return KindIs(k, "while_expression", "while_statement", "for_expression", "for_statement", "loop_expression",
		"match_expression", "switch_expression", "return_expression", "break_expression", "continue_expression",
		"throw_expression", "try_expression", "unsafe_block", "block", "if_expression", "if_let_expression",
		"const_block", "async_block", "raise_statement", "do_statement", "foreach_statement")
}

func isOpaque(e core.Expr) bool { _, ok := e.(*core.Opaque); return ok }

// ValueOfKids converts the named children of n into one expression (nil if
// none, List if several).
func (c *Conv) ValueOfKids(n *Node) core.Expr {
	if v := c.F(n, "value", "argument", "expression", "result"); v != nil {
		return c.Expr(v)
	}
	ks := c.Kids(n)
	var es []core.Expr
	for _, k := range ks {
		if KindIs(k.Kind(), "label", "statement_identifier") {
			continue
		}
		es = append(es, c.Expr(k))
	}
	switch len(es) {
	case 0:
		return nil
	case 1:
		return es[0]
	}
	return &core.List{Items: es}
}

// Func converts a function-like node.
func (c *Conv) Func(n *Node) *core.Func {
	f := &core.Func{Name: c.DeclName(c.F(n, "name", "declarator", "function", "method"))}
	if f.Name == "" {
		f.Name = c.FirstIdentText(n)
	}
	params := c.F(n, "parameters", "params", "parameter_list", "formal_parameters", "arguments")
	if params == nil {
		params = c.KidOf(n, "~parameter_list", "~parameters", "formal_parameter_list", "parameter_clause")
	}
	if params == nil {
		// C-like: parameters live inside a function_declarator
		if d := c.Find(n, "function_declarator", "method_declarator"); d != nil {
			params = c.F(d, "parameters")
			if f.Name == "" || f.Name == c.Text(d) {
				f.Name = c.DeclName(c.F(d, "declarator", "name"))
			}
		}
	}
	f.Params = c.Params(params)
	body := c.F(n, "body", "block")
	if body == nil {
		body = c.KidOf(n, "block", "compound_statement", "statement_block", "function_body", "method_body", "constructor_body", "body", "suite", "~_body")
	}
	if body != nil {
		if isBlockKind(body.Kind()) || body.Kind() == "ERROR" {
			f.Body = c.Body(body)
		} else if b := c.Stmt(body); len(b) > 0 && !isExprStmtOnly(b) {
			f.Body = b
		} else {
			// expression-bodied function
			f.Body = []core.Stmt{&core.Return{X: c.Expr(body)}}
		}
	}
	return f
}

func isExprStmtOnly(b []core.Stmt) bool {
	if len(b) != 1 {
		return false
	}
	_, ok := b[0].(*core.ExprStmt)
	return ok
}

// Class converts a class-like node.
func (c *Conv) Class(n *Node) *core.Class {
	cl := &core.Class{Name: c.DeclName(c.F(n, "name", "type", "trait"))}
	if cl.Name == "" {
		cl.Name = c.FirstIdentText(n)
	}
	body := c.F(n, "body", "members")
	if body == nil {
		body = c.KidOf(n, "~_body", "declaration_list", "field_declaration_list", "class_body", "enum_variant_list", "~member_declaration_list", "block")
	}
	if body != nil {
		cl.Body = c.ClassBody(body)
	}
	return cl
}

// ClassBody converts the members of a class body. Plain field declarations
// become Field entries.
func (c *Conv) ClassBody(n *Node) []core.Stmt {
	var out []core.Stmt
	for _, ch := range c.Kids(n) {
		k := ch.Kind()
		if KindIs(k, "enum_variant", "enum_member_declaration", "enum_constant", "enumerator", "enum_entry", "enum_value", "enum_case") {
			if name := c.DeclName(c.F(ch, "name")); name != "" {
				out = append(out, &core.Field{Name: name})
			} else {
				out = append(out, &core.Field{Name: c.FirstIdentText(ch)})
			}
			continue
		}
		sts := c.Stmt(ch)
		for _, s := range sts {
			if v, ok := s.(*core.VarInit); ok && v.Value == nil {
				for _, nm := range v.Names {
					out = append(out, &core.Field{Name: nm})
				}
				continue
			}
			out = append(out, s)
		}
	}
	return out
}

// Import converts an import-like node into Import statements.
func (c *Conv) Import(n *Node) []core.Stmt {
	if src := c.F(n, "source"); src != nil && KindIs(n.Kind(), "import_statement", "import_declaration", "export_statement") {
		return []core.Stmt{&core.Import{Name: Unquote(c.Text(src))}}
	}
	var names []string
	var visit func(x *Node)
	visit = func(x *Node) {
		ks := c.Kids(x)
		if len(ks) == 0 {
			names = append(names, Unquote(c.Text(x)))
			return
		}
		k := x.Kind()
		if KindIs(k, "~list", "~specs", "import_from_statement", "~import", "~use", "~using", "use_list", "~tree", "~declaration", "~directive", "~include") {
			if mod := c.F(x, "module_name", "source", "path"); mod != nil && KindIs(k, "import_from_statement") {
				names = append(names, Unquote(c.Text(mod)))
				return
			}
			for _, ch := range ks {
				if KindIs(ch.Kind(), "~alias", "package_identifier", "blank_identifier", "dot") && len(ks) > 1 {
					continue
				}
				visit(ch)
			}
			return
		}
		if p := c.F(x, "path", "name", "module_name", "argument", "source"); p != nil && KindIs(x.Kind(), "~spec", "~clause") {
			names = append(names, Unquote(c.Text(p)))
			return
		}
		names = append(names, Unquote(c.Text(x)))
	}
	visit(n)
	var out []core.Stmt
	for _, nm := range names {
		nm = strings.TrimSpace(strings.Trim(nm, "<>;"))
		if nm == "" {
			continue
		}
		out = append(out, &core.Import{Name: nm})
	}
	return out
}

// If converts if/elif/else chains.
func (c *Conv) If(n *Node) core.Stmt {
	res := &core.If{}
	cond := c.F(n, "condition", "cond", "test")
	cons := c.F(n, "consequence", "body", "then", "block")
	if cons == nil {
		// first block-like child after the condition
		for _, ch := range c.Kids(n) {
			if (cond == nil || ch.StartByte() > cond.StartByte()) && (isBlockKind(ch.Kind()) || KindIs(ch.Kind(), "~statement")) && !KindIs(ch.Kind(), "~else", "~elif", "~elsif") {
				cons = ch
				break
			}
		}
	}
	if cond == nil {
		if ks := c.Kids(n); len(ks) > 0 && ks[0] != cons {
			cond = ks[0]
		}
	}
	res.Branches = append(res.Branches, core.Branch{Cond: c.Cond(cond), Body: c.Body(cons)})
	alts := c.FAll(n, "alternative")
	if len(alts) == 0 {
		for _, ch := range c.Kids(n) {
			if KindIs(ch.Kind(), "~else", "~elif", "~elsif", "~elseif") {
				alts = append(alts, ch)
			}
		}
	}
	for _, a := range alts {
		c.addAlt(res, a)
	}
	return res
}

func (c *Conv) addAlt(res *core.If, a *Node) {
	k := a.Kind()
	switch {
	case KindIs(k, "~elif", "~elsif", "~elseif", "~else_if"):
		cond := c.F(a, "condition", "cond")
		body := c.F(a, "consequence", "body", "block")
		if cond == nil || body == nil {
			ks := c.Kids(a)
			if len(ks) > 0 && cond == nil {
				cond = ks[0]
			}
			if len(ks) > 1 && body == nil {
				res.Branches = append(res.Branches, core.Branch{Cond: c.Cond(cond), Body: c.BodyOf(ks[1:])})
				return
			}
		}
		res.Branches = append(res.Branches, core.Branch{Cond: c.Cond(cond), Body: c.Body(body)})
	case isIfKind(k):
		c.mergeIf(res, a)
	case strings.Contains(k, "else"):
		inner := c.F(a, "body", "consequence", "block")
		if inner == nil {
			ks := c.Kids(a)
			if len(ks) == 1 {
				inner = ks[0]
			} else {
				res.Else = c.BodyOf(ks)
				return
			}
		}
		if isIfKind(inner.Kind()) {
			c.mergeIf(res, inner)
			return
		}
		res.Else = c.Body(inner)
	default:
		res.Else = c.Body(a)
	}
}

func (c *Conv) mergeIf(res *core.If, n *Node) {
	sub := c.Stmt(n)
	if len(sub) == 1 {
		if si, ok := sub[0].(*core.If); ok {
			res.Branches = append(res.Branches, si.Branches...)
			res.Else = si.Else
			return
		}
	}
	res.Else = sub
}

// Cond converts a condition (unwrapping parentheses and condition wrappers).
func (c *Conv) Cond(n *Node) core.Expr {
	if n == nil {
		return nil
	}
	if KindIs(n.Kind(), "condition", "condition_clause", "parenthesized_expression", "paren_expr", "let_condition") {
		if v := c.F(n, "value", "condition"); v != nil {
			return c.Expr(v)
		}
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Cond(ks[0])
		}
		if len(ks) > 1 {
			return c.Expr(ks[len(ks)-1])
		}
	}
	return c.Expr(n)
}

// For converts for / foreach loops. C-style loops are lowered to
// VarInit + While with the update at the end of the body.
func (c *Conv) For(n *Node) []core.Stmt {
	clause := c.KidOf(n, "for_clause", "for_loop_parts", "range_clause", "for_range_clause")
	src := n
	if clause != nil {
		src = clause
	}
	init := c.F(src, "initializer", "init", "initialization", "initial")
	cond := c.F(src, "condition")
	upd := c.F(src, "update", "increment", "updates")
	left := c.F(src, "left", "pattern", "variable", "name", "iterator", "value_variable")
	right := c.F(src, "right", "value", "iterable", "collection", "range", "sequence", "expression")
	body := c.LoopBody(n)
	if clause != nil && clause.Kind() == "range_clause" {
		return []core.Stmt{&core.For{Vars: c.PatternNames(left), Iter: c.Expr(right), Body: body}}
	}
	if init != nil || upd != nil || (cond != nil && left == nil) {
		var out []core.Stmt
		if init != nil {
			out = append(out, c.Stmt(init)...)
			if len(out) == 0 {
				out = append(out, c.ExprAsStmt(init)...)
			}
		}
		if upd != nil {
			body = append(body, c.ExprAsStmt(upd)...)
			if ups := c.FAll(src, "update"); len(ups) > 1 {
				for _, more := range ups[1:] {
					body = append(body, c.ExprAsStmt(more)...)
				}
			}
		}
		var ce core.Expr = core.Bool("true")
		if cond != nil {
			ce = c.Cond(cond)
		}
		return append(out, &core.While{Cond: ce, Body: body})
	}
	if left == nil && right == nil {
		// generic shape: first child(ren) are targets, last non-block is iterable
		ks := c.Kids(n)
		var rest []*Node
		for _, k := range ks {
			if !isBlockKind(k.Kind()) {
				rest = append(rest, k)
			}
		}
		if len(rest) >= 2 {
			left, right = rest[0], rest[len(rest)-1]
		} else if len(rest) == 1 {
			return []core.Stmt{&core.While{Cond: c.Cond(rest[0]), Body: body}}
		} else {
			return []core.Stmt{&core.While{Cond: core.Bool("true"), Body: body}}
		}
	}
	return []core.Stmt{&core.For{Vars: c.PatternNames(left), Iter: c.Expr(right), Body: body}}
}

// Try converts try/catch/finally.
func (c *Conv) Try(n *Node) core.Stmt {
	t := &core.Try{}
	body := c.F(n, "body", "block")
	for _, ch := range c.Kids(n) {
		k := ch.Kind()
		switch {
		case KindIs(k, "~catch", "~except", "~rescue", "~handler"):
			cb := c.F(ch, "body", "block")
			var stmts []core.Stmt
			if cb == nil {
				for _, x := range c.Kids(ch) {
					if isBlockKind(x.Kind()) {
						cb = x
					}
				}
			}
			stmts = c.Body(cb)
			v := ""
			if decl := c.KidOf(ch, "catch_declaration", "catch_formal_parameter", "catch_parameter", "formal_parameter", "as_pattern", "catch_clause_parameter"); decl != nil {
				v = c.DeclName(c.F(decl, "name", "alias"))
				if v == "" {
					ids := c.KidsOf(decl, identKinds...)
					if len(ids) > 0 {
						v = c.Text(ids[len(ids)-1])
					}
				}
			} else if nm := c.F(ch, "name", "alias", "parameter"); nm != nil {
				v = c.DeclName(nm)
			}
			t.Catches = append(t.Catches, core.Catch{Var: v, Body: stmts})
		case KindIs(k, "~finally", "~ensure"):
			t.HasFinally = true
			fb := c.F(ch, "body", "block")
			if fb == nil {
				t.Finally = c.BodyOf(c.Kids(ch))
			} else {
				t.Finally = c.Body(fb)
			}
		case body == nil && isBlockKind(k):
			body = ch
		}
	}
	t.Body = c.Body(body)
	return t
}

// Switch converts switch/match/case.
func (c *Conv) Switch(n *Node) core.Stmt {
	s := &core.Switch{Subject: c.Cond(c.F(n, "value", "condition", "subject", "expression", "scrutinee"))}
	body := c.F(n, "body", "cases")
	container := n
	if body != nil {
		container = body
	}
	for _, ch := range c.Kids(container) {
		k := ch.Kind()
		if !KindIs(k, "~case", "~arm", "~clause", "~section", "~when", "~default", "~branch", "~alternative", "~rule", "~statement_group") {
			if s.Subject == nil && ch != body {
				s.Subject = c.Cond(ch)
			}
			continue
		}
		isDef := strings.Contains(k, "default") || strings.HasPrefix(strings.TrimSpace(c.Text(ch)), "default") || strings.HasPrefix(strings.TrimSpace(c.Text(ch)), "else")
		vals := c.FAll(ch, "value")
		if len(vals) == 0 {
			vals = c.FAll(ch, "pattern")
		}
		if len(vals) == 0 {
			if v := c.F(ch, "label", "values", "patterns"); v != nil {
				vals = []*Node{v}
			}
		}
		var stmts []core.Stmt
		if b := c.F(ch, "body", "consequence", "value_body", "block"); b != nil && !containsNode(vals, b) {
			stmts = c.Body(b)
		} else {
			var rest []*Node
			for _, x := range c.Kids(ch) {
				if containsNode(vals, x) || KindIs(x.Kind(), "~label", "~pattern", "switch_label", "case_switch_label", "default_switch_label") {
					if len(vals) == 0 && !strings.Contains(x.Kind(), "default") && !strings.HasPrefix(strings.TrimSpace(c.Text(x)), "default") {
						vals = append(vals, x)
					}
					continue
				}
				rest = append(rest, x)
			}
			stmts = c.BodyOf(rest)
		}
		var exprs []core.Expr
		for _, v := range vals {
			if strings.Contains(v.Kind(), "default") || c.Text(v) == "_" {
				isDef = true
				continue
			}
			if KindIs(v.Kind(), "~label", "expression_list", "~case_list") && len(c.Kids(v)) > 0 {
				for _, x := range c.Kids(v) {
					exprs = append(exprs, c.Expr(x))
				}
				continue
			}
			exprs = append(exprs, c.Expr(v))
		}
		if isDef && len(exprs) == 0 {
			s.HasDef = true
			s.Default = stmts
			continue
		}
		s.Cases = append(s.Cases, core.Case{Values: exprs, Body: stmts})
	}
	return s
}

func containsNode(list []*Node, n *Node) bool {
	for _, x := range list {
		if x.Id() == n.Id() {
			return true
		}
	}
	return false
}

// With converts with/using/lock blocks: resources become VarInit, then body.
func (c *Conv) With(n *Node) []core.Stmt {
	var out []core.Stmt
	var body *Node
	for _, ch := range c.Kids(n) {
		k := ch.Kind()
		switch {
		case body == nil && (isBlockKind(k) || ch.Id() == idOf(c.F(n, "body"))):
			body = ch
		case KindIs(k, "with_clause", "with_item"):
			for _, it := range append([]*Node{ch}, c.KidsOf(ch, "with_item")...) {
				if it.Kind() != "with_item" {
					continue
				}
				v := c.F(it, "value")
				if v != nil && v.Kind() == "as_pattern" {
					ks := c.Kids(v)
					if len(ks) >= 2 {
						out = append(out, &core.VarInit{Names: c.PatternNames(ks[len(ks)-1]), Value: c.Expr(ks[0])})
						continue
					}
				}
				out = append(out, c.ExprAsStmt(v)...)
			}
		default:
			out = append(out, c.Stmt(ch)...)
		}
	}
	return append(out, c.Body(body)...)
}

func idOf(n *Node) uintptr {
	if n == nil {
		return 0
	}
	return n.Id()
}

// Assign converts an assignment node.
func (c *Conv) Assign(n *Node) core.Stmt {
	left := c.F(n, "left", "target", "lhs", "variable", "name")
	right := c.F(n, "right", "value", "rhs", "expression")
	if left == nil || right == nil {
		ks := c.Kids(n)
		if len(ks) >= 2 {
			if left == nil {
				left = ks[0]
			}
			if right == nil {
				right = ks[len(ks)-1]
			}
		}
	}
	op := c.Op(n)
	targets := c.Targets(left)
	val := c.Values(right)
	return core.AssignOp(targets, op, val)
}

// Targets converts the left side of an assignment.
func (c *Conv) Targets(n *Node) []core.Expr {
	if n == nil {
		return nil
	}
	if KindIs(n.Kind(), "expression_list", "pattern_list", "tuple_pattern", "tuple", "left_hand_side", "list_pattern", "tuple_expression", "assignment_target_list", "lvalue_list") {
		var out []core.Expr
		for _, k := range c.Kids(n) {
			out = append(out, c.Expr(k))
		}
		return out
	}
	return []core.Expr{c.Expr(n)}
}

// Values converts the right side of an assignment / initialiser.
func (c *Conv) Values(n *Node) core.Expr {
	if n == nil {
		return nil
	}
	if KindIs(n.Kind(), "expression_list", "right_hand_side") {
		ks := c.Kids(n)
		if len(ks) == 1 {
			return c.Expr(ks[0])
		}
		var items []core.Expr
		for _, k := range ks {
			items = append(items, c.Expr(k))
		}
		return &core.List{Items: items}
	}
	return c.Expr(n)
}

// VarDecl converts variable declarations.
func (c *Conv) VarDecl(n *Node) []core.Stmt {
	// direct name/value fields (Go short_var_declaration, Rust let)
	left := c.F(n, "left", "pattern")
	right := c.F(n, "right", "value")
	if left != nil {
		return []core.Stmt{&core.VarInit{Names: c.PatternNames(left), Value: c.Values(right)}}
	}
	decls := c.declarators(n)
	if len(decls) == 0 {
		name := c.F(n, "name")
		if name == nil {
			return []core.Stmt{&core.VarInit{Names: c.PatternNames(n), Value: c.Values(right)}}
		}
		names := []string{}
		for _, nm := range c.FAll(n, "name") {
			names = append(names, c.DeclName(nm))
		}
		return []core.Stmt{&core.VarInit{Names: names, Value: c.Values(right)}}
	}
	var out []core.Stmt
	for _, d := range decls {
		var names []string
		for _, nm := range c.FAll(d, "name") {
			names = append(names, c.DeclName(nm))
		}
		if len(names) == 0 {
			if nm := c.F(d, "declarator", "pattern", "left", "variable"); nm != nil {
				names = c.PatternNames(nm)
			} else {
				names = []string{c.FirstIdentText(d)}
			}
		}
		val := c.F(d, "value", "right", "init", "initializer", "default_value")
		if val == nil {
			// "name = expr" without fields: value is the child after '='
			seenEq := false
			for _, ch := range c.All(d) {
				if !ch.IsNamed() && (ch.Kind() == "=" || ch.Kind() == ":=") {
					seenEq = true
					continue
				}
				if seenEq && ch.IsNamed() {
					val = ch
					break
				}
			}
		}
		if val != nil && KindIs(val.Kind(), "equals_value_clause", "variable_initializer", "initializer", "init_declarator_value") {
			if ks := c.Kids(val); len(ks) > 0 {
				val = ks[len(ks)-1]
			}
		}
		out = append(out, &core.VarInit{Names: names, Value: c.Values(val)})
	}
	return out
}

func (c *Conv) declarators(n *Node) []*Node {
	var out []*Node
	for _, ch := range c.Kids(n) {
		k := ch.Kind()
		if strings.Contains(k, "type") || strings.Contains(k, "qualifier") || strings.Contains(k, "storage_class") || strings.HasSuffix(k, "_specifier") {
			continue
		}
		switch {
		case KindIs(k, "~declarator", "var_spec", "const_spec", "~_spec", "initialized_variable_definition", "variable_declaration_fragment", "init_declarator", "static_final_declaration", "initialized_identifier", "variable_binding", "property_signature", "let_binding", "value_binding"):
			out = append(out, ch)
		case KindIs(k, "variable_declaration", "var_spec_list", "const_spec_list", "variable_declarator_list", "declaration_list", "static_final_declaration_list", "initialized_identifier_list", "variable_declarations"):
			out = append(out, c.declarators(ch)...)
		}
	}
	return out
}

// Params converts a parameter list node into names.
func (c *Conv) Params(n *Node) []string {
	if n == nil {
		return nil
	}
	if c.Spec.Hooks.Params != nil {
		if ps, ok := c.Spec.Hooks.Params(c, n); ok {
			return ps
		}
	}
	if IsIdent(n.Kind()) {
		return []string{c.cleanName(c.Text(n))}
	}
	var out []string
	for _, p := range c.Kids(n) {
		k := p.Kind()
		if KindIs(k, "self_parameter", "self", "this", "type_parameters", "type_parameter_list") {
			continue
		}
		if IsIdent(k) {
			nm := c.cleanName(c.Text(p))
			if !c.IsSelf(nm) {
				out = append(out, nm)
			}
			continue
		}
		names := c.FAll(p, "name")
		if len(names) > 1 {
			for _, nm := range names {
				out = append(out, c.DeclName(nm))
			}
			continue
		}
		var nm string
		if x := c.F(p, "name", "pattern", "identifier", "left", "declarator", "parameter"); x != nil {
			if KindIs(x.Kind(), "object_pattern", "array_pattern", "tuple_pattern", "list_pattern", "destructuring_pattern", "struct_pattern") {
				out = append(out, c.PatternNames(x)...)
				continue
			}
			nm = c.DeclName(x)
		} else {
			nm = c.FirstIdentText(p)
		}
		if nm == "" || c.IsSelf(nm) {
			continue
		}
		out = append(out, nm)
	}
	return out
}

func (c *Conv) cleanName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "$@&*%")
	return s
}

// DeclName returns the declared name of n: its text if it is an identifier,
// or the first identifier inside it (skipping type nodes).
func (c *Conv) DeclName(n *Node) string {
	if n == nil {
		return ""
	}
	if IsIdent(n.Kind()) || len(c.Kids(n)) == 0 {
		return c.cleanName(c.Text(n))
	}
	if x := c.F(n, "name", "declarator", "pattern"); x != nil && x.Id() != n.Id() {
		return c.DeclName(x)
	}
	return c.FirstIdentText(n)
}

// FirstIdentText returns the text of the first identifier-like descendant
// that is not a type.
func (c *Conv) FirstIdentText(n *Node) string {
	if n == nil {
		return ""
	}
	q := []*Node{n}
	for len(q) > 0 {
		x := q[0]
		q = q[1:]
		for i := uint(0); i < x.ChildCount(); i++ {
			ch := x.Child(i)
			if !ch.IsNamed() {
				continue
			}
			f := x.FieldNameForChild(uint32(i))
			if f == "type" || f == "return_type" || f == "result" || f == "type_parameters" || f == "receiver" || f == "attributes" || f == "decorator" {
				continue
			}
			if IsIdent(ch.Kind()) && !strings.Contains(ch.Kind(), "type") {
				return c.cleanName(c.Text(ch))
			}
			if !strings.Contains(ch.Kind(), "type") && !c.IsComment(ch) {
				q = append(q, ch)
			}
		}
	}
	return ""
}

// PatternNames returns all variable names bound by a pattern/target.
func (c *Conv) PatternNames(n *Node) []string {
	if n == nil {
		return nil
	}
	if IsIdent(n.Kind()) {
		return []string{c.cleanName(c.Text(n))}
	}
	var out []string
	var walk func(x *Node)
	walk = func(x *Node) {
		for i := uint(0); i < x.ChildCount(); i++ {
			ch := x.Child(i)
			if !ch.IsNamed() {
				continue
			}
			f := x.FieldNameForChild(uint32(i))
			if f == "type" || f == "value" || f == "default" {
				continue
			}
			if IsIdent(ch.Kind()) && !strings.Contains(ch.Kind(), "type") {
				nm := c.cleanName(c.Text(ch))
				if nm != "_" || len(out) == 0 {
					out = append(out, nm)
				}
				continue
			}
			if strings.Contains(ch.Kind(), "type") || strings.Contains(ch.Kind(), "modifier") {
				continue
			}
			walk(ch)
		}
	}
	walk(n)
	if len(out) == 0 {
		out = []string{c.cleanName(c.Text(n))}
	}
	return out
}

// --------------------------------------------------------------- expressions

// Expr converts an expression node. nil-safe.
func (c *Conv) Expr(n *Node) core.Expr {
	if n == nil {
		return nil
	}
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > 1500 {
		return &core.Opaque{}
	}
	if c.Spec.Hooks.Expr != nil {
		if e, ok := c.Spec.Hooks.Expr(c, n); ok {
			return e
		}
	}
	return c.GenericExpr(n)
}

// Exprs converts a list of nodes.
func (c *Conv) Exprs(ns []*Node) []core.Expr {
	out := make([]core.Expr, 0, len(ns))
	for _, n := range ns {
		out = append(out, c.Expr(n))
	}
	return out
}

// Ident builds an identifier (or self / literal for keywords).
func (c *Conv) Ident(text string) core.Expr {
	t := strings.TrimSpace(text)
	if c.IsSelf(t) {
		return &core.Self{}
	}
	switch strings.ToLower(t) {
	case "true", "#t", "$true", ".true.":
		return core.Bool("true")
	case "false", "#f", "$false", ".false.":
		return core.Bool("false")
	case "nil", "null", "none", "undefined", "$null", "nothing", "undef", "null()":
		return core.Nil()
	}
	return core.Var(c.cleanName(t))
}

// Lit classifies a literal by text.
func (c *Conv) Lit(n *Node) core.Expr {
	t := strings.TrimSpace(c.Text(n))
	k := n.Kind()
	switch {
	case KindIs(k, "~string", "~char", "~heredoc", "~rune", "~text", "~template", "~quoted", "~interpolat", "~regex", "~byte_str", "~symbol_literal", "~atom", "~raw_str"):
		return core.Str(Unquote(t))
	case KindIs(k, "~number", "~integer", "~float", "~int_lit", "~decimal", "~hex", "~real", "~numeric", "~digit", "~imaginary", "~octal", "~binary_lit", "~double", "~unsigned", "~signed"):
		return core.Num(t)
	case KindIs(k, "true", "false", "boolean", "boolean_literal", "bool_literal", "bool"):
		return core.Bool(t)
	case KindIs(k, "null", "nil", "none", "~null_lit", "~nil_lit", "undefined", "unit"):
		return core.Nil()
	}
	return litFromText(t)
}

func litFromText(t string) core.Expr {
	lt := strings.ToLower(t)
	switch lt {
	case "true", "false", "#t", "#f", ".true.", ".false.", "$true", "$false":
		return core.Bool(lt)
	case "null", "nil", "none", "undefined", "$null", "nothing":
		return core.Nil()
	}
	if t == "" {
		return &core.Opaque{}
	}
	if (t[0] >= '0' && t[0] <= '9') || ((t[0] == '-' || t[0] == '.') && len(t) > 1 && t[1] >= '0' && t[1] <= '9') {
		return core.Num(t)
	}
	return core.Str(Unquote(t))
}

func isLitKind(k string) bool {
	if strings.Contains(k, "type") || strings.Contains(k, "interpolation") && !strings.Contains(k, "string") {
		return false
	}
	return KindIs(k, "~string", "~char_lit", "character_literal", "~heredoc", "~rune_lit", "~number", "~integer", "~float", "~int_lit", "~decimal", "~hex_lit", "~real_lit", "~numeric", "~imaginary", "true", "false", "boolean", "boolean_literal", "bool_literal", "null", "nil", "none", "~null_lit", "~nil_lit", "undefined", "~literal", "~regex", "~raw_str", "~template_string")
}

// GenericExpr applies the shared conventions (callable from hooks).
func (c *Conv) GenericExpr(n *Node) core.Expr {
	k := n.Kind()
	ks := c.Kids(n)
	switch {
	case KindIs(k, "parenthesized_expression", "paren_expr", "parenthesized", "parens", "expression", "primary_expression", "expr", "argument", "value", "condition", "~_wrapper", "expression_statement", "unary_operator_expression_wrapper") && len(ks) == 1:
		return c.Expr(ks[0])
	case k == "this" || k == "self" || k == "base" || k == "super" || k == "this_expression" || k == "base_expression" || k == "self_expression":
		return &core.Self{}
	case KindIs(k, "true", "false", "null", "nil", "none", "undefined", "null_literal", "boolean_literal", "nil_literal", "boolean"):
		return c.Lit(n)
	case IsIdent(k) || (len(ks) == 0 && KindIs(k, "~identifier", "~name")):
		if strings.Contains(k, "type") {
			return &core.Ident{Name: c.Text(n), Role: core.RoleType}
		}
		return c.Ident(c.Text(n))
	case isLitKind(k) && !KindIs(k, "~array", "~list", "~map", "~dict", "~object", "~hash", "~tuple", "~vector", "~composite", "~struct", "~func", "~closure", "~lambda", "~table"):
		return c.Lit(n)
	case (strings.HasSuffix(k, "_type") || k == "type" || k == "generic_type" || k == "qualified_type") && !KindIs(k, "~expression", "~literal"):
		return &core.Ident{Name: strings.TrimSpace(c.Text(n)), Role: core.RoleType}
	case KindIs(k, "~lambda", "~closure", "arrow_function", "anonymous_function", "func_literal", "function_expression", "anonymous_method_expression", "function_literal", "block_literal", "fun_expression", "anonymous_function_expression", "anon_fun", "function_definition_expression", "~arrow_function"):
		return c.Lambda(n)
	case KindIs(k, "object_creation_expression", "new_expression", "instance_creation_expression", "implicit_object_creation_expression", "composite_literal", "struct_expression", "new_object", "const_object_expression", "constructor_invocation", "array_creation_expression", "creation_expression"):
		return c.New(n)
	case KindIs(k, "~call", "~invocation", "function_application", "application_expression", "macro_invocation", "method_call", "message_expression"):
		return c.Call(n)
	case KindIs(k, "await_expression", "await"):
		return &core.Unary{Op: "AWAIT", X: c.ValueOfKids(n)}
	case KindIs(k, "~ternary", "conditional_expression", "conditional", "if_expression_inline", "ternary_operator", "conditional_operator"):
		return c.Ternary(n)
	case KindIs(k, "~assignment", "augmented_assignment") && len(ks) >= 2:
		st := c.Assign(n)
		if a, ok := st.(*core.Assign); ok && len(a.Targets) == 1 {
			return &core.Binary{Op: ":=", L: a.Targets[0], R: a.Value}
		}
	case KindIs(k, "~member", "field_expression", "field_access", "selector_expression", "attribute", "scoped_identifier", "navigation_expression", "property_access", "dot_index_expression", "~member_access", "member_expression", "qualified_identifier", "qualified_name", "scoped_type_identifier", "dotted_name", "member_access_expression", "conditional_access_expression", "field_access_expression", "property_reference", "selector", "scope_resolution", "class_constant_access_expression", "static_member_access_expression", "~dot_expression"):
		return c.Member(n)
	case KindIs(k, "subscript_expression", "index_expression", "element_access_expression", "subscript", "slice_expression", "array_access", "index_access", "element_reference", "array_element_access", "~index_expression", "~subscript"):
		return c.IndexExpr(n)
	case KindIs(k, "~binary", "boolean_operator", "comparison_operator", "~logical", "~infix", "arithmetic_expression", "relational_expression", "equality_expression", "additive_expression", "multiplicative_expression", "range_expression", "~comparison", "concatenation", "~operator_expression", "pipeline_expression", "~binop", "and_expression", "or_expression", "bitwise_expression", "shift_expression", "range", "~compare_expression"):
		return c.BinaryExpr(n)
	case KindIs(k, "~unary", "not_operator", "prefix_expression", "negation", "not_expression", "~prefix_op", "reference_expression", "pointer_expression", "deref_expression", "try_expression", "spread_element", "splat", "dictionary_splat", "list_splat", "~spread", "postfix_expression", "postfix_unary_expression", "prefix_unary_expression", "address_of_expression", "non_null_expression", "unwrap_expression", "unop"):
		return c.UnaryExpr(n)
	case KindIs(k, "~dictionary", "~map", "~hash", "object", "~object_literal", "~table_constructor", "~struct_literal", "anonymous_object_creation_expression", "set_literal_entries", "~dict"):
		return c.MapExpr(n)
	case KindIs(k, "~array", "~list", "~tuple", "~vector", "~set", "expression_list", "~sequence", "initializer_list", "collection_expression", "slice_literal", "~collection_literal") && !KindIs(k, "~argument", "~parameter", "~type", "~pattern"):
		if len(ks) == 1 && k == "expression_list" {
			return c.Expr(ks[0])
		}
		return &core.List{Items: c.Exprs(ks)}
	case KindIs(k, "cast_expression", "as_expression", "type_assertion_expression", "type_conversion_expression", "type_cast_expression", "cast", "is_expression", "type_assertion", "checked_expression", "typeof_expression", "sizeof_expression", "default_expression", "ref_expression", "parenthesized_type", "annotated_expression", "type_check_expression"):
		if v := c.F(n, "value", "expression", "operand", "argument", "left"); v != nil {
			if KindIs(k, "is_expression", "type_check_expression") {
				return &core.Binary{Op: "IS", L: c.Expr(v), R: &core.Ident{Name: c.Text(c.F(n, "type", "right", "pattern")), Role: core.RoleType}}
			}
			return c.Expr(v)
		}
		for i := len(ks) - 1; i >= 0; i-- {
			if !strings.Contains(ks[i].Kind(), "type") {
				return c.Expr(ks[i])
			}
		}
	case KindIs(k, "~argument", "keyword_argument", "named_argument", "pair", "~named_expression", "labeled_argument", "~arg") && len(ks) >= 1:
		if v := c.F(n, "value", "expression"); v != nil {
			return c.Expr(v)
		}
		return c.Expr(ks[len(ks)-1])
	case KindIs(k, "~string") || KindIs(k, "~interpolat"):
		return core.Str(Unquote(c.Text(n)))
	case k == "ERROR":
		if len(ks) == 1 {
			return c.Expr(ks[0])
		}
		return &core.Opaque{}
	}
	return c.Fallback(n)
}

// Fallback handles unknown expression kinds.
func (c *Conv) Fallback(n *Node) core.Expr {
	ks := c.Kids(n)
	switch len(ks) {
	case 0:
		t := strings.TrimSpace(c.Text(n))
		if t == "" {
			return &core.Opaque{}
		}
		if isIdentText(t) {
			return c.Ident(t)
		}
		return litFromText(t)
	case 1:
		// prefix operator?
		if op := c.Op(n); op != "" && ks[0].StartByte() > n.StartByte() && !strings.ContainsAny(op, "([{") {
			if op == "-" || op == "!" || op == "~" || strings.EqualFold(op, "not") || op == "+" {
				return &core.Unary{Op: c.NormOp(op), X: c.Expr(ks[0])}
			}
		}
		return c.Expr(ks[0])
	case 2, 3:
		if op := c.Op(n); op != "" && len(ks) == 2 && isBinaryOpText(op) {
			return &core.Binary{Op: c.NormOp(op), L: c.Expr(ks[0]), R: c.Expr(ks[1])}
		}
	}
	return &core.Opaque{}
}

func isIdentText(t string) bool {
	if t == "" {
		return false
	}
	for i, r := range t {
		if r == '_' || r == '$' || r == '@' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127 || (i > 0 && (r >= '0' && r <= '9' || r == '-' || r == '?' || r == '!')) {
			continue
		}
		return false
	}
	return true
}

func isBinaryOpText(op string) bool {
	switch op {
	case "+", "-", "*", "/", "%", "==", "!=", "<", ">", "<=", ">=", "&&", "||", "&", "|", "^", "<<", ">>", "**", "and", "or", "===", "!==", "<>", "in", "is", "..", "??", "=~", "=:=", "=/=", "=<", "/=", "xor", "mod", "div":
		return true
	}
	return false
}

// Call converts call nodes.
func (c *Conv) Call(n *Node) core.Expr {
	fn := c.F(n, "function", "callee", "macro", "function_name", "func")
	obj := c.F(n, "object", "receiver")
	name := c.F(n, "name", "method", "selector")
	argsN := c.F(n, "arguments", "args", "argument_list", "argument")
	if argsN == nil {
		argsN = c.KidOf(n, "argument_list", "arguments", "~argument_list", "call_suffix", "value_arguments", "token_tree", "parenthesized_arguments", "actual_parameters")
	}
	var callee core.Expr
	switch {
	case fn != nil:
		callee = c.Callee(fn)
	case name != nil && obj != nil:
		callee = &core.Member{X: c.Expr(obj), Field: c.cleanName(c.Text(name))}
	case name != nil:
		callee = c.Callee(name)
	default:
		ks := c.Kids(n)
		if len(ks) == 0 {
			return &core.Opaque{}
		}
		callee = c.Callee(ks[0])
		if argsN == nil && len(ks) > 1 {
			return core.MakeCall(callee, c.Exprs(ks[1:]))
		}
	}
	return core.MakeCall(callee, c.Args(argsN))
}

// Callee converts the function part of a call. Unknown shapes fall back to
// the node text split on dots.
func (c *Conv) Callee(n *Node) core.Expr {
	e := c.Expr(n)
	if _, ok := e.(*core.Opaque); ok {
		return core.Var(c.Text(n))
	}
	if l, ok := e.(*core.Lit); ok && l.Kind == core.LitStr {
		return core.Var(l.Value)
	}
	return e
}

// Args converts an argument list node.
func (c *Conv) Args(n *Node) []core.Expr {
	if n == nil {
		return nil
	}
	if KindIs(n.Kind(), "token_tree") {
		// macro arguments: best effort, split by commas at top level
		var out []core.Expr
		for _, k := range c.Kids(n) {
			out = append(out, c.Expr(k))
		}
		return out
	}
	ks := c.Kids(n)
	if !KindIs(n.Kind(), "~argument", "~arguments", "call_suffix", "value_arguments", "~parameters", "expression_list", "actual_parameters", "~args") {
		return []core.Expr{c.Expr(n)}
	}
	out := make([]core.Expr, 0, len(ks))
	for _, k := range ks {
		if KindIs(k.Kind(), "value_arguments", "argument_list", "annotated_lambda") && n.Kind() == "call_suffix" {
			out = append(out, c.Args(k)...)
			continue
		}
		if KindIs(k.Kind(), "type_arguments", "type_argument_list") {
			continue
		}
		out = append(out, c.Expr(k))
	}
	return out
}

// Member converts member access nodes.
func (c *Conv) Member(n *Node) core.Expr {
	obj := c.F(n, "object", "operand", "expression", "value", "receiver", "scope", "path", "argument", "namespace", "qualifier", "table", "prefix", "module")
	fld := c.F(n, "field", "property", "name", "attribute", "member", "selector", "key", "suffix")
	ks := c.Kids(n)
	if obj == nil && len(ks) >= 2 {
		obj = ks[0]
	}
	if fld == nil && len(ks) >= 2 {
		fld = ks[len(ks)-1]
	}
	if obj == nil || fld == nil || obj.Id() == fld.Id() {
		if len(ks) == 1 {
			return c.Expr(ks[0])
		}
		// dotted text without structure
		parts := splitPath(c.Text(n))
		if len(parts) == 0 {
			return &core.Opaque{}
		}
		var e core.Expr = c.Ident(parts[0])
		for _, p := range parts[1:] {
			e = &core.Member{X: e, Field: p}
		}
		return e
	}
	x := c.Expr(obj)
	field := c.cleanName(c.Text(fld))
	if fe := c.Expr(fld); fe != nil {
		if id, ok := fe.(*core.Ident); ok {
			field = id.Name
		} else if m, ok := fe.(*core.Member); ok {
			// a.(b.c) -> fold
			p, rest := core.CalleePath(m)
			if rest == nil && len(p) > 0 {
				for _, s := range p[:len(p)-1] {
					x = &core.Member{X: x, Field: s}
				}
				field = p[len(p)-1]
			}
		}
	}
	return &core.Member{X: x, Field: field}
}

func splitPath(t string) []string {
	f := func(r rune) bool {
		return r == '.' || r == ':' || r == '\\' || r == '/' || r == '>' || r == ' ' || r == '\n'
	}
	parts := strings.FieldsFunc(strings.ReplaceAll(t, "->", "."), f)
	out := parts[:0]
	for _, p := range parts {
		p = strings.Trim(p, "-?!$@&")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// IndexExpr converts subscripts.
func (c *Conv) IndexExpr(n *Node) core.Expr {
	obj := c.F(n, "object", "operand", "value", "expression", "array", "argument", "name")
	idx := c.F(n, "index", "subscript", "indices", "indexes", "key", "start")
	ks := c.Kids(n)
	if obj == nil && len(ks) > 0 {
		obj = ks[0]
	}
	if idx == nil && len(ks) > 1 {
		idx = ks[len(ks)-1]
	}
	var ie core.Expr
	if idx != nil {
		if KindIs(idx.Kind(), "bracketed_argument_list", "~argument_list", "~subscript", "index_list") {
			args := c.Kids(idx)
			if len(args) == 1 {
				ie = c.Expr(args[0])
			} else {
				ie = &core.List{Items: c.Exprs(args)}
			}
		} else {
			ie = c.Expr(idx)
		}
	}
	return &core.Index{X: c.Expr(obj), I: ie}
}

// BinaryExpr converts binary operations.
func (c *Conv) BinaryExpr(n *Node) core.Expr {
	l := c.F(n, "left", "lhs", "operand1", "first")
	r := c.F(n, "right", "rhs", "operand2", "second")
	ks := c.Kids(n)
	opNode := c.F(n, "operator", "op")
	var operands []*Node
	for _, k := range ks {
		if opNode != nil && k.Id() == opNode.Id() {
			continue
		}
		if KindIs(k.Kind(), "~operator", "binop") && !KindIs(k.Kind(), "~expression") {
			continue
		}
		operands = append(operands, k)
	}
	if l == nil && len(operands) > 0 {
		l = operands[0]
	}
	if r == nil && len(operands) > 1 {
		r = operands[len(operands)-1]
	}
	op := c.Op(n)
	if l == nil || r == nil {
		if l != nil {
			return c.Expr(l)
		}
		return &core.Opaque{}
	}
	if len(operands) > 2 && l.Id() == operands[0].Id() {
		// chained comparisons a < b < c -> fold left with AND
		var parts []core.Expr
		ops := c.opsBetween(n)
		for i := 0; i+1 < len(operands) && i < len(ops); i++ {
			parts = append(parts, &core.Binary{Op: c.NormOp(ops[i]), L: c.Expr(operands[i]), R: c.Expr(operands[i+1])})
		}
		if len(parts) > 0 {
			e := parts[0]
			for _, p := range parts[1:] {
				e = &core.Binary{Op: "AND", L: e, R: p}
			}
			return e
		}
	}
	return &core.Binary{Op: c.NormOp(op), L: c.Expr(l), R: c.Expr(r)}
}

func (c *Conv) opsBetween(n *Node) []string {
	var ops []string
	pendingNot := false
	for _, ch := range c.All(n) {
		if ch.IsNamed() {
			if KindIs(ch.Kind(), "~operator") && !KindIs(ch.Kind(), "~expression") {
				ops = append(ops, c.Text(ch))
			}
			continue
		}
		t := ch.Kind()
		if t == "(" || t == ")" {
			continue
		}
		if t == "not" && len(ops) > 0 && ops[len(ops)-1] == "is" {
			ops[len(ops)-1] = "is not"
			continue
		}
		if t == "not" {
			pendingNot = true
			continue
		}
		if pendingNot && t == "in" {
			t = "not in"
			pendingNot = false
		}
		ops = append(ops, t)
	}
	return ops
}

// UnaryExpr converts unary operations.
func (c *Conv) UnaryExpr(n *Node) core.Expr {
	operand := c.F(n, "operand", "argument", "expression", "value", "right")
	ks := c.Kids(n)
	if operand == nil && len(ks) > 0 {
		operand = ks[len(ks)-1]
	}
	op := c.Op(n)
	x := c.Expr(operand)
	switch op {
	case "", "&", "*", "+", "...", "..", "?", "!!", "await", "ref", "out", "in", "&mut", "**", "@", "^":
		if op == "await" {
			return &core.Unary{Op: "AWAIT", X: x}
		}
		if op == "!" && operand != nil && operand.StartByte() < n.StartByte()+1 {
			return x
		}
		return x
	case "++", "--":
		return x
	}
	if operand != nil && n.EndByte() > operand.EndByte() && op == "!" {
		// postfix ! (non-null assertion)
		return x
	}
	return &core.Unary{Op: c.NormOp(op), X: x}
}

// MapExpr converts map/dict/object literals.
func (c *Conv) MapExpr(n *Node) core.Expr {
	m := &core.Map{}
	for _, ch := range c.Kids(n) {
		k := c.F(ch, "key", "name", "left", "field")
		v := c.F(ch, "value", "right")
		if k == nil || v == nil {
			ks := c.Kids(ch)
			if len(ks) == 2 {
				k, v = ks[0], ks[1]
			} else if len(ks) == 1 {
				m.Pairs = append(m.Pairs, core.Pair{K: c.keyExpr(ks[0]), V: c.Expr(ks[0])})
				continue
			} else if len(ks) == 0 {
				continue
			} else {
				k, v = ks[0], ks[len(ks)-1]
			}
		}
		m.Pairs = append(m.Pairs, core.Pair{K: c.keyExpr(k), V: c.Expr(v)})
	}
	return m
}

func (c *Conv) keyExpr(n *Node) core.Expr {
	if IsIdent(n.Kind()) {
		return core.Var(c.cleanName(c.Text(n)))
	}
	return c.Expr(n)
}

// Ternary converts conditional expressions.
func (c *Conv) Ternary(n *Node) core.Expr {
	cond := c.F(n, "condition", "cond", "test")
	a := c.F(n, "consequence", "if_true", "then", "true", "body", "left")
	b := c.F(n, "alternative", "if_false", "else", "false", "orelse", "right")
	ks := c.Kids(n)
	if cond == nil || a == nil || b == nil {
		if len(ks) == 3 {
			cond, a, b = ks[0], ks[1], ks[2]
		} else {
			return c.Fallback(n)
		}
	}
	return &core.Ternary{C: c.Cond(cond), A: c.Expr(a), B: c.Expr(b)}
}

// Lambda converts anonymous functions.
func (c *Conv) Lambda(n *Node) core.Expr {
	params := c.F(n, "parameters", "params", "parameter", "arguments")
	if params == nil {
		params = c.KidOf(n, "~parameter_list", "~parameters", "closure_parameters", "lambda_parameters", "formal_parameters")
	}
	body := c.F(n, "body", "block")
	if body == nil {
		ks := c.Kids(n)
		if len(ks) > 0 && (params == nil || ks[len(ks)-1].Id() != params.Id()) {
			body = ks[len(ks)-1]
		}
	}
	l := &core.Lambda{Params: c.Params(params)}
	if body != nil {
		if isBlockKind(body.Kind()) {
			l.Body = c.Body(body)
		} else {
			l.Body = []core.Stmt{&core.Return{X: c.Expr(body)}}
		}
	}
	return l
}

// New converts constructor calls / composite literals.
func (c *Conv) New(n *Node) core.Expr {
	t := c.F(n, "type", "constructor", "name", "class")
	if t == nil {
		for _, ch := range c.Kids(n) {
			if strings.Contains(ch.Kind(), "type") || IsIdent(ch.Kind()) || KindIs(ch.Kind(), "~qualified", "~scoped", "~generic") {
				t = ch
				break
			}
		}
	}
	args := c.F(n, "arguments", "body", "initializer", "value")
	if args == nil {
		args = c.KidOf(n, "argument_list", "arguments", "literal_value", "field_initializer_list", "initializer_expression")
	}
	var as []core.Expr
	if args != nil {
		for _, a := range c.Kids(args) {
			if KindIs(a.Kind(), "keyed_element", "field_initializer", "shorthand_field_initializer", "literal_element", "assignment_expression", "initializer_pair") {
				ks := c.Kids(a)
				if v := c.F(a, "value", "right"); v != nil {
					as = append(as, c.Expr(v))
				} else if len(ks) > 0 {
					as = append(as, c.Expr(ks[len(ks)-1]))
				}
				continue
			}
			as = append(as, c.Expr(a))
		}
	}
	// anonymous class body: new Listener() { void onX(...) {...} }
	if cb := c.KidOf(n, "class_body", "anonymous_class_body"); cb != nil {
		for _, m := range c.ClassBody(cb) {
			if f, ok := m.(*core.Func); ok {
				as = append(as, &core.Lambda{Params: f.Params, Body: f.Body})
			}
		}
	}
	name := ""
	if t != nil {
		name = typeName(c.Text(t))
	}
	return &core.Call{Name: []string{name}, Args: as, New: true}
}

// typeName strips generics, pointers and package qualifiers from a type.
func typeName(t string) string {
	t = strings.TrimSpace(t)
	if i := strings.IndexAny(t, "<[({"); i > 0 {
		t = t[:i]
	}
	t = strings.TrimLeft(t, "*&[]")
	parts := splitPath(t)
	if len(parts) == 0 {
		return t
	}
	return parts[len(parts)-1]
}

// TypeName is exported for language hooks.
func TypeName(t string) string { return typeName(t) }
