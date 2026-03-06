package fs

import (
	"errors"
	iofs "io/fs"
	"path"
	"sort"
	"strings"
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
	root *treeNode
}

// NewTreeFS returns an empty TreeFS.
func NewTreeFS() *TreeFS {
	return &TreeFS{root: &treeNode{children: make(map[string]*treeNode)}}
}

// Add registers a regular file at fpath backed by file. Directories cannot be added
// directly; any intermediate directories in fpath are synthesised automatically.
// Returns an error if the path is invalid or a file already exists at that path.
func (t *TreeFS) Add(fpath string, file TreeFile) error {
	if !iofs.ValidPath(fpath) || fpath == "." {
		return errors.New("fs: invalid path: " + fpath)
	}
	cur := t.root
	var name string
	for part := range strings.SplitSeq(fpath, "/") {
		if name != "" {
			child, ok := cur.children[name]
			if !ok {
				child = &treeNode{children: make(map[string]*treeNode)}
				cur.children[name] = child
			} else if !child.isDir() {
				return errors.New("fs: not a directory: " + name)
			}
			cur = child
		}
		name = part
	}
	if _, ok := cur.children[name]; ok {
		return errors.New("fs: already exists: " + fpath)
	}
	cur.children[name] = &treeNode{file: file}
	return nil
}

// Lookup returns the TreeFile registered at fpath, allowing callers to access
// any additional methods their implementation provides beyond the TreeFile interface.
// Returns an error if the path is invalid, does not exist, or refers to a directory.
func (t *TreeFS) Lookup(fpath string) (TreeFile, error) {
	node, err := t.resolve("lookup", fpath)
	if err != nil {
		return nil, err
	}
	if node.isDir() {
		return nil, &iofs.PathError{Op: "lookup", Path: fpath, Err: errors.New("is a directory")}
	}
	return node.file, nil
}

// Open implements fs.FS.
func (t *TreeFS) Open(name string) (iofs.File, error) {
	node, err := t.resolve("open", name)
	if err != nil {
		return nil, err
	}
	if node.isDir() {
		return &treeDirFile{name: path.Base(name), node: node}, nil
	}
	return node.file.Open()
}

// Stat implements fs.StatFS.
func (t *TreeFS) Stat(name string) (iofs.FileInfo, error) {
	node, err := t.resolve("stat", name)
	if err != nil {
		return nil, err
	}
	if node.isDir() {
		return &treeDirInfo{name: path.Base(name)}, nil
	}
	return node.file.Stat()
}

// ReadDir implements fs.ReadDirFS.
func (t *TreeFS) ReadDir(name string) ([]iofs.DirEntry, error) {
	node, err := t.resolve("readdir", name)
	if err != nil {
		return nil, err
	}
	if !node.isDir() {
		return nil, &iofs.PathError{Op: "readdir", Path: name, Err: errors.New("not a directory")}
	}
	names := make([]string, 0, len(node.children))
	for n := range node.children {
		names = append(names, n)
	}
	sort.Strings(names)
	entries := make([]iofs.DirEntry, len(names))
	for i, n := range names {
		entries[i] = treeEntryFromNode(n, node.children[n])
	}
	return entries, nil
}

func (t *TreeFS) resolve(op, name string) (*treeNode, error) {
	if !iofs.ValidPath(name) {
		return nil, &iofs.PathError{Op: op, Path: name, Err: iofs.ErrInvalid}
	}
	node, err := t.lookup(name)
	if err != nil {
		return nil, &iofs.PathError{Op: op, Path: name, Err: err}
	}
	return node, nil
}

func (t *TreeFS) lookup(name string) (*treeNode, error) {
	if name == "." {
		return t.root, nil
	}
	cur := t.root
	for part := range strings.SplitSeq(name, "/") {
		child, ok := cur.children[part]
		if !ok {
			return nil, iofs.ErrNotExist
		}
		cur = child
	}
	return cur, nil
}

// -- internal tree --

type treeNode struct {
	file     TreeFile               // non-nil iff file
	children map[string]*treeNode  // non-nil iff dir
}

func (n *treeNode) isDir() bool { return n.children != nil }

// -- fs.File for directories --

type treeDirFile struct {
	name    string
	node    *treeNode
	entries []iofs.DirEntry
	offset  int
}

func (d *treeDirFile) Stat() (iofs.FileInfo, error) { return &treeDirInfo{name: d.name}, nil }
func (d *treeDirFile) Read([]byte) (int, error) {
	return 0, &iofs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}
func (d *treeDirFile) Close() error { return nil }

func (d *treeDirFile) ReadDir(n int) ([]iofs.DirEntry, error) {
	if d.entries == nil {
		names := make([]string, 0, len(d.node.children))
		for name := range d.node.children {
			names = append(names, name)
		}
		sort.Strings(names)
		d.entries = make([]iofs.DirEntry, len(names))
		for i, name := range names {
			d.entries[i] = treeEntryFromNode(name, d.node.children[name])
		}
	}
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

func treeEntryFromNode(name string, node *treeNode) iofs.DirEntry {
	if node.isDir() {
		return &treeDirEntry{name: name}
	}
	return &treeFileEntry{name: name, file: node.file}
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

func (e *treeDirEntry) Name() string                { return e.name }
func (e *treeDirEntry) IsDir() bool                 { return true }
func (e *treeDirEntry) Type() iofs.FileMode         { return iofs.ModeDir }
func (e *treeDirEntry) Info() (iofs.FileInfo, error) { return &treeDirInfo{name: e.name}, nil }

type treeFileEntry struct {
	name string
	file TreeFile
}

func (e *treeFileEntry) Name() string  { return e.name }
func (e *treeFileEntry) IsDir() bool   { return false }
func (e *treeFileEntry) Type() iofs.FileMode {
	fi, err := e.file.Stat()
	if err != nil {
		return 0
	}
	return fi.Mode().Type()
}
func (e *treeFileEntry) Info() (iofs.FileInfo, error) { return e.file.Stat() }
