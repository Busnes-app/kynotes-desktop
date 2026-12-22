package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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
	if err := s.Put("../evil", 1); err == nil {
		t.Fatal("accepted a path as a record name")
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

func TestMemoryStoreWritesNothing(t *testing.T) {
	s := Memory()
	s.Put("trust", map[string]int{"a": 1})
	var v map[string]int
	if ok, _ := s.Get("trust", &v); !ok || v["a"] != 1 || s.Persistent() {
		t.Fatal(v)
	}
}
