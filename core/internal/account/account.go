// Package account keeps the signed-in account in the Secret Service and its notes on disk.
//
// Two items. The session item holds the session, the encryption key and the key of the local
// notes; sign-out deletes it, which makes the notes on disk unreadable. The trust item outlives
// sign-out, so that signing in again still notices a colleague's changed key. Without a Secret
// Service both live in memory only and nothing is written to disk.
//
// The Secret Service can come and go while the app runs, so an item may be stored although the last
// write failed. Sign-out therefore always deletes, and looks whether the item is gone. Until it is,
// the empty file "signed-out" in the data folder says that the item must not be used again.
//
// Somebody who can write to the data folder can put an older copy of a record back without being
// noticed (package store): a note or an unsent edit as it was, or older key trust, which would
// forget a changed key or a raised generation. They can read or invent neither.
package account

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
	"github.com/zalando/go-keyring"
)

// Service names the items. It never changes with the brand.
const Service = "com.kysecurity.notes"

const (
	sessionItem = "session"
	endedFile   = "signed-out"
)

var (
	// ErrLeftBehind: the account is signed out, but its item may still be in the Secret Service. It
	// is not used again, and the next Load tries to delete it.
	ErrLeftBehind = errors.New("The password store did not delete the sign-in it may still hold. This app will not use it, and tries again at its next start.")
	// ErrMayReturn is ErrLeftBehind when that could not be written down either.
	ErrMayReturn = errors.New("The password store did not delete the sign-in it may still hold, and that could not be noted on this device. The next start may open it; sign out again then.")
)

// Vault is the Secret Service.
type Vault interface {
	Get(item string) (string, error) // "" when absent
	Set(item, secret string) error
	Delete(item string) error
}

type Keyring struct{}

