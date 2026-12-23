package engine

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Busnes-app/ky-primitives/kt"
	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// member is a notebook member as the server lists it, with the identity it shows for them.
type member struct {
	api.Member
	identity *api.Identity
}

func isSteward(role string) bool { return role == "owner" || role == "admin" }

// keyState is what this device remembers per notebook, and every field was proven by a key it
// accepted. The generations a server only reports are not here: one number that is too high would
// close the notebook for good. They are in book, where the next report replaces them.
type keyState struct {
	Mark    int64             `json:"mark"`              // highest generation accepted from itself or a current steward; only rises
	Digests map[string]string `json:"digests"`           // generation → SHA-256 of the key accepted for it
	Objects int64             `json:"objects,omitempty"` // 2 once the migration marker was seen
}

// Trust outlives sign-out: forgetting it would let a server start over with keys of its choosing.
type Trust struct {
	Pins       map[string]string    `json:"pins"`     // user ID → identity public key, pinned on first contact
	Verified   map[string]string    `json:"verified"` // user ID → the pinned key the user compared in person
	Changed    map[string]string    `json:"changed"`  // user ID → a different key the server showed since
	Names      map[string]string    `json:"names"`    // user ID → last username the server gave
	Containers map[string]*keyState `json:"containers"`
}

func (t *Trust) init() *Trust {
	for _, m := range []*map[string]string{&t.Pins, &t.Verified, &t.Changed, &t.Names} {
		if *m == nil {
			*m = map[string]string{}
		}
	}
	if t.Containers == nil {
		t.Containers = map[string]*keyState{}
	}
	return t
}

func (t *Trust) clone() *Trust {
	c := &Trust{Pins: maps.Clone(t.Pins), Verified: maps.Clone(t.Verified), Changed: maps.Clone(t.Changed), Names: maps.Clone(t.Names), Containers: map[string]*keyState{}}
	for id, k := range t.Containers {
		s := *k
		s.Digests = maps.Clone(k.Digests)
		c.Containers[id] = &s
	}
	return c.init()
}

// state is a copy of what is remembered of a notebook's keys.
func (t *Trust) state(container string) keyState {
	if k := t.Containers[container]; k != nil {
		return *k
	}
	return keyState{}
}

// amendTrust is the only way trust changes: all of change is stored, or none of it is in force.
// Checks come before the call. The caller holds e.mu.
func (e *Engine) amendTrust(change func(t *Trust)) error {
	next := e.trust.clone()
	change(next)
	if err := e.saveTrust(next); err != nil {
		return err
	}
	e.trust = next
	return nil
}

// ErrRollback: the server reports an older sharing state than this device has seen.
var ErrRollback = errors.New("The server shows an older state of this notebook's keys than this device has already seen. Nothing was opened or saved.")

// KeyChangedError: a current owner or admin's identity key differs from its pin.
type KeyChangedError struct{ UserID, Username, now string }

func (e *KeyChangedError) Error() string {
	return "The encryption key of " + clean(cmp.Or(e.Username, e.UserID)) + " changed. Compare it with them in Settings, Colleague keys, before this notebook syncs again."
}

// check refuses a server that reports a lower generation than one this device holds a key of, or no
// key at all for a notebook that has one.
func (k *keyState) check(c api.Container) error {
	if c.KeyGeneration < k.Mark || c.SharedGeneration < 1 && k.Mark > 0 {
		return ErrRollback
	}
	return nil
}

// self is this account's identity.
type self struct {
	userID, deviceID string
	raw              []byte
	orgID            string
}

type openedRing struct {
	ring  map[int64][]byte
	fresh []member // stewards pinned on first contact
	known keyState
}

