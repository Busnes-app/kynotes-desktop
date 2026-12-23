package account

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
)

func note(t *testing.T, k *Keeper) string {
	t.Helper()
	st, _, _, err := k.Open()
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if _, err := st.Get("edit-1", &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// The address and the user ID are what the server says. Whoever has another key gets nothing of
// what is kept, and what is kept stays as it is until the person decides.
func TestTheSameUserIDWithAnotherKeyOpensNothing(t *testing.T) {
	otherDevice := me
	otherDevice.DeviceID = "dev_2"
	otherUser := identity(nil)
	otherUser.UserID = "usr_2"
	noKey := me
	noKey.Private = nil
	for name, c := range map[string]struct {
		who engine.Account
		kin Kin
	}{
		"the same key":     {me, Same},
		"another key":      {identity(nil), Rekeyed},
		"another device":   {otherDevice, Rekeyed},
		"no key":           {noKey, Rekeyed},
		"another user":     {otherUser, Other},
		"its older format": {engine.Account{Origin: me.Origin, UserID: me.UserID, DeviceID: me.DeviceID, Private: me.Private[1:33]}, Rekeyed},
	} {
		t.Run(name, func(t *testing.T) {
			v, k := kept(t)
			item := v.items[sessionItem]
			if kin := k.Relate(c.who); kin != c.kin {
				t.Fatal(kin)
			}
			err := k.Keep(c.who, api.Session{Cookie: "NEXT"})
			if (err == nil) != (c.kin == Same) {
				t.Fatal(err)
			}
			if c.kin == Same {
				if note(t, k) != "NOTE TEXT" {
					t.Fatal("the unsent edit is gone")
				}
				return
			}
			if !errors.Is(err, ErrStranger) || v.items[sessionItem] != item {
				t.Fatal("the stored sign-in was touched", err)
			}
			if acc, _, err := restart(k).Load(); err != nil || acc.Username != me.Username {
				t.Fatal(err)
			}
			if k = restart(k); k.Relate(me) != Same || k.Keep(me, api.Session{}) != nil || note(t, k) != "NOTE TEXT" {
				t.Fatal("the owner's notes were touched")
			}
		})
	}
}

// The three ways on: the key was upgraded, the person says that the new key is theirs, or the old
// account is signed out first.
func TestWaysOnWithAnotherKey(t *testing.T) {
	t.Run("upgraded", func(t *testing.T) {
		classical := me
		classical.Private = me.Private[1:33]
		k := &Keeper{Vault: &vault{items: map[string]string{}}, Dir: t.TempDir()}
		if err := k.Keep(classical, api.Session{}); err != nil {
			t.Fatal(err)
		}
		st, _, _, err := k.Open()
		if err != nil {
			t.Fatal(err)
		}
		st.Put("edit-1", "NOTE TEXT")
		if k = restart(k); k.Relate(identity(nil)) != Rekeyed || k.Relate(me) != Same {
			t.Fatal("the upgraded key is not known again, or any key is")
		}
		if err := k.Keep(me, api.Session{}); err != nil || note(t, k) != "NOTE TEXT" {
			t.Fatal(err)
		}
		if k = restart(k); k.Relate(classical) != Rekeyed {
			t.Fatal("the way back is open")
		}
	})
	t.Run("replaced", func(t *testing.T) {
		_, k := kept(t)
		mine := identity(nil)
		if err := k.Adopt(mine, api.Session{Cookie: "NEXT"}); err != nil || note(t, k) != "NOTE TEXT" {
			t.Fatal("the unsent edit is gone", err)
		}
		k = restart(k)
		if acc, s, err := k.Load(); err != nil || acc == nil || s.Cookie != "NEXT" || note(t, k) != "NOTE TEXT" {
			t.Fatal(err)
		}
		if k.Relate(mine) != Same || k.Relate(me) != Rekeyed {
			t.Fatal("the new key does not count")
		}
		other := identity(nil)
		other.UserID = "usr_2"
		if err := k.Adopt(other, api.Session{}); !errors.Is(err, ErrStranger) {
			t.Fatal("another user ID was adopted", err)
		}
	})
	t.Run("signed out", func(t *testing.T) {
		v, k := kept(t)
		_, trust, save, err := func() (any, *engine.Trust, func(*engine.Trust) error, error) {
			k.Load()
			a, b, c, d := k.Open()
			return a, b, c, d
		}()
		if err != nil {
			t.Fatal(err)
		}
		trust.Pins = map[string]string{"usr_9": "PINNED"}
		if err := save(trust); err != nil {
			t.Fatal(err)
		}
		if err := k.Forget(); err != nil {
			t.Fatal(err)
		}
		// The key trust outlives the sign-out, and it is the old key's too.
		k = restart(k)
		next := identity(nil)
		if k.Relate(me) != Nobody || k.Relate(next) != Rekeyed || !errors.Is(k.Keep(next, api.Session{}), ErrStranger) {
			t.Fatal("another key got this one's key trust")
		}
		if err := k.ForgetTrust(next); err != nil || k.Relate(next) != Nobody {
			t.Fatal(err)
		}
		if err := k.Keep(next, api.Session{}); err != nil {
			t.Fatal(err)
		}
		if _, trust, _, err = k.Open(); err != nil || len(trust.Pins) != 0 || note(t, k) != "" || len(v.items) != 2 {
			t.Fatal(err, trust)
		}
	})
}

// While the password store does not answer nobody can tell whose item it holds. A sign-in then
// neither writes over it nor deletes the notes it opens; nor does that sign-in's end.
func TestASilentPasswordStoreLosesNobodysNotes(t *testing.T) {
	for name, who := range map[string]engine.Account{"the same person": me, "another key": identity(nil)} {
		t.Run(name, func(t *testing.T) {
			v, k := kept(t)
			v.down = true
			if _, _, err := k.Load(); err == nil {
				t.Fatal("no error")
			}
			if err := k.Keep(who, api.Session{Cookie: "MEMORY"}); err != nil || k.Persistent() || note(t, k) != "" {
				t.Fatal(err)
			}
			st, _, _, _ := k.Open()
			st.Put("edit-1", "TYPED IN MEMORY")
			v.down = false
			k.Renew(api.Session{Cookie: "RENEWED"})
			// Signed in again after the session ended: the unsent edits in memory are still there.
			if err := k.Keep(who, api.Session{Cookie: "AGAIN"}); err != nil || k.Persistent() || note(t, k) != "TYPED IN MEMORY" {
				t.Fatal(err)
			}
			next := restart(k)
			if _, s, err := next.Load(); err != nil || s.Cookie != "FIRST" || note(t, next) != "NOTE TEXT" {
				t.Fatal("the stored account was touched", err)
			}
			if who.DeviceID != me.DeviceID || name == "the same person" {
				return
			}
			v.down = true
			if err := k.Forget(); err != nil {
				t.Fatal(err)
			}
			v.down = false
			next = restart(k)
			if _, _, err := next.Load(); err != nil || note(t, next) != "NOTE TEXT" {
				t.Fatal("somebody else's sign-out deleted these notes", err)
			}
		})
	}
}

// Something in the store that is no sign-in is replaced, not kept for ever.
func TestAnUnreadableItemIsReplaced(t *testing.T) {
	v := &vault{items: map[string]string{sessionItem: "{"}}
	k := &Keeper{Vault: v, Dir: t.TempDir()}
	if acc, _, err := k.Load(); acc != nil || err == nil {
		t.Fatal(acc, err)
	}
	if err := k.Keep(me, api.Session{Cookie: "NEXT"}); err != nil || !k.Persistent() {
		t.Fatal(err)
	}
	if _, s, err := restart(k).Load(); err != nil || s.Cookie != "NEXT" {
		t.Fatal(err)
	}
}

// An item whose notes folder is gone is what a sign-out leaves that could neither delete the item
// nor say so. It is not opened. It is not deleted either: the folder may be on a disk that is away.
func TestAnItemWithoutItsNotesIsNotOpened(t *testing.T) {
	v, k := kept(t)
	away := filepath.Join(t.TempDir(), "accounts")
	if err := os.Rename(filepath.Join(k.Dir, "accounts"), away); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if acc, s, err := k.Load(); acc != nil || s != (api.Session{}) || !errors.Is(err, ErrNoNotes) || v.items[sessionItem] == "" {
			t.Fatal(acc, err)
		}
	}
	if err := os.Rename(away, filepath.Join(k.Dir, "accounts")); err != nil {
		t.Fatal(err)
	}
	if err := k.Keep(me, api.Session{}); err != nil || note(t, k) != "NOTE TEXT" {
		t.Fatal(err)
	}
}

// Both ways to end the stored sign-in fail. The sign-out says so, can go on, and is finished once
// one of them works; and even if it is not, the next start does not open the account.
func TestSignOutThatCanNeitherDeleteNorNote(t *testing.T) {
	for name, mend := range map[string]func(*vault, string){
		"the store answers":    func(v *vault, _ string) { v.noDelete = false; v.down = false },
		"the folder can write": func(_ *vault, note string) { os.Remove(note) },
	} {
		t.Run(name, func(t *testing.T) {
			v, k := kept(t)
			if _, _, err := k.Load(); err != nil {
				t.Fatal(err)
			}
			v.noDelete = true
			inTheWay := filepath.Join(k.Dir, endedFile)
			if err := os.Mkdir(inTheWay, 0o700); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(filepath.Join(inTheWay, "x"), nil, 0o600) // so that it cannot be removed as a note
			for range 3 {
				if err := k.Forget(); !errors.Is(err, ErrMayReturn) {
					t.Fatal(err)
				}
			}
			os.RemoveAll(inTheWay) // whatever noted nothing is gone at the next start
			if acc, _, err := restart(k).Load(); acc != nil || !errors.Is(err, ErrNoNotes) {
				t.Fatal("the ended account was opened", acc, err)
			}
			mend(v, inTheWay)
			err := k.Forget()
			if v.noDelete && !errors.Is(err, ErrLeftBehind) || !v.noDelete && err != nil {
				t.Fatal(err)
			}
		})
	}
}
