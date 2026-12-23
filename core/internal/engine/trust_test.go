//go:build kynotes_loopback

package engine

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// Whatever the server shows, an envelope that opens is not enough: nothing is recorded, pinned or
// used before its sender's key, role and generation are checked.
func TestNothingIsRecordedBeforeItIsProven(t *testing.T) {
	f := newFake(t)
	srv := f.serve(t)
	owner, reader, other := f.person(), f.person(), f.person()
	a, _ := f.engine(srv, owner, nil, nil)
	book, err := a.CreateNotebook(ctx, "Shared")
	must(t, err)
	must(t, a.Sync(ctx, false))
	f.share(a, owner, reader, book, "reader")
	c := f.containers[book]
	good, generation, shared := c.envelopes, c.generation, c.shared
	forged := make([]byte, 32)
	// seal wraps a key of the attacker's choosing with one identity and names a sender for it.
	seal := func(by, named *person, g int64) api.Envelope {
		env, err := teamkeys.SealPQEnvelope(forged, reader.public, fakeOrg, book, uint32(g), reader.device, by.private, named.device)
		must(t, err)
		return api.Envelope{DeviceID: reader.device, KeyGeneration: g, Alg: teamkeys.PQEnvelopeAlg, Envelope: b64(env)}
	}

	var stored []byte                            // the trust on disk
	refuse := func(*Trust) bool { return false } // which trust the disk does not take
	open := func(trust *Trust) *Engine {
		e, _ := f.engine(srv, reader, nil, trust)
		e.saveTrust = func(next *Trust) error {
			if refuse(next) {
				return errors.New("the disk is full")
			}
			stored, _ = json.Marshal(next)
			return nil
		}
		return e
	}
	reset := func() {
		refuse = func(*Trust) bool { return false }
		f.set(func() {
			c.envelopes, c.generation, c.shared, owner.shown = good, generation, shared, b64(owner.public)
			delete(c.roles, other.id)
		})
	}

	// First contact, with envelopes that prove nothing.
	for name, attack := range map[string]func(){
		"from an editor":          func() { c.roles[other.id] = "editor"; c.envelopes = []api.Envelope{seal(other, other, generation)} },
		"from somebody not in it": func() { c.envelopes = []api.Envelope{seal(other, other, generation)} },
		"in the owner's name":     func() { c.envelopes = []api.Envelope{seal(other, owner, generation)} },
		"for another generation": func() {
			e := seal(owner, owner, generation+1)
			e.KeyGeneration = generation
			c.envelopes = []api.Envelope{e}
		},
		"from an editor, as past": func() { c.roles[other.id] = "editor"; c.envelopes = []api.Envelope{seal(other, other, generation-1)} },
	} {
		reset()
		f.set(attack)
		e := open(nil)
		must(t, e.Sync(ctx, false))
		k := e.trust.state(book)
		if len(e.trust.Pins)+len(e.trust.Names)+len(e.trust.Verified)+len(k.Digests) != 0 || k.Mark != 0 || len(e.books[book].ring) != 0 {
			t.Errorf("%s: recorded %+v %+v", name, e.trust, k)
		}
	}

	// A device that knows the notebook.
	reset()
	e := open(nil)
	must(t, e.Sync(ctx, false))
	if e.trust.Pins[owner.id] != b64(owner.public) || len(e.books[book].ring) == 0 || len(e.trust.Verified) != 0 {
		t.Fatalf("the honest notebook did not open, or its owner counts as verified: %+v", e.trust)
	}
	known := string(stored)
	again := func() *Engine {
		var trust Trust
		must(t, json.Unmarshal([]byte(known), &trust))
		stored = []byte(known)
		return open(&trust)
	}
	for name, attack := range map[string]func(){
		"an older generation":                func() { c.generation-- },
		"an older sharing state":             func() { c.shared-- },
		"another key for a known generation": func() { c.envelopes = []api.Envelope{seal(owner, owner, generation)} },
		"a stranger's key for the past":      func() { c.envelopes = append([]api.Envelope{seal(other, other, generation-1)}, good...) },
	} {
		reset()
		f.set(attack)
		e := again()
		must(t, e.Sync(ctx, false))
		if string(stored) != known {
			t.Errorf("%s was recorded:\n%s\n%s", name, known, stored)
		}
	}

	// A changed key is remembered as changed; the pin stays and nothing opens.
	reset()
	f.set(func() {
		owner.shown = b64(other.public)
		c.envelopes = []api.Envelope{seal(other, owner, generation+1)}
		c.generation++
	})
	e = again()
	must(t, e.Sync(ctx, false))
	if e.trust.Pins[owner.id] != b64(owner.public) || e.trust.Changed[owner.id] != b64(other.public) || e.trust.state(book).Mark != generation || len(e.books[book].ring) != 0 {
		t.Errorf("a changed key was taken: %+v", e.trust)
	}

	// A key that was accepted raises the floor, whatever generation the server reported beside it.
	reset()
	f.set(func() { c.envelopes = append([]api.Envelope{seal(owner, owner, generation+1)}, good...) })
	e = again()
	must(t, e.Sync(ctx, false))
	if e.trust.state(book).Mark != generation+1 {
		t.Fatal("the next key was not accepted", e.trust.state(book))
	}
	must(t, e.Sync(ctx, false))
	if p := e.Notebooks()[0].Problem; p != ErrRollback.Error() || len(e.books[book].ring) != 0 {
		t.Error("the server hid a rotation this device has the key of:", p)
	}

	// What cannot be stored is not in force either.
	reset()
	for name, full := range map[string]func(*Trust) bool{
		"anything": func(*Trust) bool { return true },
		"a pin":    func(t *Trust) bool { return len(t.Pins) > 0 },
	} {
		e = open(nil)
		refuse = full
		for range 2 {
			must(t, e.Sync(ctx, false))
			if k := e.trust.state(book); len(e.trust.Pins) != 0 || len(k.Digests) != 0 || k.Mark != 0 || len(e.books[book].ring) != 0 {
				t.Fatalf("used without being stored (%s): %+v", name, e.trust)
			}
		}
	}
	reset()
	must(t, e.Sync(ctx, false))
	refuse = func(*Trust) bool { return true }
	if err := e.Verify(owner.id, b64(owner.public)); err == nil || e.Colleagues()[0].Verified {
		t.Error("shown as verified without being stored", err)
	}
	reset()
	must(t, e.Verify(owner.id, b64(owner.public)))
	if !e.Colleagues()[0].Verified || e.Verify("usr_nobody", "") == nil {
		t.Error("verifying does not work")
	}
}

