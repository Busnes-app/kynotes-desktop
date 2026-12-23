// Package account keeps the signed-in account in the Secret Service and its notes on disk.
//
// Two items. The session item holds the session, the encryption key and the key of the local
// notes; sign-out deletes it, which makes the notes on disk unreadable. The trust item outlives
// sign-out, so that signing in again still notices a colleague's changed key. Without a Secret
// Service both live in memory only and nothing is written to disk.
//
// The Secret Service can come and go while the app runs, so an item may be stored although the last
// write failed. Sign-out therefore always deletes, and looks whether the item is gone. Until it is,
// the empty file "signed-out" in the data folder says that the item must not be used again. A sign-out
// also removes the notes folder, so an item without its folder is not opened either.
//
// Whose notes these are is decided by the encryption key that the person's password opened, with its
// device ID. The address and the user ID are only what a server says (owner, Relate).
//
// Somebody who can write to the data folder can put an older copy of a record back without being
// noticed (package store): a note or an unsent edit as it was, or older key trust, which would
// forget a changed key or a raised generation. They can read or invent neither.
package account

import (
	"bytes"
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
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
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
	// is not used again. Forget and the next Load try again to delete it.
	ErrLeftBehind = errors.New("The password store did not delete the sign-in it may still hold. This app does not use it, and keeps trying to delete it.")
	// ErrMayReturn: ErrLeftBehind could not be written down either, so the sign-out is not finished.
	ErrMayReturn = errors.New("The password store did not delete the sign-in it may still hold, and that could not be noted on this device.")
	// ErrNoNotes: an item is stored and its notes folder is gone, as after a sign-out that got only
	// that far. The item is not opened, and not deleted: the folder may be on a disk that is away.
	ErrNoNotes = errors.New("the stored sign-in has no notes folder on this device")
	// errUnreadable: the store answered with something that is no sign-in. Nobody can open notes with
	// it, so the next sign-in replaces it.
	errUnreadable = errors.New("the stored sign-in could not be read")
	// ErrStranger: Keep was given an account that Relate calls Rekeyed or Other.
	ErrStranger = errors.New("Another account is signed in here. Sign it out first.")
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
	Key     []byte         `json:"key"`              // of the notes on disk
	Folder  string         `json:"folder,omitempty"` // their folder; without one it is hash(Account)
}

// Keeper owns the stored account.
type Keeper struct {
	Vault Vault
	Dir   string

	saved  *saved
	memory bool // no Secret Service: nothing outlives the process
	unseen bool // it did not answer when this account signed in, so its item may be somebody's

	mem      *store.Store // what Open gave out while in memory
	memTrust *engine.Trust
}

// owner is an encryption identity: the public half of a key that a sign-in opened, and its device ID.
type owner struct {
	Public []byte `json:"public"`
	Device string `json:"device"`
}

func ownerOf(a engine.Account) owner {
	public, err := teamkeys.IdentityPublic(a.Private)
	if err != nil {
		return owner{}
	}
	return owner{public, a.DeviceID}
}

// classical is the part of the key that an upgrade of its algorithm keeps.
func (o owner) classical() []byte {
	if len(o.Public) == teamkeys.PQPublicBytes {
		return o.Public[1:33]
	}
	return o.Public
}

// becomes reports whether n is the same identity: the same key, or that key upgraded. An upgraded key
// contains the old one, and a sign-in has just opened its private half. The way back is refused.
func (o owner) becomes(n owner) bool {
	if len(o.Public) == 0 || o.Device != n.Device {
		return false
	}
	return bytes.Equal(o.Public, n.Public) || len(o.Public) == 32 && bytes.Equal(o.Public, n.classical())
}

// Kin is how an account that just signed in relates to what this device holds.
type Kin int

const (
	Nobody  Kin = iota // nothing is held that it could be mistaken for
	Same               // the same encryption key
	Rekeyed            // the same address and user ID with another key: a replaced key, or another person
	Other              // somebody else
)

func hash(a engine.Account) string {
	sum := sha256.Sum256([]byte(a.Origin + "\n" + a.UserID))
	return hex.EncodeToString(sum[:16])
}

func (s *saved) folder() string {
	if s.Folder == "" {
		return hash(s.Account)
	}
	return s.Folder
}

func (k *Keeper) notes(folder string) string { return filepath.Join(k.Dir, "accounts", folder) }

// folderOf names the notes of one encryption identity.
func folderOf(a engine.Account) string {
	o := ownerOf(a)
	sum := sha256.Sum256([]byte(a.Origin + "\n" + a.UserID + "\n" + o.Device + "\n" + string(o.classical())))
	return hex.EncodeToString(sum[:16])
}

// Load returns the stored account, or nil. An error means the Secret Service did not answer. After
// a sign-out that could not delete the item it returns none: it deletes the item now, or fails with
// ErrLeftBehind. An item without its notes folder is not opened (ErrNoNotes).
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
		return nil, api.Session{}, errUnreadable
	}
	k.saved = &s
	if _, err := os.Stat(k.notes(s.folder())); errors.Is(err, fs.ErrNotExist) {
		return nil, api.Session{}, ErrNoNotes
	}
	return &s.Account, s.Session, nil
}

// Persistent reports whether the account and its notes survive a restart.
func (k *Keeper) Persistent() bool { return !k.memory }

