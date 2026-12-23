// Package store keeps this account's notes, unsent edits and key trust on disk, sealed.
//
// Each record is its own file: nonce | AES-256-GCM(key, JSON, AAD = record name). The caller keeps
// the key; this package never writes it. Without a key there is Memory, which writes nothing.
//
// A record that was changed, moved to another name or sealed under another key does not open. An
// older copy of the same record, put back in its place, does: nothing here counts versions, so
// somebody who can write to this folder can turn a record back without being noticed.
package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const suffix = ".sealed"

var (
	name    = regexp.MustCompile(`^[a-z]+(-[A-Za-z0-9_]{1,80})?$`)
	errName = errors.New("store: invalid record name")
)

// Store is a set of named records. A nil dir keeps them in memory.
type Store struct {
	mu   sync.Mutex
	dir  string
	aead cipher.AEAD
	mem  map[string][]byte
}

func NewKey() []byte {
	k := make([]byte, 32)
	rand.Read(k)
	return k
}

// Memory returns a store that ends with the process.
func Memory() *Store { return &Store{mem: map[string][]byte{}} }

// Open returns the store in dir, sealed under key.
func Open(dir string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("store: invalid key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir, aead: gcm}, nil
}

func (s *Store) Persistent() bool { return s.mem == nil }

// path is the only way from a record's name to a file.
func (s *Store) path(record string) (string, error) {
	if !name.MatchString(record) {
		return "", errName
	}
	return filepath.Join(s.dir, record+suffix), nil
}

// Put replaces a record; it is on disk when Put returns.
func (s *Store) Put(record string, v any) error {
	path, err := s.path(record)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mem != nil {
		s.mem[record] = plain
		return nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	rand.Read(nonce)
	return writeFile(path, s.aead.Seal(nonce, nonce, plain, []byte(record)))
}

// writeFile replaces path atomically and syncs the file and its directory.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

// syncDir makes a rename or a removal in dir survive a power cut. A variable for the test.
var syncDir = func(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// ErrDamaged: a record exists but does not open under this store's key.
var ErrDamaged = errors.New("notes saved on this device could not be read")

// Get reads a record into v and reports whether it exists.
func (s *Store) Get(record string, v any) (bool, error) {
	path, err := s.path(record)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var plain []byte
	if s.mem != nil {
		var ok bool
		if plain, ok = s.mem[record]; !ok {
			return false, nil
		}
	} else {
		sealed, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		n := s.aead.NonceSize()
		if len(sealed) < n {
			return true, ErrDamaged
		}
		if plain, err = s.aead.Open(nil, sealed[:n], sealed[n:], []byte(record)); err != nil {
			return true, ErrDamaged
		}
	}
	if err := json.Unmarshal(plain, v); err != nil {
		return true, ErrDamaged
	}
	return true, nil
}

// Delete removes a record; it stays removed when Delete returns.
func (s *Store) Delete(record string) error {
	path, err := s.path(record)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mem != nil {
		delete(s.mem, record)
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Also when the file was gone already: an earlier removal may not have reached the disk.
	if err := syncDir(s.dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// List returns the names of the records that start with prefix, sorted.
func (s *Store) List(prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	if s.mem != nil {
		for k := range s.mem {
			if strings.HasPrefix(k, prefix) {
				out = append(out, k)
			}
		}
	} else {
		files, err := os.ReadDir(s.dir)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if n, ok := strings.CutSuffix(f.Name(), suffix); ok && name.MatchString(n) && strings.HasPrefix(n, prefix) {
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// Clear deletes every record.
func (s *Store) Clear() error {
	records, err := s.List("")
	if err != nil {
		return err
	}
	for _, r := range records {
		err = errors.Join(err, s.Delete(r))
	}
	return err
}
