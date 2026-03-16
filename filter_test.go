package fs_test

import (
	"errors"
	"io"
	iofs "io/fs"
	"testing"
	"testing/fstest"

	"github.com/mnehpets/fs"
)

// base returns a simple MemFS for filter tests.
func base(t *testing.T) *fs.MemFS {
	t.Helper()
	m := fs.NewMemFS()
	must(t, m.Add("visible.txt", []byte("v"), 0o644))
	must(t, m.Add(".hidden", []byte("h"), 0o644))
	must(t, m.Add("dir/visible.txt", []byte("v"), 0o644))
	must(t, m.Add("dir/.hidden", []byte("h"), 0o644))
	must(t, m.Add("notes.tmp", []byte("t"), 0o644))
	return m
}

func TestFilterFS_FSTestSuite(t *testing.T) {
	f := fs.NewFilterFS(base(t), fs.WithDotfiles(fs.Disallowed))
	if err := fstest.TestFS(f, "visible.txt", "dir/visible.txt", "notes.tmp"); err != nil {
		t.Fatal(err)
	}
}

func TestFilterFS_Dotfiles_Disallowed(t *testing.T) {
	f := fs.NewFilterFS(base(t), fs.WithDotfiles(fs.Disallowed))

	if _, err := f.Open(".hidden"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Open(.hidden): expected ErrNotExist, got %v", err)
	}
	if _, err := f.Open("dir/.hidden"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Open(dir/.hidden): expected ErrNotExist, got %v", err)
	}
	// visible files unaffected
	if _, err := f.Open("visible.txt"); err != nil {
		t.Errorf("Open(visible.txt): unexpected error: %v", err)
	}
}

func TestFilterFS_Dotfiles_Unlisted(t *testing.T) {
	f := fs.NewFilterFS(base(t), fs.WithDotfiles(fs.Unlisted))

	// openable
	if _, err := f.Open(".hidden"); err != nil {
		t.Errorf("Open(.hidden): unexpected error: %v", err)
	}
	// not in ReadDir
	entries, err := iofs.ReadDir(f, ".")
	must(t, err)
	for _, e := range entries {
		if e.Name() == ".hidden" {
			t.Error("ReadDir: .hidden should be unlisted")
		}
	}
}

func TestFilterFS_Glob_Disallowed(t *testing.T) {
	opt, err := fs.WithGlob("*.tmp", fs.Disallowed)
	must(t, err)
	f := fs.NewFilterFS(base(t), opt)

	if _, err := f.Open("notes.tmp"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Open(notes.tmp): expected ErrNotExist, got %v", err)
	}
	if _, err := f.Open("visible.txt"); err != nil {
		t.Errorf("Open(visible.txt): unexpected error: %v", err)
	}
}

func TestFilterFS_Glob_InvalidPattern(t *testing.T) {
	if _, err := fs.WithGlob("[bad", fs.Disallowed); err == nil {
		t.Fatal("expected error for invalid glob pattern")
	}
}

func TestFilterFS_ReadDir_HidesDisallowed(t *testing.T) {
	opt, err := fs.WithGlob("*.tmp", fs.Disallowed)
	must(t, err)
	f := fs.NewFilterFS(base(t), opt)

	entries, err := iofs.ReadDir(f, ".")
	must(t, err)
	for _, e := range entries {
		if e.Name() == "notes.tmp" {
			t.Error("ReadDir: notes.tmp should not appear")
		}
	}
}

func TestFilterFS_MultipleRules(t *testing.T) {
	opt, err := fs.WithGlob("*.tmp", fs.Disallowed)
	must(t, err)
	f := fs.NewFilterFS(base(t),
		fs.WithDotfiles(fs.Unlisted),
		opt,
	)

	// .hidden: unlisted (openable, not in ReadDir)
	if _, err := f.Open(".hidden"); err != nil {
		t.Errorf("Open(.hidden): unexpected error: %v", err)
	}
	// notes.tmp: disallowed
	if _, err := f.Open("notes.tmp"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Open(notes.tmp): expected ErrNotExist, got %v", err)
	}
	// ReadDir shows neither
	entries, err := iofs.ReadDir(f, ".")
	must(t, err)
	for _, e := range entries {
		if e.Name() == ".hidden" || e.Name() == "notes.tmp" {
			t.Errorf("ReadDir: %q should not appear", e.Name())
		}
	}
}