func (Keyring) Get(item string) (string, error) {
	s, err := keyring.Get(Service, item)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return s, err
}
func (Keyring) Set(item, secret string) error { return keyring.Set(Service, item, secret) }
func (Keyring) Delete(item string) error {
	err := keyring.Delete(Service, item)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

type saved struct {
	Account engine.Account `json:"account"`
	Session api.Session    `json:"session"`
	Key     []byte         `json:"key"` // of the notes on disk
}

// Keeper owns the stored account.
type Keeper struct {
	Vault Vault
	Dir   string

	saved  *saved
	memory bool // no Secret Service: nothing outlives the process
}

func hash(a engine.Account) string {
	sum := sha256.Sum256([]byte(a.Origin + "\n" + a.UserID))
	return hex.EncodeToString(sum[:16])
}

func (k *Keeper) notes(a engine.Account) string { return filepath.Join(k.Dir, "accounts", hash(a)) }

// Load returns the stored account, or nil. An error means the Secret Service did not answer. After
// a sign-out that could not delete the item it returns none: it deletes the item now, or fails with
// ErrLeftBehind.
func (k *Keeper) Load() (*engine.Account, api.Session, error) {
	if _, err := os.Lstat(filepath.Join(k.Dir, endedFile)); err == nil {
		return nil, api.Session{}, k.wipe()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, api.Session{}, err
	}
	text, err := k.Vault.Get(sessionItem)
	if err != nil || text == "" {
		return nil, api.Session{}, err
	}
	var s saved
	if json.Unmarshal([]byte(text), &s) != nil || len(s.Key) != 32 || s.Account.UserID == "" {
		return nil, api.Session{}, errors.New("the stored sign-in could not be read")
	}
	k.saved = &s
	return &s.Account, s.Session, nil
}

// Persistent reports whether the account and its notes survive a restart.
func (k *Keeper) Persistent() bool { return !k.memory }

// Holds reports whether a is the account kept here already. It asks the Secret Service again when
// that did not answer at the start: its item holds the key of the notes on disk.
func (k *Keeper) Holds(a engine.Account) bool {
	if k.saved == nil {
		_, _, _ = k.Load()
	}
	return k.saved != nil && hash(k.saved.Account) == hash(a)
}

// Keep stores a new sign-in and opens its notes. Signing in again as the same person keeps the
// notes and unsent edits already here.
func (k *Keeper) Keep(a engine.Account, s api.Session) error {
	next := saved{Account: a, Session: s, Key: store.NewKey()}
	if k.Holds(a) {
		next.Key = k.saved.Key
	} else if err := os.RemoveAll(k.notes(a)); err != nil { // left by an interrupted sign-out
		return err
	}
	k.saved = &next
	// The new item replaces one that a sign-out left behind. While the note about that one cannot be
	// removed the new one would be refused as well, so then nothing is kept either.
	k.memory = k.write() != nil || k.unmark() != nil
	return nil
}

func (k *Keeper) write() error {
	b, err := json.Marshal(k.saved)
	if err != nil {
		return err
	}
	return k.Vault.Set(sessionItem, string(b))
}

// Renew stores a session the server renewed.
func (k *Keeper) Renew(s api.Session) {
	if k.saved == nil || k.saved.Session == s {
		return
	}
	k.saved.Session = s
	if !k.memory {
		_ = k.write()
	}
}

// Open opens the kept account's notes and key trust.
func (k *Keeper) Open() (*store.Store, *engine.Trust, func(*engine.Trust) error, error) {
	if k.saved == nil {
		return nil, nil, nil, errors.New("not signed in")
	}
	if k.memory {
		return store.Memory(), &engine.Trust{}, nil, nil
	}
	notes, err := store.Open(k.notes(k.saved.Account), k.saved.Key)
	if err != nil {
		return nil, nil, nil, err
	}
	item := "trust-" + hash(k.saved.Account)
	text, err := k.Vault.Get(item)
	if err != nil {
		return nil, nil, nil, err
	}
	key, _ := base64.StdEncoding.DecodeString(text)
	dir := filepath.Join(k.Dir, "trust", hash(k.saved.Account))
	if len(key) != 32 {
		if text != "" {
			return nil, nil, nil, errors.New("the stored key trust could not be read")
		}
		key = store.NewKey()
		if err := os.RemoveAll(dir); err != nil {
			return nil, nil, nil, err
		}
		if err := k.Vault.Set(item, base64.StdEncoding.EncodeToString(key)); err != nil {
			return nil, nil, nil, err
		}
	}
	ts, err := store.Open(dir, key)
	if err != nil {
		return nil, nil, nil, err
	}
	// A damaged trust record is an error, not an empty one: starting over would accept any key.
	var trust engine.Trust
	if _, err := ts.Get("trust", &trust); err != nil {
		return nil, nil, nil, errors.New("The list of keys this device trusts is damaged. Notes stay closed until it is removed: " + dir)
	}
	return notes, &trust, func(t *engine.Trust) error { return ts.Put("trust", t) }, nil
}

// Forget deletes the session and the notes on this device, also when the last write of the session
// failed: an earlier one may have been stored. Key trust stays.
func (k *Keeper) Forget() error {
	noted := k.mark() // first, so that a crash from here on does not bring the account back
	err := k.wipe()
	if noted != nil && errors.Is(err, ErrLeftBehind) {
		err = ErrMayReturn
	}
	k.saved, k.memory = nil, false
	return err
}

// wipe deletes the session item and the notes, and then the note that they had to go. There is one
// session item, so no other account's notes can be in use.
func (k *Keeper) wipe() error {
	var left error
	if k.Vault.Delete(sessionItem) != nil {
		left = ErrLeftBehind
	} else if text, err := k.Vault.Get(sessionItem); err != nil || text != "" { // a refused prompt is no error to the library
		left = ErrLeftBehind
	}
	if err := os.RemoveAll(filepath.Join(k.Dir, "accounts")); err != nil {
		left = errors.Join(left, err)
	}
	if left != nil {
		return left
	}
	return k.unmark()
}

func (k *Keeper) mark() error {
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(k.Dir, endedFile), os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), k.sync())
}

func (k *Keeper) unmark() error {
	err := os.Remove(filepath.Join(k.Dir, endedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return errors.Join(err, k.sync())
}

// sync makes a file that was made or removed in the data folder survive a power cut.
func (k *Keeper) sync() error {
	d, err := os.Open(k.Dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
