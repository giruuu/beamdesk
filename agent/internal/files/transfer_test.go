package files

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSafePathRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}

	for _, bad := range []string{"", ".", "..", "../secret.txt", "a/b.txt", `a\b.txt`} {
		if _, err := store.SafePath(bad); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("SafePath(%q) = %v, want ErrInvalidPath", bad, err)
		}
	}

	got, err := store.SafePath("notes.txt")
	if err != nil {
		t.Fatalf("SafePath(valid) error = %v", err)
	}
	if got != filepath.Join(dir, "notes.txt") {
		t.Fatalf("SafePath(valid) = %q", got)
	}
}

func TestUniqueUploadPathHandlesCollisionsAndList(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}

	p1, n1, err := store.UniqueUploadPath("photo.jpg")
	if err != nil || n1 != "photo.jpg" {
		t.Fatalf("first UniqueUploadPath = (%q, %q, %v)", p1, n1, err)
	}
	if err := os.WriteFile(p1, []byte("abc"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	p2, n2, err := store.UniqueUploadPath("photo.jpg")
	if err != nil || n2 != "photo (1).jpg" {
		t.Fatalf("second UniqueUploadPath = (%q, %q, %v)", p2, n2, err)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 1 || list[0].Name != "photo.jpg" || list[0].Size != 3 {
		t.Fatalf("unexpected List(): %+v", list)
	}
}
