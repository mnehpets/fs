package fs_test

import (
	"bytes"
	"errors"
	"io"
	iofs "io/fs"
	"path"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mnehpets/fs"
)

// ttFile is a minimal fs.File backed by a []byte, for use in TreeFS tests.
type ttFile struct {
	info *ttInfo
	r    *bytes.Reader
}

type ttInfo struct {
	name string
	size int64
}

func newTTFile(name string, data []byte) *ttFile {
	return &ttFile{
		info: &ttInfo{name: name, size: int64(len(data))},
		r:    bytes.NewReader(data),
	}
}

func (f *ttFile) Stat() (iofs.FileInfo, error) { return f.info, nil }
func (f *ttFile) Read(b []byte) (int, error)   { return f.r.Read(b) }
func (f *ttFile) Close() error                 { return nil }

func (fi *ttInfo) Name() string        { return fi.name }
func (fi *ttInfo) Size() int64         { return fi.size }
func (fi *ttInfo) Mode() iofs.FileMode { return 0o644 }
func (fi *ttInfo) ModTime() time.Time  { return time.Time{} }
func (fi *ttInfo) IsDir() bool         { return false }
func (fi *ttInfo) Sys() any            { return nil }

// funcTreeFile adapts two functions to the fs.TreeFile interface, for use in tests.
type funcTreeFile struct {
	stat func() (iofs.FileInfo, error)
	open func() (iofs.File, error)
}

func (f *funcTreeFile) Stat() (iofs.FileInfo, error) { return f.stat() }
func (f *funcTreeFile) Open() (iofs.File, error)     { return f.open() }

// addTT adds a static file to tree for use in tests.
func addTT(t *testing.T, tree *fs.TreeFS, fpath, content string) {
	t.Helper()
	data := []byte(content)
	name := path.Base(fpath)
	info := &ttInfo{name: name, size: int64(len(data))}
	err := tree.Add(fpath, &funcTreeFile{
		stat: func() (iofs.FileInfo, error) { return info, nil },
		open: func() (iofs.File, error) { return newTTFile(name, data), nil },
	})
	must(t, err)
}

func TestTreeFS_FSTestSuite(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "file.txt", "hello")
	addTT(t, tree, "dir/a.txt", "a")
	addTT(t, tree, "dir/b.txt", "b")
	addTT(t, tree, "dir/sub/c.txt", "c")

	if err := fstest.TestFS(tree, "file.txt", "dir/a.txt", "dir/b.txt", "dir/sub/c.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestTreeFS_Add_InvalidPath(t *testing.T) {
	tree := fs.NewTreeFS()
	for _, p := range []string{
		".",          // root itself
		"",           // empty
		"/abs",       // absolute
		"..",         // dotdot at root
		"../escape",  // dotdot traversal
		"./a",        // leading dot component
		"a/.",        // trailing dot component
		"a/..",       // trailing dotdot component
		"a/./b",      // dot in middle
		"a/../b",     // dotdot in middle
	} {
		if err := tree.Add(p, nil); err == nil {
			t.Errorf("Add(%q): expected error", p)
		}
	}
}

func TestTreeFS_DotPaths_ReadOps(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "a/b.txt", "x")

	dodgy := []string{
		"..",
		"../a",
		"./a",
		"a/.",
		"a/..",
		"a/./b.txt",
		"a/../a/b.txt",
	}
	for _, p := range dodgy {
		if _, err := tree.Open(p); !errors.Is(err, iofs.ErrInvalid) {
			t.Errorf("Open(%q): expected ErrInvalid, got %v", p, err)
		}
		if _, err := tree.Stat(p); !errors.Is(err, iofs.ErrInvalid) {
			t.Errorf("Stat(%q): expected ErrInvalid, got %v", p, err)
		}
		if _, err := tree.ReadDir(p); !errors.Is(err, iofs.ErrInvalid) {
			t.Errorf("ReadDir(%q): expected ErrInvalid, got %v", p, err)
		}
		if _, err := tree.Lookup(p); !errors.Is(err, iofs.ErrInvalid) {
			t.Errorf("Lookup(%q): expected ErrInvalid, got %v", p, err)
		}
	}
}

