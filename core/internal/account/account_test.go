package account

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// vault is a Secret Service that can be gone (down), or refuse one kind of call.
type vault struct {
	items           map[string]string
	down            bool
	noSet, noDelete bool
	silent          bool // says it deleted, as after a refused prompt, and did not
}

func (v *vault) Get(i string) (string, error) {
	if v.down {
		return "", errors.New("no secret service")
	}
	return v.items[i], nil
}
func (v *vault) Set(i, s string) error {
	if v.down || v.noSet {
		return errors.New("no secret service")
	}
	v.items[i] = s
	return nil
}
func (v *vault) Delete(i string) error {
	if v.down || v.noDelete {
		return errors.New("no secret service")
	}
	if !v.silent {
		delete(v.items, i)
	}
	return nil
}

// identity is an account at one address and user ID with an encryption key of its own.
func identity(old []byte) engine.Account {
	private, _, err := teamkeys.GeneratePQIdentity(old)
	if err != nil {
		panic(err)
	}
	return engine.Account{Origin: "https://notes.example.com", UserID: "usr_1", Username: "me", DeviceID: "dev_1", Private: private}
}

var me = identity(nil)

func files(t *testing.T, dir string) (n int, all []byte) {
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			n, all = n+1, append(append(all, p...), b...)
		}
		return nil
	})
	return
}

func TestSignInRestartSignOut(t *testing.T) {
	v, dir := &vault{items: map[string]string{}}, t.TempDir()
	k := &Keeper{Vault: v, Dir: dir}
	if err := k.Keep(me, api.Session{Cookie: "COOKIE", CSRF: "CSRFTOKEN"}); err != nil || !k.Persistent() {
		t.Fatal(err)
	}
	notesKey := k.saved.Key
	st, trust, save, err := k.Open()
	if err != nil {
		t.Fatal(err)
	}
	st.Put("obj-1", "NOTE TEXT")
	trust.Pins = map[string]string{"usr_2": "PINNED"}
	if err := save(trust); err != nil {
		t.Fatal(err)
	}
	// Keys and session are in the Secret Service and nowhere on disk, however they are written.
	noSecrets := func() {
		t.Helper()
		var trustKey []byte
		for item, text := range v.items {
			if strings.HasPrefix(item, "trust-") {
				trustKey, _ = base64.StdEncoding.DecodeString(text)
			}
		}
		if len(notesKey) != 32 || len(trustKey) != 32 {
			t.Fatal("no keys to look for")
		}
		n, all := files(t, dir)
		if n == 0 {
			t.Fatal("nothing on disk to look at")
		}
		for name, secret := range map[string][]byte{"note": []byte("NOTE TEXT"), "pin": []byte("PINNED"), "session": []byte("COOKIE"), "renewed session": []byte("NEXT"),
			"CSRF token": []byte("CSRFTOKEN"), "encryption key": me.Private, "key of the notes": notesKey, "key of the trust": trustKey} {
			for _, form := range []string{string(secret), base64.RawStdEncoding.EncodeToString(secret), base64.RawURLEncoding.EncodeToString(secret), hex.EncodeToString(secret)} {
				if bytes.Contains(all, []byte(form)) {
					t.Error("on disk:", name)
				}
			}
		}
	}
	noSecrets()

	k = &Keeper{Vault: v, Dir: dir}
	acc, session, err := k.Load()
	if err != nil || acc == nil || acc.UserID != me.UserID || session.Cookie != "COOKIE" {
		t.Fatal(acc, err)
	}
	k.Renew(api.Session{Cookie: "NEXT"})
	noSecrets()
	// Signing in again after the session ended keeps what is on this device.
	if err := k.Keep(me, api.Session{Cookie: "AGAIN"}); err != nil {
		t.Fatal(err)
	}
	st, trust, _, err = k.Open()
	var got string
	if err != nil || trust.Pins["usr_2"] != "PINNED" {
		t.Fatal(err, trust)
	}
	if ok, err := st.Get("obj-1", &got); !ok || err != nil || got != "NOTE TEXT" {
		t.Fatal(ok, err)
	}

	if err := k.Forget(); err != nil {
		t.Fatal(err)
	}
	if v.items[sessionItem] != "" {
		t.Fatal("session left behind")
	}
	if n, _ := files(t, dir); n != 2 { // and whose it is
		t.Fatal(n, "files left, want only the key trust")
	}
	noSecrets()
	if err := k.Keep(me, api.Session{}); err != nil {
		t.Fatal(err)
	}
	if _, trust, _, err = k.Open(); err != nil || trust.Pins["usr_2"] != "PINNED" {
		t.Fatal("key trust was forgotten at sign-out", err)
	}

	// Damaged trust is never treated as no trust.
	filepath.WalkDir(filepath.Join(dir, "trust"), func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			os.WriteFile(p, []byte("x"), 0o600)
		}
		return nil
	})
	if _, _, _, err = k.Open(); err == nil {
		t.Fatal("opened with damaged key trust")
	}
}