// openKeyring ports the web client's openKeyring
// (KyNotes-server web/src/keyring.ts, cmd/kynotes-mcp/trust.go): a key is accepted only from this identity, a
// current owner or admin whose identity key matches its pin (first contact pins it), or, below
// this bridge's own mark, any identity pinned before this call. The first key per generation
// wins, across runs through the stored digest. A changed steward key is an error, never trusted.
// It records nothing: what may be stored is in the result, and an error has none. These are the
// checks teamkeys/authority.go asks of whoever opens an envelope. reported is the generation the
// server calls the current one.
func openKeyring(containerID string, rows []api.Envelope, me self, members []member, pins map[string]string, known keyState, reported int64) (openedRing, error) {
	out := openedRing{ring: map[int64][]byte{}, known: known}
	out.known.Digests = map[string]string{}
	for g, d := range known.Digests {
		out.known.Digests[g] = d
	}
	var pinnedKeys [][]byte
	for _, k := range pins {
		if raw, err := base64.StdEncoding.DecodeString(k); err == nil && teamkeys.ValidatePublicIdentity(raw) == nil {
			pinnedKeys = append(pinnedKeys, raw)
		}
	}
	accept := func(generation int64, key []byte) bool {
		sum := sha256.Sum256(key)
		digest := hex.EncodeToString(sum[:])
		g := strconv.FormatInt(generation, 10)
		if prior, ok := out.ring[generation]; ok {
			return bytes.Equal(prior, key)
		}
		if stored, ok := out.known.Digests[g]; ok && stored != digest {
			return false
		}
		out.ring[generation], out.known.Digests[g] = key, digest
		return true
	}
	open := func(alg string, envelope []byte, generation int64, sender []byte) []byte {
		if len(me.raw) == teamkeys.PQPrivateBytes && alg != teamkeys.PQEnvelopeAlg && generation >= reported {
			return nil
		}
		if generation < 1 || generation > math.MaxUint32 {
			return nil
		}
		key, err := teamkeys.OpenIdentityEnvelope(alg, envelope, me.raw, me.orgID, containerID, uint32(generation), me.deviceID, sender)
		if err != nil {
			return nil
		}
		return key
	}
	newPins := map[string]string{}
	type row struct {
		alg        string
		envelope   []byte
		generation int64
	}
	var deferred []row
	for _, r := range rows {
		// v3 is sealed today; v2 rows written before it still open.
		if r.DeviceID != me.deviceID || (r.Alg != teamkeys.PQEnvelopeAlg && r.Alg != teamkeys.EnvelopeAlg && r.Alg != teamkeys.LegacyEnvelopeAlg) {
			continue
		}
		envelope, err := base64.StdEncoding.DecodeString(r.Envelope)
		if err != nil {
			continue
		}
		sender, err := teamkeys.EnvelopeSender(r.Alg, envelope)
		if err != nil {
			continue
		}
		var key []byte
		var steward *member
		if sender == me.deviceID {
			pub, _ := teamkeys.IdentityPublic(me.raw)
			key = open(r.Alg, envelope, r.KeyGeneration, pub)
		} else {
			for i := range members {
				if m := &members[i]; m.identity != nil && m.identity.DeviceID == sender && m.UserID != me.userID && isSteward(m.Role) && userID.MatchString(m.UserID) {
					steward = m
				}
			}
			if steward != nil {
				pub, err := base64.StdEncoding.DecodeString(steward.identity.PublicKey)
				if err != nil || teamkeys.ValidatePublicIdentity(pub) != nil {
					continue
				}
				pinned, ok := pins[steward.UserID]
				if !ok {
					pinned, ok = newPins[steward.UserID]
				}
				if ok && !sameKey(pinned, steward.identity.PublicKey) {
					return openedRing{}, &KeyChangedError{UserID: steward.UserID, Username: steward.Username, now: steward.identity.PublicKey}
				}
				key = open(r.Alg, envelope, r.KeyGeneration, pub)
			}
		}
		if key == nil {
			deferred = append(deferred, row{r.Alg, envelope, r.KeyGeneration})
			continue
		}
		if !accept(r.KeyGeneration, key) {
			continue
		}
		out.known.Mark = max(out.known.Mark, r.KeyGeneration)
		if steward != nil {
			if _, ok := pins[steward.UserID]; !ok {
				if _, ok := newPins[steward.UserID]; !ok {
					newPins[steward.UserID] = steward.identity.PublicKey
					out.fresh = append(out.fresh, *steward)
				}
			}
		}
	}
	// History from identities pinned before this call, strictly below the mark.
	for _, d := range deferred {
		if d.generation >= out.known.Mark {
			continue
		}
		for _, sender := range pinnedKeys {
			if key := open(d.alg, d.envelope, d.generation, sender); key != nil {
				accept(d.generation, key)
				break
			}
		}
	}
	return out, nil
}

