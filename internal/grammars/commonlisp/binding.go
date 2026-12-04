// Package commonlisp embeds the tree-sitter grammar for commonlisp (vendored C sources, see LICENSE).
package commonlisp

// #cgo CFLAGS: -std=c11 -fPIC -w -I${SRCDIR}/src
// #include "src/parser.c"
import "C"

import "unsafe"

// Language returns the raw TSLanguage pointer.
func Language() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_commonlisp()) }
