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
)

type vault struct {
	items map[string]string
	down  bool
}

func (v *vault) Get(i string) (string, error) {
	if v.down {
		return "", errors.New("no secret service")
	}
	return v.items[i], nil
}
func (v *vault) Set(i, s string) error {
	if v.down {
		return errors.New("no secret service")
	}
	v.items[i] = s
	return nil
}
func (v *vault) Delete(i string) error { delete(v.items, i); return nil }

var me = engine.Account{Origin: "https://notes.example.com", UserID: "usr_1", Username: "me", Private: []byte("PRIVATE-KEY")}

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
	if n, _ := files(t, dir); n != 1 {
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