func sameKey(a, b string) bool {
	x, err1 := base64.StdEncoding.DecodeString(a)
	y, err2 := base64.StdEncoding.DecodeString(b)
	return err1 == nil && err2 == nil && teamkeys.ValidatePublicIdentity(x) == nil && bytes.Equal(x, y)
}

// readKey is keyring.ts readKeys: a row opens only with its own generation's key, at or above
// the first keyed generation.
func readKey(ring map[int64][]byte, shared, generation int64) []byte {
	if shared == 0 || generation < shared {
		return nil
	}
	return ring[generation]
}

// userID is the server's user ID format; a member reported with any other ID is never trusted or shown.
var userID = regexp.MustCompile(`^usr_[0-9a-hjkmnp-tv-z]{26}$`)

// clean is pins.ts displayName's sanitizer: one line, no control, bidi or zero-width characters, 64 runes.
func clean(s string) string {
	var out []rune
	space := false
	for _, r := range s {
		if r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x61c || r >= 0x200b && r <= 0x200f || r >= 0x2028 && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0xfeff || r == ' ' || r == '\t' {
			space = len(out) > 0
			continue
		}
		if space {
			out = append(out, ' ')
			space = false
		}
		out = append(out, r)
	}
	if len(out) > 64 {
		return string(out[:63]) + "…"
	}
	return string(out)
}

// Colleague is a pinned key as Settings shows it. Everything is computed here from the keys.
type Colleague struct {
	UserID             string `json:"userId"`
	Name               string `json:"name"`
	Pinned             string `json:"pinned"`
	Fingerprint        string `json:"fingerprint"`
	SafetyNumber       string `json:"safetyNumber"`
	Verified           bool   `json:"verified"`
	ChangedTo          string `json:"changedTo"`
	ChangedFingerprint string `json:"changedFingerprint"`
}

func (t *Trust) colleagues(ownPublic []byte) []Colleague {
	out := []Colleague{}
	own := sha256.Sum256(ownPublic)
	for id, pin := range t.Pins {
		c := Colleague{UserID: id, Name: clean(cmp.Or(t.Names[id], id)), Pinned: pin, Fingerprint: fingerprint(pin), ChangedTo: t.Changed[id]}
		c.Verified = t.Verified[id] == pin && c.ChangedTo == ""
		if raw, err := base64.StdEncoding.DecodeString(pin); err == nil {
			theirs := sha256.Sum256(raw)
			if s, err := kt.SafetyNumber("kynotes", own[:], theirs[:]); err == nil {
				c.SafetyNumber = s.Digits()
			}
		}
		if c.ChangedTo != "" {
			c.ChangedFingerprint = fingerprint(c.ChangedTo)
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Colleague) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.UserID, b.UserID))
	})
	return out
}

func fingerprint(public string) string {
	raw, err := base64.StdEncoding.DecodeString(public)
	if err != nil || len(raw) == 0 {
		return "unreadable key"
	}
	sum := sha256.Sum256(raw)
	h := hex.EncodeToString(sum[:])
	var groups []string
	for i := 0; i < len(h); i += 4 {
		groups = append(groups, h[i:i+4])
	}
	return strings.Join(groups, " ")
}