func TestWithoutASecretServiceNothingIsWritten(t *testing.T) {
	dir := t.TempDir()
	k := &Keeper{Vault: &vault{down: true}, Dir: dir}
	if _, _, err := k.Load(); err == nil {
		t.Fatal("a missing secret service must be reported")
	}
	if err := k.Keep(me, api.Session{Cookie: "c"}); err != nil {
		t.Fatal(err)
	}
	st, _, _, err := k.Open()
	if err != nil || k.Persistent() || st.Persistent() {
		t.Fatal(err)
	}
	st.Put("obj-1", "x")
	if n, _ := files(t, dir); n != 0 {
		t.Fatal(n, "files written")
	}
}

// kept is a device with a stored sign-in and a note, just started again.
func kept(t *testing.T) (*vault, *Keeper) {
	t.Helper()
	v := &vault{items: map[string]string{}}
	k := &Keeper{Vault: v, Dir: t.TempDir()}
	if err := k.Keep(me, api.Session{Cookie: "FIRST"}); err != nil {
		t.Fatal(err)
	}
	st, _, _, err := k.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put("edit-1", "NOTE TEXT"); err != nil {
		t.Fatal(err)
	}
	return v, restart(k)
}

func restart(k *Keeper) *Keeper { return &Keeper{Vault: k.Vault, Dir: k.Dir} }

func signedOut(t *testing.T, k *Keeper) {
	t.Helper()
	acc, session, err := k.Load()
	if acc != nil || session != (api.Session{}) || err != nil {
		t.Fatal("the account came back after its sign-out", acc, err)
	}
	if _, _, _, err := k.Open(); err == nil {
		t.Fatal("its notes open")
	}
	if text := k.Vault.(*vault).items[sessionItem]; text != "" {
		t.Fatal("its item is still stored")
	}
	if left, _ := os.ReadDir(filepath.Join(k.Dir, "accounts")); len(left) != 0 {
		t.Fatal("its notes are still on disk", left)
	}
	if _, err := os.Lstat(filepath.Join(k.Dir, endedFile)); err == nil {
		t.Fatal("the note about the sign-out is still there")
	}
}

func TestSignOutAfterAFailedWrite(t *testing.T) {
	v, k := kept(t)
	if acc, _, err := k.Load(); acc == nil || err != nil {
		t.Fatal(err)
	}
	v.noSet = true
	if err := k.Keep(me, api.Session{Cookie: "SECOND"}); err != nil || k.Persistent() {
		t.Fatal("the write did not fail", err)
	}
	if err := k.Forget(); err != nil {
		t.Fatal(err)
	}
	if v.items[sessionItem] != "" { // now, not only at the next start
		t.Fatal("the stored item was left")
	}
	v.noSet = false
	signedOut(t, k)
	signedOut(t, restart(k))
}