func TestTreeFS_Add_Duplicate(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "f.txt", "a")
	if err := tree.Add("f.txt", nil); err == nil {
		t.Error("Add duplicate: expected error")
	}
}

func TestTreeFS_Stat_File(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "f.txt", "hello")
	fi, err := tree.Stat("f.txt")
	must(t, err)
	if fi.Name() != "f.txt" {
		t.Errorf("Stat name = %q, want %q", fi.Name(), "f.txt")
	}
	if fi.Size() != 5 {
		t.Errorf("Stat size = %d, want 5", fi.Size())
	}
}

func TestTreeFS_Stat_Dir(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "dir/f.txt", "x")
	fi, err := tree.Stat("dir")
	must(t, err)
	if !fi.IsDir() {
		t.Error("Stat dir: expected IsDir true")
	}
}

func TestTreeFS_Stat_NotExist(t *testing.T) {
	tree := fs.NewTreeFS()
	if _, err := tree.Stat("nope.txt"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Stat missing: expected ErrNotExist, got %v", err)
	}
}

func TestTreeFS_ReadDir_Direct(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "z.txt", "z")
	addTT(t, tree, "a.txt", "a")
	addTT(t, tree, "m.txt", "m")
	entries, err := tree.ReadDir(".")
	must(t, err)
	want := []string{"a.txt", "m.txt", "z.txt"}
	if len(entries) != len(want) {
		t.Fatalf("ReadDir: got %d entries, want %d", len(entries), len(want))
	}
	for i, e := range entries {
		if e.Name() != want[i] {
			t.Errorf("entry[%d] = %q, want %q", i, e.Name(), want[i])
		}
	}
}

func TestTreeFS_ReadDir_OnFile(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "f.txt", "x")
	if _, err := tree.ReadDir("f.txt"); err == nil {
		t.Error("ReadDir on file: expected error")
	}
}

func TestTreeFS_StatFuncError(t *testing.T) {
	tree := fs.NewTreeFS()
	sentinel := errors.New("stat failed")
	must(t, tree.Add("f.txt", &funcTreeFile{
		stat: func() (iofs.FileInfo, error) { return nil, sentinel },
		open: func() (iofs.File, error) { return newTTFile("f.txt", nil), nil },
	}))

	// Stat propagates the error.
	if _, err := tree.Stat("f.txt"); !errors.Is(err, sentinel) {
		t.Errorf("Stat: expected sentinel error, got %v", err)
	}
	// DirEntry.Info() propagates it too.
	entries, err := tree.ReadDir(".")
	must(t, err)
	if _, err := entries[0].Info(); !errors.Is(err, sentinel) {
		t.Errorf("DirEntry.Info: expected sentinel error, got %v", err)
	}
}

func TestTreeFS_OpenFuncError(t *testing.T) {
	tree := fs.NewTreeFS()
	sentinel := errors.New("open failed")
	info := &ttInfo{name: "f.txt", size: 0}
	must(t, tree.Add("f.txt", &funcTreeFile{
		stat: func() (iofs.FileInfo, error) { return info, nil },
		open: func() (iofs.File, error) { return nil, sentinel },
	}))
	if _, err := tree.Open("f.txt"); !errors.Is(err, sentinel) {
		t.Errorf("Open: expected sentinel error, got %v", err)
	}
}

func TestTreeFS_OpenerCalledPerOpen(t *testing.T) {
	tree := fs.NewTreeFS()
	data := []byte("hello")
	calls := 0
	info := &ttInfo{name: "f.txt", size: int64(len(data))}
	must(t, tree.Add("f.txt", &funcTreeFile{
		stat: func() (iofs.FileInfo, error) { return info, nil },
		open: func() (iofs.File, error) {
			calls++
			return newTTFile("f.txt", data), nil
		},
	}))

	f1, err := tree.Open("f.txt")
	must(t, err)
	f2, err := tree.Open("f.txt")
	must(t, err)
	defer f1.Close()
	defer f2.Close()

	if calls != 2 {
		t.Errorf("expected 2 opener calls, got %d", calls)
	}

	// Advance f1; f2 should still read from the beginning.
	buf := make([]byte, 1)
	_, err = f1.Read(buf)
	must(t, err)
	got, err := io.ReadAll(f2)
	must(t, err)
	if string(got) != "hello" {
		t.Errorf("f2 got %q, want %q", got, "hello")
	}
}