// openKeyring checks the role itself, also when it is handed the identity of somebody who has none.
func TestOnlyAStewardsKeyIsTaken(t *testing.T) {
	f := newFake(t)
	me, sender := f.person(), f.person()
	const book = "cnt_00000000000000000000000001"
	env, err := teamkeys.SealPQEnvelope(make([]byte, 32), me.public, fakeOrg, book, 2, me.device, sender.private, sender.device)
	must(t, err)
	rows := []api.Envelope{{DeviceID: me.device, KeyGeneration: 2, Alg: teamkeys.PQEnvelopeAlg, Envelope: b64(env)}}
	for role, taken := range map[string]bool{"owner": true, "admin": true, "editor": false, "reader": false, "": false} {
		who := member{Member: api.Member{UserID: sender.id, Role: role}, identity: &api.Identity{DeviceID: sender.device, PublicKey: sender.shown}}
		got, err := openKeyring(book, rows, self{userID: me.id, deviceID: me.device, raw: me.private, orgID: fakeOrg}, []member{who}, nil, keyState{})
		must(t, err)
		if n := len(got.ring); n != len(got.fresh) || n != len(got.known.Digests) || (n == 1) != taken || (got.known.Mark == 2) != taken {
			t.Errorf("%q: %+v", role, got)
		}
	}
}
