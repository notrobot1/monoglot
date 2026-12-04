package core

// Options control how a Module is rendered. The zero value gives fully
// anonymised pseudocode: every name becomes a placeholder such as VAR_NAME,
// FUNC_NAME or CALL_NAME and every literal becomes NUM or STR.
type Options struct {
	// KeepVarNames keeps original names of variables, parameters and fields.
	KeepVarNames bool
	// KeepFuncNames keeps original names of declared functions and methods.
	KeepFuncNames bool
	// KeepCallNames keeps original names of called functions and methods
	// (db.exec -> dbExec) and of imported modules.
	KeepCallNames bool
	// KeepTypeNames keeps names of classes, structs, interfaces and other
	// types (declared or instantiated with NEW).
	KeepTypeNames bool
	// KeepLiterals keeps numbers and strings instead of NUM / STR.
	KeepLiterals bool
	// Numbered replaces the fixed placeholders with numbered ones
	// (VAR_1, VAR_2, FUNC_1 ...) so that data flow stays visible while names
	// stay hidden. Each distinct name gets its own number.
	Numbered bool
	// Indent is the indentation unit. Default: two spaces.
	Indent string
}

// Option is a functional option.
type Option func(*Options)

// WithVarNames keeps original variable / parameter / field names.
func WithVarNames() Option { return func(o *Options) { o.KeepVarNames = true } }

// WithFuncNames keeps original names of declared functions.
func WithFuncNames() Option { return func(o *Options) { o.KeepFuncNames = true } }

// WithCallNames keeps original names of called functions.
func WithCallNames() Option { return func(o *Options) { o.KeepCallNames = true } }

// WithTypeNames keeps original type / class names.
func WithTypeNames() Option { return func(o *Options) { o.KeepTypeNames = true } }

// WithLiterals keeps literal values.
func WithLiterals() Option { return func(o *Options) { o.KeepLiterals = true } }

// WithNumbering uses VAR_1, VAR_2 ... instead of VAR_NAME everywhere.
func WithNumbering() Option { return func(o *Options) { o.Numbered = true } }

// WithIndent sets the indentation unit.
func WithIndent(s string) Option { return func(o *Options) { o.Indent = s } }

// WithAllNames keeps every original name (vars, functions, calls, types).
func WithAllNames() Option {
	return func(o *Options) {
		o.KeepVarNames, o.KeepFuncNames, o.KeepCallNames, o.KeepTypeNames = true, true, true, true
	}
}

// WithOptions copies a whole Options struct.
func WithOptions(src Options) Option { return func(o *Options) { *o = src } }

// BuildOptions applies functional options to the zero value.
func BuildOptions(opts ...Option) Options {
	var o Options
	for _, f := range opts {
		if f != nil {
			f(&o)
		}
	}
	if o.Indent == "" {
		o.Indent = "  "
	}
	return o
}
