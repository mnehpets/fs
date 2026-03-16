package fs

import (
	"io"
	iofs "io/fs"
	"path"
	"strings"
	"sync"
)

// FilterMode controls how a FilterFS treats a file.
// Zero means the rule does not apply.
type FilterMode int

const (
	// Disallowed causes Open to return an error for matching files,
	// making them appear non-existent.
	Disallowed FilterMode = iota + 1
	// Unlisted hides matching files from ReadDir results but still allows Open.
	Unlisted
)

// FilterRule classifies a file by its path relative to the root of the filesystem
// and a lazy stat function. stat calls Lstat on the underlying FS; it is memoised
// and only invoked if the rule needs it. If the underlying FS does not implement
// fs.ReadLinkFS, stat returns (nil, nil).
// It returns the applicable FilterMode, or 0 if the rule does not apply.
type FilterRule func(path string, stat func() (iofs.FileInfo, error)) (FilterMode, error)

// FilterFS wraps an fs.FS to hide or block files based on rules.
type FilterFS struct {
	base  iofs.FS
	rules []FilterRule
}

// FilterOption configures a FilterFS.
type FilterOption func(*FilterFS)

// WithRule adds a custom FilterRule.
func WithRule(r FilterRule) FilterOption {
	return func(f *FilterFS) {
		f.rules = append(f.rules, r)
	}
}

// WithDotfiles applies mode to files whose base name begins with ".".
func WithDotfiles(mode FilterMode) FilterOption {
	return WithRule(func(p string, _ func() (iofs.FileInfo, error)) (FilterMode, error) {
		base := path.Base(p)
		if base != "." && strings.HasPrefix(base, ".") {
			return mode, nil
		}
		return 0, nil
	})
}

// WithSymlinks applies mode to symbolic links.
// Has no effect if the underlying fs.FS does not implement fs.ReadLinkFS.
func WithSymlinks(mode FilterMode) FilterOption {
	return WithRule(func(_ string, stat func() (iofs.FileInfo, error)) (FilterMode, error) {
		fi, err := stat()
		if err != nil {
			return 0, err
		}
		if fi == nil || fi.Mode()&iofs.ModeSymlink == 0 {
			return 0, nil
		}
		return mode, nil
	})
}

// WithGlob applies mode to files whose path (relative to the root of the filesystem)
// matches pattern. Use path.Base to match only the base name component.
// Returns an error if pattern is not a valid path.Match pattern.
func WithGlob(pattern string, mode FilterMode) (FilterOption, error) {
	// Validate the pattern.
	if _, err := path.Match(pattern, ""); err != nil {
		return nil, err
	}
	return WithRule(func(p string, _ func() (iofs.FileInfo, error)) (FilterMode, error) {
		matched, err := path.Match(pattern, p)
		if err != nil || !matched {
			return 0, err
		}
		return mode, nil
	}), nil
}

// NewFilterFS wraps base with the given filter options.
func NewFilterFS(base iofs.FS, opts ...FilterOption) *FilterFS {
	f := &FilterFS{base: base}
	for _, opt := range opts {
		opt(f)
	}
	return f
}

// lazyStat returns a memoised Lstat function for name in f.base.
// If f.base does not implement fs.ReadLinkFS, the returned func returns (nil, nil).
// The cached value lives only for the duration of the single modeFor call that
// created it; each call to modeFor creates a fresh lazyStat, so there is no
// risk of rules observing stale metadata across separate Open or ReadDir calls.
func (f *FilterFS) lazyStat(name string) func() (iofs.FileInfo, error) {
	return sync.OnceValues(func() (iofs.FileInfo, error) {
		rl, ok := f.base.(iofs.ReadLinkFS)
		if !ok {
			return nil, nil
		}
		return rl.Lstat(name)
	})
}

// modeFor returns the first non-zero FilterMode from f.rules for the given path.
// It constructs a fresh lazyStat so that the stat cache is scoped to this call
// and cannot escape to other filtering decisions.
func (f *FilterFS) modeFor(fullpath string) (FilterMode, error) {
	stat := f.lazyStat(fullpath)
	for _, r := range f.rules {
		mode, err := r(fullpath, stat)
		if err != nil {
			return 0, err
		}
		if mode != 0 {
			return mode, nil
		}
	}
	return 0, nil
}

// Open implements fs.FS.
func (f *FilterFS) Open(name string) (iofs.File, error) {
	mode, err := f.modeFor(name)
	if err != nil {
		return nil, &iofs.PathError{Op: "open", Path: name, Err: err}
	}
	if mode == Disallowed {
		return nil, &iofs.PathError{Op: "open", Path: name, Err: iofs.ErrNotExist}
	}
	file, err := f.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &filteredFile{File: file, fsys: f, path: name}, nil
}

// Stat implements fs.StatFS.
// It returns ErrNotExist for Disallowed files; Unlisted files are still stat-able.
func (f *FilterFS) Stat(name string) (iofs.FileInfo, error) {
	mode, err := f.modeFor(name)
	if err != nil {
		return nil, &iofs.PathError{Op: "stat", Path: name, Err: err}
	}
	if mode == Disallowed {
		return nil, &iofs.PathError{Op: "stat", Path: name, Err: iofs.ErrNotExist}
	}
	return iofs.Stat(f.base, name)
}

// ReadDir implements fs.ReadDirFS.
func (f *FilterFS) ReadDir(name string) ([]iofs.DirEntry, error) {
	file, err := f.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.(*filteredFile).ReadDir(-1)
}

// filteredFile wraps fs.File and filters ReadDir results.
type filteredFile struct {
	iofs.File
	fsys   *FilterFS
	path   string
	cached []iofs.DirEntry
	loaded bool
	offset int
}

func (ff *filteredFile) Seek(offset int64, whence int) (int64, error) {
	s, ok := ff.File.(io.Seeker)
	if !ok {
		return 0, &iofs.PathError{Op: "seek", Path: ff.path, Err: iofs.ErrInvalid}
	}
	return s.Seek(offset, whence)
}

func (ff *filteredFile) ReadDir(n int) ([]iofs.DirEntry, error) {
	if !ff.loaded {
		rdf, ok := ff.File.(interface {
			ReadDir(int) ([]iofs.DirEntry, error)
		})
		if !ok {
			return nil, &iofs.PathError{Op: "readdir", Path: ff.path, Err: iofs.ErrInvalid}
		}
		all, err := rdf.ReadDir(-1)
		if err != nil {
			return nil, err
		}
		for _, e := range all {
			fullpath := path.Join(ff.path, e.Name())
			mode, merr := ff.fsys.modeFor(fullpath)
			if merr != nil {
				return nil, merr
			}
			if mode != Disallowed && mode != Unlisted {
				ff.cached = append(ff.cached, e)
			}
		}
		ff.loaded = true
	}

	remaining := len(ff.cached) - ff.offset
	if n <= 0 {
		entries := ff.cached[ff.offset:]
		ff.offset = len(ff.cached)
		return entries, nil
	}
	if remaining == 0 {
		return nil, errEOF
	}
	if n > remaining {
		n = remaining
	}
	entries := ff.cached[ff.offset : ff.offset+n]
	ff.offset += n
	return entries, nil
}
