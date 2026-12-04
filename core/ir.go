// Package core holds the language-neutral model (IR) that every language
// front-end produces, the renderer that turns it into pseudocode, and the
// language registry.
//
// Language packages build a *Module out of a real syntax tree; the renderer
// is the only place that knows about the textual pseudocode format and about
// anonymisation, so all languages print the same way.
package core

// Role says what kind of symbol a name is. The renderer anonymises names by
// role (VAR_NAME, FUNC_NAME, CALL_NAME, TYPE_NAME, MODULE_NAME).
type Role int

const (
	RoleVar    Role = iota // variables, parameters, fields, keys
	RoleFunc               // names of declared functions / methods
	RoleCall               // names of invoked functions / methods
	RoleType               // names of declared or instantiated types
	RoleModule             // imported modules / packages
)

// ---------------------------------------------------------------- expressions

// Expr is any expression node.
type Expr interface{ exprNode() }

// Ident is a reference to a named thing.
type Ident struct {
	Name string
	Role Role
}

// LitKind is the kind of a literal.
type LitKind int

const (
	LitNum LitKind = iota
	LitStr
	LitBool
	LitNil
)

// Lit is a literal value. Value is the source text (quotes stripped for strings).
type Lit struct {
	Kind  LitKind
	Value string
}

// Binary is "L Op R". Op is already normalised (AND, OR, ==, !=, +, ...).
type Binary struct {
	Op   string
	L, R Expr
}

// Unary is "Op X" (NOT, -, AWAIT, ...).
type Unary struct {
	Op string
	X  Expr
}

// Call is an invocation. Name holds the callee path: ["db","exec"] for
// db.exec(...), which renders as dbExec. When the receiver is not a plain
// name chain (e.g. f().g()), the receiver is passed as Recv and rendered as
// the first argument.
type Call struct {
	Name []string
	Recv Expr
	Args []Expr
	New  bool // constructor call: new T(...), T{...}
}

// Member is X.Field when it is not called.
type Member struct {
	X     Expr
	Field string
}

// Index is X[I].
type Index struct {
	X, I Expr
}

// List is an array/list/tuple/set literal.
type List struct{ Items []Expr }

// Pair is a key/value of a map literal.
type Pair struct{ K, V Expr }

// Map is a dictionary/map/object/hash literal.
type Map struct{ Pairs []Pair }

// Lambda is an anonymous function.
type Lambda struct {
	Params []string
	Body   []Stmt
}

// Ternary is C ? A : B (also inline if/else expressions).
type Ternary struct{ C, A, B Expr }

// Self is this / self / me / @.
type Self struct{}

// Opaque is an expression the front-end could not classify.
type Opaque struct{}

func (*Ident) exprNode()   {}
func (*Lit) exprNode()     {}
func (*Binary) exprNode()  {}
func (*Unary) exprNode()   {}
func (*Call) exprNode()    {}
func (*Member) exprNode()  {}
func (*Index) exprNode()   {}
func (*List) exprNode()    {}
func (*Map) exprNode()     {}
func (*Lambda) exprNode()  {}
func (*Ternary) exprNode() {}
func (*Self) exprNode()    {}
func (*Opaque) exprNode()  {}

// ----------------------------------------------------------------- statements

// Stmt is any statement node.
type Stmt interface{ stmtNode() }

// Func is a function, method, procedure, keyword, paragraph, ...
type Func struct {
	Name   string
	Params []string
	Body   []Stmt
}

// Class is any aggregate type: class, struct, interface, trait, module,
// contract, record, enum, ...
type Class struct {
	Name string
	Body []Stmt
}

// Field is a member declaration without an initialiser inside a Class.
type Field struct{ Name string }

// VarInit declares (and optionally initialises) variables.
type VarInit struct {
	Names []string
	Value Expr // may be nil
}

// Assign is "Targets = Value". Compound assignments are expanded
// (x += 1 becomes x = x + 1).
type Assign struct {
	Targets []Expr
	Value   Expr
}

// ExprStmt is an expression evaluated for its effect (usually a call).
type ExprStmt struct{ X Expr }

// Branch is one condition + body of an If.
type Branch struct {
	Cond Expr
	Body []Stmt
}

// If is IF / ELIF... / ELSE.
type If struct {
	Branches []Branch
	Else     []Stmt
}

// Case is one arm of a Switch.
type Case struct {
	Values []Expr
	Body   []Stmt
}

// Switch is switch / match / case / select.
type Switch struct {
	Subject Expr
	Cases   []Case
	Default []Stmt
	HasDef  bool
}

// For is a for-each loop. C-style loops are lowered to VarInit + While.
type For struct {
	Vars []string
	Iter Expr
	Body []Stmt
}

// While is a pre-checked loop, or a post-checked one when Do is set.
type While struct {
	Cond Expr
	Body []Stmt
	Do   bool
}

// Return returns X (nil for a bare return).
type Return struct{ X Expr }

// Break leaves a loop.
type Break struct{}

// Continue skips to the next iteration.
type Continue struct{}

// Throw raises X.
type Throw struct{ X Expr }

// Catch is one handler of a Try.
type Catch struct {
	Var  string
	Body []Stmt
}

// Try is TRY / CATCH / FINALLY.
type Try struct {
	Body       []Stmt
	Catches    []Catch
	Finally    []Stmt
	HasFinally bool
}

// Import pulls in a module.
type Import struct{ Name string }

// Output writes X to the template output (Razor, Blade, ...).
type Output struct{ X Expr }

// Keyword is a one-word statement with an optional expression:
// DEFER, SPAWN, YIELD, ASSERT, GOTO, ...
type Keyword struct {
	Word string
	X    Expr
}

// Block is a named section: config blocks (terraform resources, YAML maps,
// form objects), markdown sections and similar.
type Block struct {
	Kind   string // upper-case keyword printed after BLOCK, may be empty
	Name   string // optional, anonymised as a variable
	Labels []Expr // optional extra labels
	Body   []Stmt
}

// QueryClause is one clause of a Query: FROM a, b / WHERE cond / SET ...
type QueryClause struct {
	Keyword string
	Exprs   []Expr
}

// Query is a SQL statement.
type Query struct {
	Verb    string // SELECT, INSERT, UPDATE, DELETE, CREATE TABLE, ...
	Clauses []QueryClause
}

func (*Func) stmtNode()     {}
func (*Class) stmtNode()    {}
func (*Field) stmtNode()    {}
func (*VarInit) stmtNode()  {}
func (*Assign) stmtNode()   {}
func (*ExprStmt) stmtNode() {}
func (*If) stmtNode()       {}
func (*Switch) stmtNode()   {}
func (*For) stmtNode()      {}
func (*While) stmtNode()    {}
func (*Return) stmtNode()   {}
func (*Break) stmtNode()    {}
func (*Continue) stmtNode() {}
func (*Throw) stmtNode()    {}
func (*Try) stmtNode()      {}
func (*Import) stmtNode()   {}
func (*Output) stmtNode()   {}
func (*Keyword) stmtNode()  {}
func (*Block) stmtNode()    {}
func (*Query) stmtNode()    {}

// Module is the result of parsing one source file.
type Module struct {
	Language string
	Body     []Stmt
}
