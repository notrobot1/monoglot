// Package cobol embeds the tree-sitter grammar for cobol (vendored C sources, see LICENSE).
package cobol

// #cgo CFLAGS: -std=c11 -fPIC -w -I${SRCDIR}/src
// #include "src/parser.c"
// #include "src/scanner.c"
import "C"

import "unsafe"

// Language returns the raw TSLanguage pointer.
func Language() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_COBOL()) }
