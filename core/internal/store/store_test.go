package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordsAreSealedAndBoundToTheirName(t *testing.T) {
	dir, key := t.TempDir(), NewKey()
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("edit-a", "top secret text"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "edit-a"+suffix)
	raw, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if bytes.Contains(raw, []byte("secret")) || info.Mode().Perm() != 0o600 {
		t.Fatalf("plaintext or mode %v on disk", info.Mode())
	}
	var got string
	if ok, err := s.Get("edit-a", &got); !ok || err != nil || got != "top secret text" {
		t.Fatal(ok, err, got)
	}
	os.WriteFile(filepath.Join(dir, "edit-b"+suffix), raw, 0o600)
	if _, err := s.Get("edit-b", &got); !errors.Is(err, ErrDamaged) {
		t.Fatal("a record moved to another name opened", err)
	}
	other, _ := Open(dir, NewKey())
	if _, err := other.Get("edit-a", &got); !errors.Is(err, ErrDamaged) {
		t.Fatal("another key opened the record", err)
	}
	if l, _ := s.List("edit"); len(l) != 2 {
		t.Fatal(l)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatal(left)
	}
}

// A name that is a path reaches nothing outside the store's own folder, whatever is asked.
func TestOnlyNamesNotPaths(t *testing.T) {
	root, key := t.TempDir(), NewKey()
	mine, err := Open(filepath.Join(root, "mine"), key)
	if err != nil {
		t.Fatal(err)
	}
	other, err := Open(filepath.Join(root, "other"), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Put("edit-a", "theirs"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Store{mine, Memory()} {
		for _, bad := range []string{"../other/edit-a", filepath.Join(root, "other", "edit-a"), "./edit-a", "..", "", "edit-a/b", "edit-a\x00", "edit-a\n", "Edit-a", "edit-" + strings.Repeat("a", 81)} {
			var got string
			if err := s.Put(bad, 1); !errors.Is(err, errName) {
				t.Errorf("Put %q: %v", bad, err)
			}
			if ok, err := s.Get(bad, &got); ok || !errors.Is(err, errName) {
				t.Errorf("Get %q: %v %v", bad, ok, err)
			}
			if err := s.Delete(bad); !errors.Is(err, errName) {
				t.Errorf("Delete %q: %v", bad, err)
			}
		}
	}
	var got string
	if ok, err := other.Get("edit-a", &got); !ok || err != nil || got != "theirs" {
		t.Fatal("the other folder's record is gone or changed", ok, err)
	}
	// A file that is no record is not listed, and does not keep Clear from finishing.
	if err := os.WriteFile(filepath.Join(root, "mine", "Not a record"+suffix), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := mine.List(""); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if err := mine.Clear(); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteReachesTheDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, NewKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("edit-a", 1); err != nil {
		t.Fatal(err)
	}
	real, synced, broken := syncDir, 0, errors.New("the disk is gone")
	defer func() { syncDir = real }()
	syncDir = func(at string) error {
		if _, err := os.Stat(filepath.Join(dir, "edit-a"+suffix)); at != dir || !errors.Is(err, os.ErrNotExist) {
			t.Error("synced the wrong folder, or before the file was removed", at, err)
		}
		synced++
		return broken
	}
	for want := 1; want < 3; want++ { // the second time the file is gone, but perhaps not on the disk
		if err := s.Delete("edit-a"); !errors.Is(err, broken) || synced != want {
			t.Fatal(err, synced)
		}
	}
}

// This is a limit, not a promise: the store cannot tell an older copy of a record from the newest.
// If this test ever fails, the text at the top of the package has to change.
func TestAnOlderCopyPutBackIsNotNoticed(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, NewKey())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "edit-a"+suffix)
	if err := s.Put("edit-a", "old"); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("edit-a", "new"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	var got string
	if ok, err := s.Get("edit-a", &got); !ok || err != nil || got != "old" {
		t.Fatal(ok, err, got)
	}
}

func TestMemoryStoreWritesNothing(t *testing.T) {
	s := Memory()
	s.Put("trust", map[string]int{"a": 1})
	var v map[string]int
	if ok, _ := s.Get("trust", &v); !ok || v["a"] != 1 || s.Persistent() {
		t.Fatal(v)
	}
}
