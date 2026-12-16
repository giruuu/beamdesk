package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrInvalidPath = errors.New("invalid file path")
	ErrTooLarge    = errors.New("file exceeds maximum size")
)

const MaxFileSizeBytes = 512 * 1024 * 1024 // 512 MB

// Entry describes a file available in the shared directory.
type Entry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Store manages sandboxed uploads and downloads inside a single base directory.
type Store struct {
	baseDir string
	info    os.FileInfo
}

// NewStore creates a Store rooted at baseDir, creating it if needed.
func NewStore(baseDir string) (*Store, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return nil, err
	}
	return &Store{baseDir: abs, info: info}, nil
}

// BaseDir returns the resolved root directory of the store.
func (s *Store) BaseDir() string {
	return s.baseDir
}

// Reopen per operation so idle stores don't hold directory handles on Windows.
// Refuse a different directory if the configured path has since been replaced.
func (s *Store) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(s.baseDir)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(s.info, info) {
		root.Close()
		return nil, ErrInvalidPath
	}
	return root, nil
}

func validName(name string) bool {
	return filepath.IsLocal(name) && name == strings.TrimSpace(name) &&
		!strings.HasPrefix(name, ".") && !strings.HasSuffix(name, ".") &&
		!strings.ContainsAny(name, "/\\:\x00")
}

// SafePath checks a single filename. Use openDownload for actual reads.
func (s *Store) SafePath(name string) (string, error) {
	if !validName(name) {
		return "", ErrInvalidPath
	}
	root, err := s.openRoot()
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err == nil && !info.Mode().IsRegular() {
		return "", ErrInvalidPath
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return filepath.Join(s.baseDir, name), nil
}

func (s *Store) openDownload(name string) (*os.File, int64, error) {
	if !validName(name) {
		return nil, 0, ErrInvalidPath
	}
	root, err := s.openRoot()
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, 0, ErrInvalidPath
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		f.Close()
		return nil, 0, ErrInvalidPath
	}
	if info.Size() > MaxFileSizeBytes {
		f.Close()
		return nil, 0, ErrTooLarge
	}
	return f, info.Size(), nil
}

// UniqueUploadPath previews the available name without reserving it.
func (s *Store) UniqueUploadPath(name string) (string, string, error) {
	_, candidate, err := s.upload(name, false)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(s.baseDir, candidate), candidate, nil
}

// Exclusive creation treats every existing entry, even a dangling link, as
// occupied. A concurrent upload can never truncate an existing file.
func (s *Store) upload(name string, create bool) (*os.File, string, error) {
	if !validName(name) {
		return nil, "", ErrInvalidPath
	}
	root, err := s.openRoot()
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := name
	for i := 0; i < 1000; i++ {
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		if !create {
			_, err := root.Lstat(candidate)
			if errors.Is(err, os.ErrNotExist) {
				return nil, candidate, nil
			}
			if err != nil {
				return nil, "", err
			}
			continue
		}
		f, err := root.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		return f, candidate, nil
	}
	return nil, "", errors.New("too many file name collisions")
}

func (s *Store) discardUpload(name string, f *os.File) {
	info, err := f.Stat()
	f.Close()
	if err != nil {
		return
	}
	root, err := s.openRoot()
	if err != nil {
		return
	}
	defer root.Close()
	if entry, err := root.Lstat(name); err == nil && os.SameFile(info, entry) {
		_ = root.Remove(name)
	}
}

// List returns only downloadable regular files.
func (s *Store) List() ([]Entry, error) {
	root, err := s.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if !validName(e.Name()) {
			continue
		}
		info, err := root.Lstat(e.Name())
		if err != nil || !info.Mode().IsRegular() || info.Size() > MaxFileSizeBytes {
			continue
		}
		out = append(out, Entry{Name: e.Name(), Size: info.Size()})
	}
	return out, nil
}
