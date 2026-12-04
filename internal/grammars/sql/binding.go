// Package sql embeds the tree-sitter grammar for SQL (vendored C sources, see LICENSE).
package sql

// #cgo CFLAGS: -std=c11 -fPIC -w -I${SRCDIR}/src
// #include "src/parser.c"
// #include "src/scanner.c"
import "C"

import "unsafe"

// Language returns the raw TSLanguage pointer.
func Language() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_sql()) }
