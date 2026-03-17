package fs

import (
	iofs "io/fs"
	"os"
)

// OSFile returns a TreeFile backed by the file at the given OS path.
// Stat and Open call os.Stat and os.Open respectively on each invocation.
func OSFile(path string) TreeFile {
	return &osFile{path: path}
}

type osFile struct {
	path string
}

func (f *osFile) Stat() (iofs.FileInfo, error) {
	return os.Stat(f.path)
}

func (f *osFile) Open() (iofs.File, error) {
	return os.Open(f.path)
}