// symlinkFS wraps an fs.FS and reports specific paths as symlinks via Lstat,
// implementing fs.ReadLinkFS so that WithSymlinks rules can fire.
type symlinkFS struct {
	iofs.FS
	symlinks map[string]bool
}

func (s *symlinkFS) ReadLink(name string) (string, error) {
	if s.symlinks[name] {
		return name, nil
	}
	return "", &iofs.PathError{Op: "readlink", Path: name, Err: iofs.ErrInvalid}
}

func (s *symlinkFS) Lstat(name string) (iofs.FileInfo, error) {
	fi, err := iofs.Stat(s.FS, name)
	if err != nil {
		return nil, err
	}
	if s.symlinks[name] {
		return symlinkFileInfo{fi}, nil
	}
	return fi, nil
}

type symlinkFileInfo struct{ iofs.FileInfo }

func (symlinkFileInfo) Mode() iofs.FileMode { return iofs.ModeSymlink | 0o777 }

func TestFilterFS_Symlinks_Disallowed(t *testing.T) {
	sfs := &symlinkFS{FS: base(t), symlinks: map[string]bool{"visible.txt": true}}
	f := fs.NewFilterFS(sfs, fs.WithSymlinks(fs.Disallowed))

	if _, err := f.Open("visible.txt"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Open(visible.txt): expected ErrNotExist, got %v", err)
	}
	// non-symlink unaffected
	if _, err := f.Open("notes.tmp"); err != nil {
		t.Errorf("Open(notes.tmp): unexpected error: %v", err)
	}
}

func TestFilterFS_Symlinks_Unlisted(t *testing.T) {
	sfs := &symlinkFS{FS: base(t), symlinks: map[string]bool{"visible.txt": true}}
	f := fs.NewFilterFS(sfs, fs.WithSymlinks(fs.Unlisted))

	// openable
	if _, err := f.Open("visible.txt"); err != nil {
		t.Errorf("Open(visible.txt): unexpected error: %v", err)
	}
	// not in ReadDir
	entries, err := iofs.ReadDir(f, ".")
	must(t, err)
	for _, e := range entries {
		if e.Name() == "visible.txt" {
			t.Error("ReadDir: visible.txt (symlink) should be unlisted")
		}
	}
}

func TestFilterFS_Symlinks_NoReadLinkFS(t *testing.T) {
	// MemFS does not implement ReadLinkFS; WithSymlinks should have no effect.
	f := fs.NewFilterFS(base(t), fs.WithSymlinks(fs.Disallowed))
	if _, err := f.Open("visible.txt"); err != nil {
		t.Errorf("Open(visible.txt): unexpected error: %v", err)
	}
}

func TestFilterFS_Seek(t *testing.T) {
	f := fs.NewFilterFS(base(t))
	file, err := f.Open("visible.txt")
	must(t, err)
	defer file.Close()

	rs, ok := file.(io.ReadSeeker)
	if !ok {
		t.Fatal("filteredFile does not implement io.ReadSeeker")
	}
	// Read all content, then seek back to start and read again.
	first, err := io.ReadAll(rs)
	must(t, err)
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	second, err := io.ReadAll(rs)
	must(t, err)
	if string(first) != string(second) {
		t.Errorf("content mismatch after seek: %q vs %q", first, second)
	}
}

// noSeekFile wraps an fs.File and removes io.Seeker.
type noSeekFile struct{ iofs.File }

// noSeekFS wraps an fs.FS and returns noSeekFile from Open.
type noSeekFS struct{ iofs.FS }

func (ns noSeekFS) Open(name string) (iofs.File, error) {
	f, err := ns.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return noSeekFile{f}, nil
}

func TestFilterFS_Seek_Unsupported(t *testing.T) {
	f := fs.NewFilterFS(noSeekFS{base(t)})
	file, err := f.Open("visible.txt")
	must(t, err)
	defer file.Close()

	if s, ok := file.(io.Seeker); ok {
		_, err := s.Seek(0, io.SeekStart)
		if !errors.Is(err, iofs.ErrInvalid) {
			t.Errorf("Seek on non-seeker: expected ErrInvalid, got %v", err)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
