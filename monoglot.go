// Package monoglot converts source code written in many programming,
// configuration and template languages into one uniform pseudocode.
//
// Every front-end parses the file into a real syntax tree (tree-sitter
// grammars, or hand-written parsers for formats without one), lowers it to a
// small language-neutral IR (package core) and renders that IR with the same
// keywords for every language:
//
//	FUN FUNC_NAME ARG VAR_NAME ARG VAR_NAME
//	  VAR_INIT VAR_NAME = CALL CALL_NAME(VAR_NAME)
//	  IF VAR_NAME > NUM
//	    RETURN VAR_NAME
//	  END
//	END
//
// Names and literals are anonymised by default; options bring them back.
//
//	out, err := monoglot.Convert("main.go", src)
//	out, err := monoglot.Convert("main.go", src, monoglot.WithFuncNames(), monoglot.WithCallNames())
package monoglot

import (
	"errors"
	"fmt"
	"os"

	"github.com/notrobot1/monoglot/core"
	_ "github.com/notrobot1/monoglot/lang/all" // register every language
	"github.com/notrobot1/monoglot/token"
)

// ErrUnknownLanguage is returned (wrapped) when the language of a file
// cannot be detected. Use errors.Is to skip such files when walking a tree.
var ErrUnknownLanguage = errors.New("monoglot: cannot detect language")

// Options and the functional options are re-exported from core.
type (
	Options = core.Options
	Option  = core.Option
	Module  = core.Module
)

var (
	WithVarNames  = core.WithVarNames
	WithFuncNames = core.WithFuncNames
	WithCallNames = core.WithCallNames
	WithTypeNames = core.WithTypeNames
	WithLiterals  = core.WithLiterals
	WithNumbering = core.WithNumbering
	WithIndent    = core.WithIndent
	WithAllNames  = core.WithAllNames
	WithOptions   = core.WithOptions
)

// Convert detects the language from filename (extension, special file name
// or shebang) and returns the pseudocode for src.
func Convert(filename string, src []byte, opts ...Option) (string, error) {
	m, err := Parse(filename, src)
	if err != nil {
		return "", err
	}
	return core.Render(m, opts...), nil
}

// ConvertFile reads a file from disk and converts it.
func ConvertFile(path string, opts ...Option) (string, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Convert(path, src, opts...)
}

// ConvertLang converts src with an explicitly named language
// ("go", "python", "c#", "terraform", ...).
func ConvertLang(lang string, src []byte, opts ...Option) (string, error) {
	m, err := core.ParseAs(lang, src)
	if err != nil {
		return "", err
	}
	return core.Render(m, opts...), nil
}

// Parse returns the language-neutral IR for src (language detected from
// filename). Use core.Render to print it, or walk it yourself.
func Parse(filename string, src []byte) (*Module, error) {
	l, ok := core.Detect(filename, src)
	if !ok {
		return nil, fmt.Errorf("%w of %q", ErrUnknownLanguage, filename)
	}
	return core.ParseAs(l.Name, src)
}

// Detect returns the canonical language name for a file name ("" if unknown).
func Detect(filename string) string {
	if l, ok := core.Detect(filename, nil); ok {
		return l.Name
	}
	return ""
}

// Languages lists every supported language.
func Languages() []string { return core.Languages() }

// TokenOption configures Tokenize (see package token).
type TokenOption = token.Option

// Tokenize splits pseudocode into tokens for model training: keywords,
// placeholders and punctuation are separate tokens, real names are split into
// stemmed sub-words (loadUsers -> load user). See package token for options.
func Tokenize(pseudo string, opts ...TokenOption) []string {
	return token.Tokenize(pseudo, opts...)
}

// ConvertTokens converts src (language detected from filename) and returns
// the tokens of the pseudocode with the default token options. Use Convert +
// Tokenize to pass token options.
func ConvertTokens(filename string, src []byte, opts ...Option) ([]string, error) {
	out, err := Convert(filename, src, opts...)
	if err != nil {
		return nil, err
	}
	return token.Tokenize(out), nil
}