func TestTreeFS_Update(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "f.txt", "original")

	newInfo := &ttInfo{name: "f.txt", size: 7}
	newFile := &funcTreeFile{
		stat: func() (iofs.FileInfo, error) { return newInfo, nil },
		open: func() (iofs.File, error) { return newTTFile("f.txt", []byte("updated")), nil },
	}
	must(t, tree.Update("f.txt", newFile))

	got, err := tree.Lookup("f.txt")
	must(t, err)
	if got != newFile {
		t.Error("Update: Lookup returned wrong TreeFile")
	}
}

func TestTreeFS_Update_Dir(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "dir/f.txt", "x")
	if err := tree.Update("dir", nil); err == nil {
		t.Error("Update dir: expected error")
	}
}

func TestTreeFS_Update_NotExist(t *testing.T) {
	tree := fs.NewTreeFS()
	if err := tree.Update("nope.txt", nil); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Update missing: want ErrNotExist, got %v", err)
	}
}

func TestTreeFS_Remove(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "f.txt", "hello")
	addTT(t, tree, "dir/g.txt", "world")

	must(t, tree.Remove("f.txt"))
	if _, err := tree.Open("f.txt"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("after Remove: Open want ErrNotExist, got %v", err)
	}

	// dir/g.txt untouched
	if _, err := tree.Open("dir/g.txt"); err != nil {
		t.Errorf("after Remove: unrelated file should still be open-able: %v", err)
	}
}

func TestTreeFS_Remove_PrunesDir(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "dir/f.txt", "x")

	must(t, tree.Remove("dir/f.txt"))
	if _, err := tree.Stat("dir"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("after Remove: pruned dir should not exist, got %v", err)
	}
}

func TestTreeFS_Remove_Dir(t *testing.T) {
	tree := fs.NewTreeFS()
	addTT(t, tree, "dir/f.txt", "x")
	if err := tree.Remove("dir"); err == nil {
		t.Error("Remove dir: expected error")
	}
}

func TestTreeFS_Remove_NotExist(t *testing.T) {
	tree := fs.NewTreeFS()
	if err := tree.Remove("nope.txt"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Remove missing: want ErrNotExist, got %v", err)
	}
}

func TestTreeFS_Remove_InvalidPath(t *testing.T) {
	tree := fs.NewTreeFS()
	if err := tree.Remove("../escape"); !errors.Is(err, iofs.ErrInvalid) {
		t.Errorf("Remove invalid: want ErrInvalid, got %v", err)
	}
}

func TestTreeFS_Lookup(t *testing.T) {
	tree := fs.NewTreeFS()

	// Lookup returns the exact TreeFile that was registered.
	tf := &funcTreeFile{
		stat: func() (iofs.FileInfo, error) { return &ttInfo{name: "f.txt"}, nil },
		open: func() (iofs.File, error) { return newTTFile("f.txt", nil), nil },
	}
	must(t, tree.Add("f.txt", tf))
	got, err := tree.Lookup("f.txt")
	must(t, err)
	if got != tf {
		t.Error("Lookup: returned different TreeFile than registered")
	}

	// Lookup on a synthesised directory returns an error.
	addTT(t, tree, "dir/g.txt", "x")
	if _, err := tree.Lookup("dir"); err == nil {
		t.Error("Lookup dir: expected error")
	}

	// Lookup on a missing path returns ErrNotExist.
	if _, err := tree.Lookup("nope.txt"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Lookup missing: expected ErrNotExist, got %v", err)
	}
}
