//go:build kynotes_loopback

package engine

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/notecrypto"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// rotate mints the next key as the owner's browser does, without sealing the name again: that is
// the browser's next request.
func (f *fake) rotate(owner *person, container string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, key := f.containers[container], randomKey()
	b.generation++
	env, err := teamkeys.SealPQEnvelope(key, owner.public, fakeOrg, container, uint32(b.generation), owner.device, owner.private, owner.device)
	if err != nil {
		f.t.Fatal(err)
	}
	b.envelopes = append(b.envelopes, api.Envelope{DeviceID: owner.device, KeyGeneration: b.generation, Alg: teamkeys.PQEnvelopeAlg, Envelope: b64(env)})
	return key
}

func (f *fake) setName(container string, sealed []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[container].meta = b64(sealed)
	f.containers[container].metaVersion++
}

func sealName(t *testing.T, key []byte, container, name string, marked bool) []byte {
	t.Helper()
	sealed, err := notecrypto.SealContainerName(key, container, name, marked)
	must(t, err)
	return sealed
}

// sealOldName writes the format from before the upgrade, which notecrypto only reads.
func sealOldName(t *testing.T, key []byte, container, name string) []byte {
	t.Helper()
	sub, err := hkdf.Key(sha256.New, key, []byte(container), "kynotes/container-meta/v1", 32)
	must(t, err)
	block, err := aes.NewCipher(sub)
	must(t, err)
	gcm, err := cipher.NewGCM(block)
	must(t, err)
	nonce := make([]byte, gcm.NonceSize())
	return gcm.Seal(nonce, nonce, []byte(`{"name":"`+name+`"}`), nil)
}

// named is pair with the parts these tests change.
func named(t *testing.T) (f *fake, a, b *Engine, me *person, book, page string, key []byte) {
	f, a, b, book, page = pair(t)
	for _, p := range f.people {
		me = p
	}
	return f, a, b, me, book, page, a.books[book].writeKey()
}

func expectName(t *testing.T, e *Engine, name, problem string) {
	t.Helper()
	n := e.Notebooks()[0]
	if n.Name != name || !strings.Contains(n.Problem, problem) || problem == "" && n.Problem != "" {
		t.Fatalf("%q with problem %q, want %q with %q", n.Name, n.Problem, name, problem)
	}
}

// expectSync has a write a line that b reads.
func expectSync(t *testing.T, a, b *Engine, book, line string) {
	t.Helper()
	typeText(t, a, only(t, a, book, "Plan"), line)
	must(t, a.Sync(ctx, false))
	must(t, b.Sync(ctx, false))
	if got := text(t, b, only(t, b, book, "Plan")); got != line || a.Unsent() != 0 {
		t.Fatalf("%q, %d unsent", got, a.Unsent())
	}
}

func TestRotationBeforeTheNewName(t *testing.T) {
	f, a, b, me, book, _, _ := named(t)
	key := f.rotate(me, book)
	expectSync(t, a, b, book, "written between the two requests")
	expectName(t, a, "Work", "") // the name is still right, so there is nothing to say
	if g := a.books[book].Generation; g != 3 || !a.books[book].Migrated {
		t.Fatal(g, a.books[book].Migrated)
	}

	// A device that never read the name says so, and still opens the pages.
	c, _ := f.engine(f.serve(t), me, nil, nil)
	must(t, c.Sync(ctx, false))
	expectName(t, c, "Unnamed notebook", "name cannot be opened")
	if got := titles(c, book); len(got) != 1 {
		t.Fatal(got)
	}

	f.setName(book, sealName(t, key, book, "Work 2", true))
	for _, e := range []*Engine{a, b, c} {
		must(t, e.Sync(ctx, false))
		expectName(t, e, "Work 2", "")
	}
}

func TestNameThatDoesNotOpenKeepsTheLastOne(t *testing.T) {
	f, a, b, _, book, _, key := named(t)
	good := sealName(t, key, book, "Work", true)
	bad := append([]byte{}, good...)
	bad[len(bad)-1] ^= 1
	for _, sealed := range [][]byte{bad, good[:10], sealName(t, randomKey(), book, "Work", true)} {
		f.setName(book, sealed)
		expectSync(t, a, b, book, "synced with name "+b64(sealed[:8]))
		expectName(t, a, "Work", "current name cannot be opened")
	}
	// The same version with the right bytes is enough.
	f.set(func() { f.containers[book].meta = b64(good) })
	must(t, a.Sync(ctx, false))
	expectName(t, a, "Work", "")

	// Renaming replaces a broken name, with the marker.
	f.setName(book, bad)
	must(t, b.Sync(ctx, false))
	must(t, b.RenameNotebook(ctx, book, "Garden"))
	must(t, a.Sync(ctx, false))
	expectName(t, a, "Garden", "")
	expectName(t, b, "Garden", "")
}

func TestNameFromBeforeTheUpgradeIsRefused(t *testing.T) {
	for what, older := range map[string]func(*testing.T, *fake, *person, string, []byte) []byte{
		"unmarked": func(t *testing.T, _ *fake, _ *person, book string, key []byte) []byte {
			return sealName(t, key, book, "Old", false)
		},
		"old format": func(t *testing.T, _ *fake, _ *person, book string, key []byte) []byte {
			return sealOldName(t, key, book, "Old")
		},
		"unmarked, under the key before a rotation": func(t *testing.T, f *fake, me *person, book string, key []byte) []byte {
			f.rotate(me, book)
			return sealName(t, key, book, "Old", false)
		},
		"old format, under the key before a rotation": func(t *testing.T, f *fake, me *person, book string, key []byte) []byte {
			f.rotate(me, book)
			return sealOldName(t, key, book, "Old")
		},
	} {
		t.Run(what, func(t *testing.T) {
			f, a, _, me, book, page, key := named(t)
			f.setName(book, older(t, f, me, book, key))
			typeText(t, a, page, "kept here")
			must(t, a.Sync(ctx, false))
			expectName(t, a, "Work", errOldName.Error())
			if a.Unsent() != 1 || f.objects[page].version != 1 {
				t.Fatal("something was sent to a server that went back", a.Unsent(), f.objects[page].version)
			}
			if !a.books[book].Migrated {
				t.Fatal("the marker was forgotten")
			}

			// The right name again: the notebook goes on and the edit is sent.
			must(t, a.Sync(ctx, false))
			expectName(t, a, "Work", errOldName.Error())
			current := key
			if f.containers[book].generation == 3 {
				current = f.rotate(me, book)
			}
			f.setName(book, sealName(t, current, book, "Work", true))
			must(t, a.Sync(ctx, false))
			expectName(t, a, "Work", "")
			if a.Unsent() != 0 || f.objects[page].version != 2 {
				t.Fatal("the edit was not sent", a.Unsent(), f.objects[page].version)
			}
		})
	}
}
