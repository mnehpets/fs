package fs

import (
	"bytes"
	iofs "io/fs"
	"path"
	"time"
)

// MemFS is a read-only, in-memory fs.FS backed by a TreeFS.
// Files are added with Add; intermediate directories are synthesised automatically.
type MemFS struct {
	TreeFS
}

// NewMemFS returns an empty MemFS.
func NewMemFS() *MemFS {
	return &MemFS{TreeFS: *NewTreeFS()}
}

// Add inserts a file at fpath with the given content and mode.
// The data slice is not copied; the caller must not modify it after Add.
// Returns an error if the path is invalid or a file already exists at that path.
func (m *MemFS) Add(fpath string, data []byte, mode iofs.FileMode) error {
	info := &memFileInfo{
		name:    path.Base(fpath),
		size:    int64(len(data)),
		mode:    mode,
		modTime: time.Now(),
	}
	return m.TreeFS.Add(fpath, &memTreeFile{info: info, data: data})
}

// -- TreeFile implementation --

type memTreeFile struct {
	info *memFileInfo
	data []byte
}

func (f *memTreeFile) Stat() (iofs.FileInfo, error) { return f.info, nil }
func (f *memTreeFile) Open() (iofs.File, error) {
	return &memRegularFile{info: f.info, Reader: *bytes.NewReader(f.data)}, nil
}

// -- fs.File for regular files --

type memRegularFile struct {
	info *memFileInfo
	bytes.Reader
}

func (f *memRegularFile) Stat() (iofs.FileInfo, error) { return f.info, nil }
func (f *memRegularFile) Close() error                 { return nil }

// -- FileInfo --

type memFileInfo struct {
	name    string
	size    int64
	mode    iofs.FileMode
	modTime time.Time
}

func (fi *memFileInfo) Name() string        { return fi.name }
func (fi *memFileInfo) Size() int64         { return fi.size }
func (fi *memFileInfo) Mode() iofs.FileMode { return fi.mode }
func (fi *memFileInfo) ModTime() time.Time  { return fi.modTime }
func (fi *memFileInfo) IsDir() bool         { return false }
func (fi *memFileInfo) Sys() any            { return nil }
