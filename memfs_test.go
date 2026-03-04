package fs_test

import (
	"errors"
	"io"
	iofs "io/fs"
	"testing"
	"testing/fstest"

	"github.com/mnehpets/fs"
)

func TestMemFS_FSTestSuite(t *testing.T) {
	m := fs.NewMemFS()
	must(t, m.Add("file.txt", []byte("hello"), 0o644))
	must(t, m.Add("dir/a.txt", []byte("a"), 0o644))
	must(t, m.Add("dir/b.txt", []byte("b"), 0o644))
	must(t, m.Add("dir/sub/c.txt", []byte("c"), 0o644))

	if err := fstest.TestFS(m, "file.txt", "dir/a.txt", "dir/b.txt", "dir/sub/c.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestMemFS_Add_InvalidPath(t *testing.T) {
	m := fs.NewMemFS()
	for _, p := range []string{".", "/abs", "../escape", ""} {
		if err := m.Add(p, nil, 0o644); err == nil {
			t.Errorf("Add(%q): expected error", p)
		}
	}
}

func TestMemFS_Add_Duplicate(t *testing.T) {
	m := fs.NewMemFS()
	must(t, m.Add("a.txt", []byte("x"), 0o644))
	if err := m.Add("a.txt", []byte("y"), 0o644); err == nil {
		t.Fatal("expected error on duplicate Add")
	}
}

func TestMemFS_ReadFile(t *testing.T) {
	m := fs.NewMemFS()
	must(t, m.Add("hello.txt", []byte("world"), 0o644))

	f, err := m.Open("hello.txt")
	must(t, err)
	defer f.Close()

	data, err := io.ReadAll(f)
	must(t, err)
	if string(data) != "world" {
		t.Fatalf("got %q, want %q", data, "world")
	}
}

func TestMemFS_ReadDir_Sorted(t *testing.T) {
	m := fs.NewMemFS()
	must(t, m.Add("z.txt", nil, 0o644))
	must(t, m.Add("a.txt", nil, 0o644))
	must(t, m.Add("m.txt", nil, 0o644))

	entries, err := iofs.ReadDir(m, ".")
	must(t, err)

	want := []string{"a.txt", "m.txt", "z.txt"}
	if len(entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(entries), len(want))
	}
	for i, e := range entries {
		if e.Name() != want[i] {
			t.Errorf("entry[%d] = %q, want %q", i, e.Name(), want[i])
		}
	}
}

func TestMemFS_Open_NotExist(t *testing.T) {
	m := fs.NewMemFS()
	_, err := m.Open("nope.txt")
	if !errors.Is(err, iofs.ErrNotExist) {
		t.Fatalf("expected ErrNotExist, got %v", err)
	}
}

func TestMemFS_IndependentOpens(t *testing.T) {
	m := fs.NewMemFS()
	must(t, m.Add("f.txt", []byte("hello"), 0o644))

	f1, err := m.Open("f.txt")
	must(t, err)
	f2, err := m.Open("f.txt")
	must(t, err)
	defer f1.Close()
	defer f2.Close()

	// Advance f1 past the first byte.
	buf := make([]byte, 1)
	_, err = f1.Read(buf)
	must(t, err)

	// f2 should still read from the beginning.
	got, err := io.ReadAll(f2)
	must(t, err)
	if string(got) != "hello" {
		t.Errorf("f2 got %q, want %q", got, "hello")
	}
}
