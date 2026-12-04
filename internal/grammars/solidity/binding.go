// Package solidity embeds the tree-sitter grammar for solidity (vendored C sources, see LICENSE).
package solidity

// #cgo CFLAGS: -std=c11 -fPIC -w -I${SRCDIR}/src
// #include "src/parser.c"
import "C"

import "unsafe"

// Language returns the raw TSLanguage pointer.
func Language() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_solidity()) }
