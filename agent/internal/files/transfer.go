package files

import (
	"errors"
	"fmt"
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
}

// NewStore creates a Store rooted at baseDir, creating it if needed.
func NewStore(baseDir string) (*Store, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &Store{baseDir: abs}, nil
}

// BaseDir returns the resolved root directory of the store.
func (s *Store) BaseDir() string {
	return s.baseDir
}

// SafePath resolves a single-segment filename inside baseDir, rejecting traversal.
func (s *Store) SafePath(name string) (string, error) {
	cleaned := filepath.Base(strings.TrimSpace(name))
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.ContainsAny(name, `/\`) {
		return "", ErrInvalidPath
	}
	target := filepath.Join(s.baseDir, cleaned)
	rel, err := filepath.Rel(s.baseDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return target, nil
}

// UniqueUploadPath returns a non-colliding path inside baseDir for saving an upload.
func (s *Store) UniqueUploadPath(name string) (string, string, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return "", "", ErrInvalidPath
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	candidate := base
	for i := 0; i < 1000; i++ {
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		full := filepath.Join(s.baseDir, candidate)
		if _, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
			return full, candidate, nil
		}
	}
	return "", "", fmt.Errorf("too many collisions for %q", base)
}

// List returns non-directory files in baseDir.
func (s *Store) List() ([]Entry, error) {
	entries, err := os.ReadDir(s.baseDir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Entry{Name: e.Name(), Size: info.Size()})
	}
	return out, nil
}
