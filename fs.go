// Package fs provides utility types for composing and manipulating [io/fs] filesystems.
//
// Because this package is itself named fs, it aliases io/fs as iofs internally.
// Callers import it normally:
//
//	import "github.com/mnehpets/fs"
package fs

import "io"

// errEOF is io.EOF, kept here so internal packages don't need to import "io" just for this.
var errEOF = io.EOF
