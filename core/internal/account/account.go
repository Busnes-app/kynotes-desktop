// Package account keeps the signed-in account in the Secret Service and its notes on disk.
//
// Two items. The session item holds the session, the encryption key and the key of the local
// notes; sign-out deletes it, which makes the notes on disk unreadable. The trust item outlives
// sign-out, so that signing in again still notices a colleague's changed key. Without a Secret
// Service both live in memory only and nothing is written to disk.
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
	"os"
	"path/filepath"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
	"github.com/zalando/go-keyring"
)

// Service names the items. It never changes with the brand.
const Service = "com.kysecurity.notes"

const sessionItem = "session"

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

// Load returns the stored account, or nil. An error means the Secret Service did not answer.
func (k *Keeper) Load() (*engine.Account, api.Session, error) {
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

// Keep stores a new sign-in and opens its notes. Signing in again as the same person keeps the
// notes and unsent edits already here.
func (k *Keeper) Keep(a engine.Account, s api.Session) error {
	next := saved{Account: a, Session: s, Key: store.NewKey()}
	if k.saved != nil && hash(k.saved.Account) == hash(a) {
		next.Key = k.saved.Key
	} else if err := os.RemoveAll(k.notes(a)); err != nil { // left by an interrupted sign-out
		return err
	}
	k.saved = &next
	k.memory = k.write() != nil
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

// Forget deletes the session and the notes on this device. Key trust stays.
func (k *Keeper) Forget() error {
	var err error
	if !k.memory {
		err = k.Vault.Delete(sessionItem)
	}
	if k.saved != nil {
		err = errors.Join(err, os.RemoveAll(k.notes(k.saved.Account)))
	}
	k.saved, k.memory = nil, false
	return err
}