// The Secret Service is gone at sign-out, whether it answered at the start or not.
func TestSignOutThatCannotDelete(t *testing.T) {
	for name, c := range map[string]struct{ start, end func(*vault) }{
		"gone from the start":  {func(v *vault) { v.down = true }, func(*vault) {}},
		"gone later":           {func(*vault) {}, func(v *vault) { v.down = true }},
		"refuses to delete":    {func(*vault) {}, func(v *vault) { v.noDelete = true }},
		"only says it deleted": {func(*vault) {}, func(v *vault) { v.silent = true }},
	} {
		t.Run(name, func(t *testing.T) {
			v, k := kept(t)
			c.start(v)
			_, _, _ = k.Load()
			if err := k.Keep(me, api.Session{Cookie: "SECOND"}); err != nil {
				t.Fatal(err)
			}
			c.end(v)
			if err := k.Forget(); !errors.Is(err, ErrLeftBehind) {
				t.Fatal("not told:", err)
			}
			if v.items[sessionItem] == "" {
				t.Fatal("this test left nothing behind")
			}
			if n, all := files(t, filepath.Join(k.Dir, "accounts")); n != 0 {
				t.Fatal("notes left on disk", string(all))
			}
			if b, err := os.ReadFile(filepath.Join(k.Dir, endedFile)); err != nil || len(b) != 0 {
				t.Fatal("the note about it is missing, or says more than it has to", err)
			}
			// The next start, and the one after: told again, never opened.
			for range 2 {
				k = restart(k)
				if acc, session, err := k.Load(); acc != nil || session != (api.Session{}) || !errors.Is(err, ErrLeftBehind) {
					t.Fatal("the ended sign-in was used", acc, err)
				}
				v.down, v.noDelete, v.silent = false, true, false // it answers reads, and still does not delete
			}
			v.noDelete = false
			signedOut(t, restart(k))
			signedOut(t, restart(k))
		})
	}
}

// A new sign-in replaces an item that was left behind, and is there at the next start.
func TestSignInAfterASignOutThatCouldNotDelete(t *testing.T) {
	v, k := kept(t)
	v.noDelete = true
	if err := k.Forget(); !errors.Is(err, ErrLeftBehind) {
		t.Fatal(err)
	}
	v.noSet = true
	if err := k.Keep(me, api.Session{Cookie: "MEMORY"}); err != nil || k.Persistent() {
		t.Fatal(err)
	}
	if acc, _, err := restart(k).Load(); acc != nil || !errors.Is(err, ErrLeftBehind) {
		t.Fatal("a sign-in in memory made the old item usable again", err)
	}
	v.noSet = false
	if err := k.Keep(me, api.Session{Cookie: "NEXT"}); err != nil || !k.Persistent() {
		t.Fatal(err)
	}
	if acc, session, err := restart(k).Load(); acc == nil || err != nil || session.Cookie != "NEXT" {
		t.Fatal("the new sign-in was refused", err)
	}
}

func TestSignOutThatCannotBeNoted(t *testing.T) {
	v, k := kept(t)
	v.noDelete = true
	if err := os.Mkdir(filepath.Join(k.Dir, endedFile), 0o700); err != nil { // in the way of the file
		t.Fatal(err)
	}
	if err := k.Forget(); !errors.Is(err, ErrMayReturn) {
		t.Fatal(err)
	}
}

// The item holds the key of the notes. When the Secret Service answers only after the start, signing
// in again must not replace that key: unsent edits would be lost.
func TestSignInWhenTheSecretServiceComesBack(t *testing.T) {
	v, k := kept(t)
	v.down = true
	if _, _, err := k.Load(); err == nil {
		t.Fatal("no error")
	}
	v.down = false
	if err := k.Keep(me, api.Session{Cookie: "SECOND"}); err != nil {
		t.Fatal(err)
	}
	st, _, _, err := k.Open()
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if ok, err := st.Get("edit-1", &got); !ok || err != nil || got != "NOTE TEXT" {
		t.Fatal("the unsent edit is gone", ok, err)
	}
}
