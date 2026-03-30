package fs

import (
	"errors"
	iofs "io/fs"
	"path"
	"time"
)

// TreeFile is the interface that wraps the two methods TreeFS needs from a file.
// Stat is called on demand to produce FileInfo; it may be called multiple times.
// Open is called on each Open to produce a fresh, independent fs.File.
// Callers may implement richer interfaces on their TreeFile types; use Lookup to retrieve them.
type TreeFile interface {
	Stat() (iofs.FileInfo, error)
	Open() (iofs.File, error)
}

// TreeFS is a read-only fs.FS where each file is backed by a caller-supplied TreeFile.
// Call Add to register files; intermediate directories are synthesised automatically.
type TreeFS struct {
	tree *Tree[TreeFile]
}

// NewTreeFS returns an empty TreeFS.
func NewTreeFS() *TreeFS {
	return &TreeFS{tree: NewTree[TreeFile]()}
}

// Add registers a regular file at fpath backed by file. Directories cannot be added
// directly; any intermediate directories in fpath are synthesised automatically.
// Returns an error if the path is invalid or a file already exists at that path.
func (t *TreeFS) Add(fpath string, file TreeFile) error {
	return t.tree.Add(fpath, file)
}

// Lookup returns the TreeFile registered at fpath, allowing callers to access
// any additional methods their implementation provides beyond the TreeFile interface.
// Returns an error if the path is invalid, does not exist, or refers to a directory.
func (t *TreeFS) Lookup(fpath string) (TreeFile, error) {
	file, isLeaf, err := t.resolve("lookup", fpath)
	if err != nil {
		return nil, err
	}
	if !isLeaf {
		return nil, &iofs.PathError{Op: "lookup", Path: fpath, Err: errors.New("is a directory")}
	}
	return file, nil
}

// Open implements fs.FS.
func (t *TreeFS) Open(name string) (iofs.File, error) {
	file, isLeaf, err := t.resolve("open", name)
	if err != nil {
		return nil, err
	}
	if !isLeaf {
		children, _ := t.tree.Children(name)
		return &treeDirFile{name: path.Base(name), entries: treeEntries(children)}, nil
	}
	return file.Open()
}

// Stat implements fs.StatFS.
func (t *TreeFS) Stat(name string) (iofs.FileInfo, error) {
	file, isLeaf, err := t.resolve("stat", name)
	if err != nil {
		return nil, err
	}
	if !isLeaf {
		return &treeDirInfo{name: path.Base(name)}, nil
	}
	return file.Stat()
}

// ReadDir implements fs.ReadDirFS.
func (t *TreeFS) ReadDir(name string) ([]iofs.DirEntry, error) {
	_, isLeaf, err := t.resolve("readdir", name)
	if err != nil {
		return nil, err
	}
	if isLeaf {
		return nil, &iofs.PathError{Op: "readdir", Path: name, Err: errors.New("not a directory")}
	}
	children, _ := t.tree.Children(name)
	return treeEntries(children), nil
}

// Update replaces the TreeFile at fpath. Returns an error if the path is
// invalid, does not exist, or refers to a directory.
func (t *TreeFS) Update(fpath string, file TreeFile) error {
	_, isLeaf, err := t.resolve("update", fpath)
	if err != nil {
		return err
	}
	if !isLeaf {
		return &iofs.PathError{Op: "update", Path: fpath, Err: errors.New("is a directory")}
	}
	return t.tree.Update(fpath, file)
}

// Remove deletes the file at fpath, pruning any synthesised directories that
// become empty as a result. Returns an error if the path is invalid, does not
// exist, or refers to a directory.
//
// Calling Remove while a WalkDir is active gives no guarantee about
// whether the removed file will be traversed or not.
func (t *TreeFS) Remove(fpath string) error {
	_, isLeaf, err := t.resolve("remove", fpath)
	if err != nil {
		return err
	}
	if !isLeaf {
		return &iofs.PathError{Op: "remove", Path: fpath, Err: errors.New("is a directory")}
	}
	return t.tree.Remove(fpath)
}

// resolve validates name and looks it up in the tree, wrapping errors in PathError.
// For directory nodes file is nil; callers must check isLeaf before using file.
func (t *TreeFS) resolve(op, name string) (file TreeFile, isLeaf bool, err error) {
	if !iofs.ValidPath(name) {
		return nil, false, &iofs.PathError{Op: op, Path: name, Err: iofs.ErrInvalid}
	}
	v, isLeaf, ok := t.tree.Get(name)
	if !ok {
		return nil, false, &iofs.PathError{Op: op, Path: name, Err: iofs.ErrNotExist}
	}
	return v, isLeaf, nil
}

// -- fs.File for directories --

type treeDirFile struct {
	name    string
	entries []iofs.DirEntry
	offset  int
}

func (d *treeDirFile) Stat() (iofs.FileInfo, error) { return &treeDirInfo{name: d.name}, nil }
func (d *treeDirFile) Read([]byte) (int, error) {
	return 0, &iofs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}
func (d *treeDirFile) Close() error { return nil }

func (d *treeDirFile) ReadDir(n int) ([]iofs.DirEntry, error) {
	remaining := len(d.entries) - d.offset
	if n <= 0 {
		entries := d.entries[d.offset:]
		d.offset = len(d.entries)
		return entries, nil
	}
	if remaining == 0 {
		return nil, errEOF
	}
	if n > remaining {
		n = remaining
	}
	entries := d.entries[d.offset : d.offset+n]
	d.offset += n
	return entries, nil
}

func treeEntries(children []Entry[TreeFile]) []iofs.DirEntry {
	entries := make([]iofs.DirEntry, len(children))
	for i, e := range children {
		if e.IsLeaf {
			entries[i] = &treeFileEntry{name: e.Name, file: e.Value}
		} else {
			entries[i] = &treeDirEntry{name: e.Name}
		}
	}
	return entries
}

// -- FileInfo for directories --

type treeDirInfo struct{ name string }

func (di *treeDirInfo) Name() string        { return di.name }
func (di *treeDirInfo) Size() int64         { return 0 }
func (di *treeDirInfo) Mode() iofs.FileMode { return iofs.ModeDir | 0o755 }
func (di *treeDirInfo) ModTime() time.Time  { return time.Time{} }
func (di *treeDirInfo) IsDir() bool         { return true }
func (di *treeDirInfo) Sys() any            { return nil }

// -- DirEntry --

type treeDirEntry struct{ name string }

func (e *treeDirEntry) Name() string                 { return e.name }
func (e *treeDirEntry) IsDir() bool                  { return true }
func (e *treeDirEntry) Type() iofs.FileMode          { return iofs.ModeDir }
func (e *treeDirEntry) Info() (iofs.FileInfo, error) { return &treeDirInfo{name: e.name}, nil }

type treeFileEntry struct {
	name string
	file TreeFile
}

func (e *treeFileEntry) Name() string { return e.name }
func (e *treeFileEntry) IsDir() bool  { return false }
func (e *treeFileEntry) Type() iofs.FileMode {
	fi, err := e.file.Stat()
	if err != nil {
		return 0
	}
	return fi.Mode().Type()
}
func (e *treeFileEntry) Info() (iofs.FileInfo, error) { return e.file.Stat() }
