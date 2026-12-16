package files

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSafePathRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}

	for _, bad := range []string{"", ".", "..", "../secret.txt", "a/b.txt", `a\b.txt`, "  ", ".hidden", "file:stream", "name.", "C:foo", "bad\x00name"} {
		if _, _, err := store.UniqueUploadPath(bad); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("UniqueUploadPath(%q) = %v, want ErrInvalidPath", bad, err)
		}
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

func TestUploadCollisionDownloadAndDiscard(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	f, name, err := store.upload("photo.jpg", true)
	if err != nil || name != "photo.jpg" {
		t.Fatal(name, err)
	}
	if _, err := f.WriteString("abc"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	partial, second, err := store.upload(name, true)
	if err != nil || second != "photo (1).jpg" {
		t.Fatal(second, err)
	}
	store.discardUpload(second, partial)
	if _, err := os.Lstat(filepath.Join(dir, second)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial upload left behind", err)
	}
	got, size, err := store.openDownload(name)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	if size != 3 {
		t.Fatalf("unexpected size %d", size)
	}
	if runtime.GOOS != "windows" {
		if info, err := got.Stat(); err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("wrong upload mode", err)
		}
	}
}

func TestStoreRejectsLinksAndReplacedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks may require elevated privileges")
	}
	dir := filepath.Join(t.TempDir(), "share")
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "existing"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"existing", "dangling"} {
		if err := os.Symlink(filepath.Join(outside, name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.SafePath(name); !errors.Is(err, ErrInvalidPath) {
			t.Fatal("accepted symlink", err)
		}
		if _, _, err := store.openDownload(name); !errors.Is(err, ErrInvalidPath) {
			t.Fatal("opened symlink", err)
		}
		if _, next, err := store.UniqueUploadPath(name); err != nil || next != name+" (1)" {
			t.Fatal(next, err)
		}
		f, next, err := store.upload(name, true)
		if err != nil || next != name+" (1)" {
			t.Fatal(next, err)
		}
		store.discardUpload(next, f)
	}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatal("symlink in file list", list, err)
	}
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(); !errors.Is(err, ErrInvalidPath) {
		t.Fatal("accepted replaced folder", err)
	}
}