// Relate compares a, whose private key the sign-in has just opened, with the account held here and,
// after a sign-out, with the one this address and user ID had here before. It asks the Secret Service
// again when that did not answer at the start. While it does not answer nothing can be compared: the
// answer is Nobody, and Keep then keeps the account in memory and touches nothing.
func (k *Keeper) Relate(a engine.Account) Kin {
	n := ownerOf(a)
	if k.saved == nil {
		_, _, _ = k.Load()
	}
	switch {
	case k.saved == nil:
		if o := k.lastOwner(a); o != nil && !o.becomes(n) {
			return Rekeyed
		}
		return Nobody
	case hash(k.saved.Account) != hash(a):
		return Other
	case ownerOf(k.saved.Account).becomes(n):
		return Same
	}
	return Rekeyed
}

// lastOwner is the identity whose key trust is kept for a's address and user ID, or nil.
func (k *Keeper) lastOwner(a engine.Account) *owner {
	text, err := k.Vault.Get("trust-" + hash(a))
	if err != nil || text == "" {
		return nil
	}
	key, _ := base64.StdEncoding.DecodeString(text)
	ts, err := store.Open(k.trust(a), key)
	if err != nil {
		return nil // Open reports it
	}
	var o owner
	if found, err := ts.Get("owner", &o); !found && err == nil {
		return nil
	}
	return &o // a damaged record is nobody's
}

func (k *Keeper) trust(a engine.Account) string { return filepath.Join(k.Dir, "trust", hash(a)) }

// Holding reports whether an account is held here, opened or not.
func (k *Keeper) Holding() bool { return k.saved != nil }

// ForgetTrust deletes the key trust of a's address and user ID, when that was another person's.
func (k *Keeper) ForgetTrust(a engine.Account) error { return os.RemoveAll(k.trust(a)) }

// Keep stores a new sign-in and opens its notes. Signing in again with the same key keeps the notes
// and unsent edits already here. Anybody else's are not opened: ErrStranger.
func (k *Keeper) Keep(a engine.Account, s api.Session) error { return k.keep(a, s, false) }

// Adopt is Keep for a Rekeyed account whose person said that the new key is theirs. The server cannot
// be asked: it shows the same after a real replacement and after a mix-up.
func (k *Keeper) Adopt(a engine.Account, s api.Session) error { return k.keep(a, s, true) }

func (k *Keeper) keep(a engine.Account, s api.Session, adopt bool) error {
	kin := k.Relate(a)
	if kin == Other || kin == Rekeyed && !adopt {
		return ErrStranger
	}
	next := saved{Account: a, Session: s, Key: store.NewKey(), Folder: folderOf(a)}
	if k.saved != nil && (k.unseen || k.mem != nil) {
		// Signed in again while in memory: that is where the unsent edits are, so it stays there.
		next.Folder = k.saved.Folder
		k.saved = &next
		return nil
	}
	if k.saved != nil {
		next.Key, next.Folder = k.saved.Key, k.saved.folder()
	} else if _, _, err := k.Load(); err != nil && !errors.Is(err, ErrLeftBehind) && !errors.Is(err, errUnreadable) {
		// Whose item is there cannot be read. Writing over it could lose somebody's unsent edits.
		k.saved, k.memory, k.unseen = &next, true, true
		return nil
	} else if err := os.RemoveAll(k.notes(next.Folder)); err != nil { // left by an interrupted sign-out
		return err
	}
	held := k.saved != nil
	k.saved = &next
	if err := os.MkdirAll(k.notes(next.Folder), 0o700); err != nil {
		return err
	}
	// The new item replaces one that a sign-out left behind. While the note about that one cannot be
	// removed the new one would be refused as well, so then nothing is kept either.
	k.memory, k.unseen = k.write() != nil || k.unmark() != nil, false
	if k.memory && !held {
		_ = os.Remove(k.notes(next.Folder)) // empty
	}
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
		if k.mem == nil {
			k.mem, k.memTrust = store.Memory(), &engine.Trust{}
		}
		return k.mem, k.memTrust, func(t *engine.Trust) error { k.memTrust = t; return nil }, nil
	}
	notes, err := store.Open(k.notes(k.saved.folder()), k.saved.Key)
	if err != nil {
		return nil, nil, nil, err
	}
	item := "trust-" + hash(k.saved.Account)
	text, err := k.Vault.Get(item)
	if err != nil {
		return nil, nil, nil, err
	}
	key, _ := base64.StdEncoding.DecodeString(text)
	dir := k.trust(k.saved.Account)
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
	if err := ts.Put("owner", ownerOf(k.saved.Account)); err != nil {
		return nil, nil, nil, err
	}
	return notes, &trust, func(t *engine.Trust) error { return ts.Put("trust", t) }, nil
}

// Forget deletes the session and the notes on this device, also when the last write of the session
// failed: an earlier one may have been stored. Key trust stays. It can be called again until it
// succeeds.
func (k *Keeper) Forget() error {
	if k.unseen && k.othersNotes() {
		k.drop() // nothing of this account was ever written
		return nil
	}
	noted := k.mark() // first, so that a crash from here on does not bring the account back
	err := k.wipe()
	if noted != nil && errors.Is(err, ErrLeftBehind) {
		err = ErrMayReturn
	}
	k.drop()
	return err
}

func (k *Keeper) drop() {
	k.saved, k.memory, k.unseen, k.mem, k.memTrust = nil, false, false, nil, nil
}

// othersNotes reports whether the notes on disk are only somebody else's than the account in memory.
func (k *Keeper) othersNotes() bool {
	list, err := os.ReadDir(filepath.Join(k.Dir, "accounts"))
	if err != nil || len(list) == 0 {
		return false
	}
	for _, f := range list {
		if f.Name() == k.saved.Folder || f.Name() == hash(k.saved.Account) {
			return false
		}
	}
	return true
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
