package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/notecrypto"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

var (
	errNoKey     = errors.New("This device has no key for this notebook yet. Someone who manages it has to open it in the web app first.")
	errOldName   = errors.New("The server shows this notebook as it was before its encryption upgrade. Nothing was opened or saved.")
	errStaleKeys = errors.New("keys changed")
	// ErrSignedOut: the server ended the session. Unsent edits stay on this device.
	ErrSignedOut = errors.New("Your session ended. Sign in again to keep syncing.")
)

// Sync reads and sends what changed. With sendOnly it visits only notebooks with unsent edits.
func (e *Engine) Sync(ctx context.Context, sendOnly bool) error {
	if e.api == nil {
		return nil
	}
	e.net.Lock()
	defer e.net.Unlock()
	e.mu.Lock()
	if e.expired || e.closed {
		e.mu.Unlock()
		return ErrSignedOut
	}
	e.commitAll()
	idle := sendOnly && len(e.edits) == 0
	e.mu.Unlock()
	if idle {
		return nil
	}
	err := e.sync(ctx, sendOnly)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	e.mu.Lock()
	e.online = !api.Offline(err)
	e.problem = ""
	switch {
	case api.Status(err) == http.StatusUnauthorized:
		e.expired = true
		err = ErrSignedOut
		e.notify(Event{Kind: "session"})
	case err != nil && e.online:
		e.problem = err.Error()
	case err == nil:
		e.lastSync = time.Now()
	}
	e.mu.Unlock()
	e.notify(Event{Kind: "status"})
	return err
}

func (e *Engine) sync(ctx context.Context, sendOnly bool) error {
	list, err := e.api.Containers(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	listed := map[string]bool{}
	pending := map[string]bool{}
	for _, ed := range e.edits {
		pending[ed.Container] = true
	}
	for _, c := range list {
		listed[c.ID] = true
	}
	e.commitAll() // typed while the list was on its way
	changed := false
	var ask []string
	for id, b := range e.books {
		if b.Gone == listed[id] {
			b.Gone, b.Asked, b.Confirmed, b.problem, changed = !listed[id], time.Time{}, false, "", true
			if err := e.st.Put("book-"+id, b); err != nil {
				e.mu.Unlock()
				return err
			}
			for page := range e.editors {
				if i := e.item(page); i == nil || i.Container == id {
					e.reload(page)
				}
			}
		}
		if b.Gone && !b.Confirmed && !sendOnly && time.Since(b.asking) >= keysFor && !(time.Since(b.Asked) >= 0 && time.Since(b.Asked) < goneAfter) {
			b.asking = time.Now()
			ask = append(ask, id)
		}
	}
	e.sweep()
	e.mu.Unlock()
	if changed {
		e.notify(Event{Kind: "tree"})
	}
	for _, c := range list {
		if sendOnly && !pending[c.ID] {
			continue
		}
		err := e.syncBook(ctx, c)
		e.mu.Lock()
		if b := e.books[c.ID]; b != nil {
			next := ""
			if err != nil && !api.Offline(err) {
				next = err.Error()
			}
			if b.problem != next {
				b.problem = next
				e.notify(Event{Kind: "tree"})
			}
		}
		e.mu.Unlock()
		// One notebook's trouble does not stop the others; a lost server or session does.
		if err != nil && (api.Offline(err) || api.Status(err) == http.StatusUnauthorized || ctx.Err() != nil) {
			return err
		}
	}
	for _, id := range ask {
		if err := e.askAbout(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// goneAfter is the time between the two answers that erase a notebook. A server that is restored or
// repaired within it erases nothing.
const goneAfter = 24 * time.Hour

// askAbout asks the server about one notebook that its list left out. The list alone proves nothing:
// a faulty server can send an empty one. The notebook is erased here when the server says twice, with
// goneAfter in between, that it is lost, and has not listed it in all that time. docs/PROTOCOL.md has
// what the server answers. A refusal, an error, an ended session or no answer says nothing.
func (e *Engine) askAbout(ctx context.Context, id string) error {
	lost, known, err := e.lost(ctx, id)
	if api.Status(err) == http.StatusUnauthorized || ctx.Err() != nil {
		return err
	}
	if !known {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.books[id]
	if b == nil {
		return nil
	}
	switch {
	case !lost:
		b.Asked = time.Time{}
	case time.Since(b.Asked) >= goneAfter && !b.Asked.IsZero():
		b.Confirmed = true
	default:
		b.Asked = time.Now()
	}
	if err := e.st.Put("book-"+id, b); err != nil {
		return err
	}
	e.sweep()
	return nil
}

// lost reports whether the server says that a notebook is lost to this account: it does not know the
// account as a member, or everything this device has of the notebook is deleted. known is false when
// the answer says neither yes nor no.
func (e *Engine) lost(ctx context.Context, id string) (lost, known bool, err error) {
	deleted := map[string]bool{}
	for cursor := "0"; ; {
		page, err := e.api.Changes(ctx, id, cursor)
		var refusal *api.Error
		if errors.As(err, &refusal) && refusal.Status == http.StatusNotFound && refusal.Code == "not_found" {
			return true, true, nil
		}
		if err != nil {
			return false, false, err
		}
		for _, ch := range page.Changes {
			if ch.Kind == "object" {
				deleted[ch.ID] = ch.Deleted
			}
		}
		if !page.HasMore || page.NextCursor == "" || page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, gone := range deleted {
		if !gone {
			return false, true, nil
		}
	}
	for object, o := range e.objects {
		if o.Container == id && !deleted[object] {
			return false, true, nil
		}
	}
	return true, true, nil
}

func (e *Engine) syncBook(ctx context.Context, c api.Container) error {
	err := e.openBook(ctx, c, false)
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		if err = e.send(ctx, c.ID); !errors.Is(err, errStaleKeys) || try == 2 {
			break
		}
		// The keys rotated under a save: read them again.
		list, err := e.api.Containers(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(n api.Container) bool { return n.ID == c.ID })
		if i < 0 {
			return nil // the next sync marks it gone
		}
		if err := e.openBook(ctx, list[i], true); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	return e.pull(ctx, c.ID)
}

// openBook reads a notebook's members and keys, and its name. Nothing is used before what it proved
// is stored, and nothing is stored that it did not prove.
func (e *Engine) openBook(ctx context.Context, c api.Container, force bool) error {
	e.mu.Lock()
	b := e.books[c.ID]
	if b == nil {
		b = &book{ID: c.ID, Kind: c.Kind, Unreadable: map[string]int64{}}
		e.books[c.ID] = b
	}
	if b.Unreadable == nil {
		b.Unreadable = map[string]int64{}
	}
	known := e.trust.state(c.ID)
	if err := known.check(c); err != nil {
		b.ring = nil
		e.mu.Unlock()
		return err
	}
	fresh := b.ring != nil && b.problem == "" && !force && b.Generation == c.KeyGeneration && b.Shared == c.SharedGeneration && time.Since(b.keyed) < keysFor
	if fresh && b.MetaVersion == c.MetaVersion && !b.unnamed {
		e.mu.Unlock()
		return nil
	}
	pins := maps.Clone(e.trust.Pins)
	ring, role := b.ring, b.Role
	e.mu.Unlock()

	if !fresh {
		opened, r, names, err := e.readKeys(ctx, c, pins, known)
		var changed *KeyChangedError
		if errors.As(err, &changed) {
			e.mu.Lock()
			b.ring = nil
			// The pin stays. Should this not be stored, the next sync finds the same change again.
			_ = e.amendTrust(func(t *Trust) {
				t.Changed[changed.UserID], t.Names[changed.UserID] = changed.now, changed.Username
			})
			e.mu.Unlock()
			return err
		}
		if err != nil {
			return err
		}
		e.mu.Lock()
		err = e.amendTrust(func(t *Trust) {
			for id, name := range names {
				if _, pinned := t.Pins[id]; pinned {
					t.Names[id] = name
				}
			}
			for _, m := range opened.fresh {
				t.Pins[m.UserID], t.Names[m.UserID] = m.identity.PublicKey, m.Username
			}
			t.Containers[c.ID] = &opened.known
		})
		ring, role = opened.ring, r
		e.mu.Unlock()
		if err != nil {
			return err
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	upgraded := e.trust.state(c.ID).Objects == 2
	next := book{Shared: c.SharedGeneration, Generation: c.KeyGeneration, ring: ring}
	name, unnamed := b.Name, false
	// Without the current generation's key nothing is decided about the name.
	if c.MetaCiphertext != "" && next.readKey(c.KeyGeneration) != nil {
		n, generation, marked := next.openName(c)
		if generation != 0 && !marked && upgraded {
			return errOldName
		}
		if marked && !upgraded {
			if err := e.amendTrust(func(t *Trust) { t.Containers[c.ID].Objects = 2 }); err != nil {
				return err
			}
			upgraded = true
		}
		if generation == c.KeyGeneration {
			name = n
		} else {
			unnamed = generation == 0 || n != name
		}
	}
	if upgraded && !b.Migrated {
		// Pages read as v1 before the marker are read again under its rules.
		b.Cursor = ""
		for id, o := range e.objects {
			if o.Container == c.ID {
				o.Seq = 0
				e.putObject(e.objects[id])
			}
		}
	}
	changed := b.Name != name || b.unnamed != unnamed || b.Role != role || b.keyed.IsZero()
	b.unnamed = unnamed
	b.Name, b.Role, b.Kind, b.MetaVersion, b.Migrated = name, role, c.Kind, c.MetaVersion, upgraded
	b.Generation, b.Shared, b.ring = c.KeyGeneration, c.SharedGeneration, ring
	if !fresh {
		b.keyed = time.Now()
	}
	if changed {
		e.notify(Event{Kind: "tree"})
	}
	return e.st.Put("book-"+b.ID, b)
}

// openName opens a notebook's name with the current generation's key, or else with an older one this
// device accepted, and says which. Generation 0 means that no key opens it.
//
// A rotation and the name sealed again under its key are two requests, the second made by the
// browser that rotated. Until it arrives, or when it never does, the name is still under an older
// key: that is no rollback. A name that opens without the migration marker is one, whatever its
// key, so both formats are read here and the caller refuses.
func (b *book) openName(c api.Container) (name string, generation int64, marked bool) {
	meta, _ := base64.StdEncoding.DecodeString(c.MetaCiphertext)
	for _, g := range slices.Backward(slices.Sorted(maps.Keys(b.ring))) {
		key := b.readKey(g)
		if key == nil || g > c.KeyGeneration {
			continue
		}
		if name, marked, err := notecrypto.OpenContainerName(key, c.ID, meta, true); err == nil {
			return name, g, marked
		}
	}
	return "", 0, false
}

func (e *Engine) readKeys(ctx context.Context, c api.Container, pins map[string]string, known keyState) (openedRing, string, map[string]string, error) {
	list, err := e.api.Members(ctx, c.ID)
	if err != nil {
		return openedRing{}, "", nil, err
	}
	role, names, members := "", map[string]string{}, make([]member, len(list))
	for i, m := range list {
		members[i].Member = m
		if m.UserID == e.me.UserID {
			role = m.Role
			continue
		}
		if !isSteward(m.Role) || !userID.MatchString(m.UserID) {
			continue // only stewards' keys are ever trusted
		}
		names[m.UserID] = m.Username
		if members[i].identity, err = e.api.UserIdentity(ctx, m.UserID); err != nil {
			return openedRing{}, "", nil, err
		}
	}
	rows, err := e.api.Envelopes(ctx, c.ID)
	if err != nil {
		return openedRing{}, "", nil, err
	}
	me := self{userID: e.me.UserID, deviceID: e.me.DeviceID, raw: e.me.Private, orgID: e.me.OrgID}
	opened, err := openKeyring(c.ID, rows, me, members, pins, known, c.KeyGeneration)
	return opened, role, names, err
}

// pull follows a notebook's change feed from its cursor.
func (e *Engine) pull(ctx context.Context, container string) error {
	e.mu.Lock()
	b := e.books[container]
	cursor := b.Cursor
	want := map[string]int64{}
	for id, seq := range b.Unreadable {
		want[id] = seq
	}
	e.mu.Unlock()
	if cursor == "" {
		cursor = "0"
	}
	var gone []string
	for {
		page, err := e.api.Changes(ctx, container, cursor)
		if err != nil {
			return err
		}
		for _, ch := range page.Changes {
			if ch.Kind != "object" {
				continue
			}
			if ch.Deleted {
				gone = append(gone, ch.ID)
				delete(want, ch.ID)
			} else {
				want[ch.ID] = ch.ChangeSeq
			}
		}
		stuck := page.NextCursor == cursor || page.NextCursor == ""
		if page.NextCursor != "" {
			cursor = page.NextCursor
		}
		if !page.HasMore || stuck {
			break
		}
	}

	e.mu.Lock()
	changed := false
	for _, id := range gone {
		e.commit(id) // typed a moment ago
		if ed := e.editOf(id); ed != nil && ed.Op != "delete" && ed.Container == container {
			changed = true
			if err := e.recover(ed, id); err != nil {
				e.mu.Unlock()
				return err
			}
		}
		if o := e.objects[id]; o != nil && o.Container == container {
			changed = true
			e.dropObject(id)
			e.reload(id)
		}
		delete(b.Unreadable, id)
	}
	// The server does not have these any more, and said so in an earlier answer.
	for _, ed := range e.editList() {
		if ed.lost && ed.Container == container && e.objects[ed.target()] == nil {
			changed = true
			if err := e.recover(ed, ed.target()); err != nil {
				e.mu.Unlock()
				return err
			}
		}
	}
	for id, seq := range want {
		if o := e.objects[id]; o != nil && o.Seq == seq {
			delete(want, id)
		}
	}
	e.mu.Unlock()

	type got struct {
		id     string
		object api.Object
		err    error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ids, results := make(chan string), make(chan got)
	go func() {
		defer close(ids)
		for id := range want {
			select {
			case ids <- id:
			case <-ctx.Done():
				return
			}
		}
	}()
	var workers sync.WaitGroup
	for range min(6, len(want)) {
		workers.Go(func() {
			for id := range ids {
				o, err := e.api.Object(ctx, id)
				select {
				case results <- got{id, o, err}:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	go func() { workers.Wait(); close(results) }()
	var failed error
	for g := range results {
		if g.err != nil && api.Status(g.err) != http.StatusNotFound {
			if failed == nil {
				failed = g.err
			}
			cancel()
			continue
		}
		e.mu.Lock()
		if g.err != nil && e.objects[g.id] != nil {
			b.Unreadable[g.id] = want[g.id] // listed and not found: asked for again
		} else if g.err != nil { // made but never saved
			delete(b.Unreadable, g.id)
		} else if e.accept(b, g.id, want[g.id], g.object) {
			changed = true
		}
		e.mu.Unlock()
	}
	if failed != nil {
		return failed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	b.Cursor = cursor
	if changed {
		e.notify(Event{Kind: "tree"})
	}
	return e.st.Put("book-"+b.ID, b)
}

// accept opens a fetched object and stores it. An object that does not open is remembered and
// tried again on the next sync; what was readable before stays.
func (e *Engine) accept(b *book, id string, seq int64, o api.Object) bool {
	key := b.readKey(o.Generation)
	if key != nil {
		raw, _, err := notecrypto.OpenObjectJSON(key, b.ID, id, o.Sealed, !b.Migrated)
		if err == nil {
			had := e.objects[id]
			if had != nil && had.Version > o.Version {
				return false // a save of ours landed while this was on its way
			}
			delete(b.Unreadable, id)
			e.commit(id) // typed over the version from before
			e.putObject(&object{ID: id, Container: b.ID, Raw: raw, Version: o.Version, Seq: seq, SavedAt: o.SavedAt})
			e.reload(id)
			return true
		}
	}
	_, known := b.Unreadable[id]
	b.Unreadable[id] = seq
	return !known
}

// send writes a notebook's unsent edits: folders before the pages in them.
func (e *Engine) send(ctx context.Context, container string) error {
	e.mu.Lock()
	var queue []string
	rank := func(ed *edit) int {
		if ed.Op == "delete" {
			return 3
		}
		if i := e.item(ed.ID); i != nil && i.Type != "page" {
			if i.Type == "group" {
				return 0
			}
			return 1
		}
		return 2
	}
	list := e.editList()
	slices.SortStableFunc(list, func(a, b *edit) int { return rank(a) - rank(b) })
	for _, ed := range list {
		if ed.Container == container && ed.Problem == "" {
			queue = append(queue, ed.ID)
		}
	}
	noKey := len(queue) > 0 && e.books[container].writeKey() == nil
	e.mu.Unlock()
	if noKey {
		return errNoKey
	}
	// Groups inside new groups wait a turn for their parent's ID.
	for range maxGroupDepth + 1 {
		var later []string
		for _, id := range queue {
			wait, err := e.sendOne(ctx, id)
			if err != nil {
				return err
			}
			if wait {
				later = append(later, id)
			}
		}
		if len(later) == 0 {
			return nil
		}
		queue = later
	}
	return nil
}

// sendOne sends one edit. It reports wait when the edit refers to a folder not saved yet.
func (e *Engine) sendOne(ctx context.Context, id string) (wait bool, err error) {
	for range 5 {
		e.mu.Lock()
		ed := e.edits[id]
		if ed == nil || ed.Problem != "" {
			e.mu.Unlock()
			return false, nil
		}
		// A copy waits until its original has let go of the text. After a crash in between, the
		// original writes the same copy again, and one that was sent by then would be there twice.
		if from := e.edits[e.real(ed.From)]; from != nil && from.Op == "save" && from.Problem == "" && from.textChanged() {
			e.mu.Unlock()
			return true, nil
		}
		b := e.books[ed.Container]
		if ed.Op == "delete" {
			e.mu.Unlock()
			return false, e.sendDelete(ctx, id)
		}
		if ed.Flight == nil {
			raw, ready, err := e.resolveRefs(ed)
			if err != nil || !ready {
				e.mu.Unlock()
				return !ready, err
			}
			ed.Raw = raw
			ed.Flight = &flight{Raw: raw, Idem: rand.Text(), Rev: ed.Rev, Base: ed.Base}
			if err := e.putEdit(ed); err != nil {
				e.mu.Unlock()
				return false, err
			}
		}
		f, target, container := *ed.Flight, ed.target(), ed.Container
		key, generation := b.writeKey(), b.Generation
		e.mu.Unlock()
		if key == nil {
			return false, errNoKey
		}
		if target == "" {
			if target, err = e.api.CreateObject(ctx, container); err != nil {
				return false, e.refused(id, "", err)
			}
			e.mu.Lock()
			if ed = e.edits[id]; ed != nil {
				ed.Remote = target
				err = e.putEdit(ed)
			}
			e.mu.Unlock()
			if ed == nil { // deleted meanwhile
				if err := e.api.DeleteObject(ctx, target); api.Status(err) != http.StatusNotFound {
					return false, err
				}
				return false, nil
			}
			if err != nil {
				return false, err
			}
		}
		sealed, err := notecrypto.SealObjectJSON(key, container, target, f.Raw)
		if err != nil {
			return false, err
		}
		version, err := e.api.SaveObject(ctx, target, sealed, f.Base, generation, f.Idem)
		var refusal *api.Error
		switch {
		case err == nil:
			done, err := e.saved(ctx, id, target, f, version)
			if done || err != nil {
				return false, err
			}
		case errors.As(err, &refusal) && refusal.ConflictID != "":
			if err := e.conflicted(ctx, id, target, refusal.ConflictID); err != nil {
				return false, err
			}
		case api.Status(err) == http.StatusConflict:
			return false, errStaleKeys
		default:
			return false, e.refused(id, target, err)
		}
	}
	return false, nil // still being typed in; the next sync goes on
}

func (ed *edit) target() string {
	if isLocal(ed.ID) {
		return ed.Remote
	}
	return ed.ID
}

// resolveRefs replaces references to local folders with their server IDs.
func (e *Engine) resolveRefs(ed *edit) (raw json.RawMessage, ready bool, err error) {
	i := e.item(ed.ID)
	if i == nil {
		return nil, false, ErrGone
	}
	set := map[string]any{}
	for field, id := range map[string]string{"section": i.Section, "group": i.Group} {
		if !isLocal(id) {
			continue
		}
		if to := e.real(id); to != id {
			set[field] = to
		} else if other := e.edits[id]; other != nil && other.Op == "save" && other.Problem == "" {
			return nil, false, nil
		} else {
			set[field] = nil
		}
	}
	if len(set) == 0 {
		return ed.Raw, true, nil
	}
	raw, err = withFields(ed.Raw, set)
	return raw, true, err
}

// saved records that the server has f. It reports whether nothing newer is waiting.
func (e *Engine) saved(ctx context.Context, id, target string, f flight, version int64) (done bool, err error) {
	e.mu.Lock()
	ed := e.edits[id]
	container, resolve := "", ""
	if ed != nil {
		container, resolve = ed.Container, ed.Resolve
	}
	e.mu.Unlock()
	if ed == nil {
		return true, nil
	}
	// The copy is safe on the server, so the conflict it came from can be closed.
	if resolve != "" {
		if err := e.api.ResolveConflict(ctx, resolve); err != nil && api.Status(err) != http.StatusNotFound && api.Status(err) != http.StatusForbidden {
			return false, err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.putObject(&object{ID: target, Container: container, Raw: f.Raw, Version: version, SavedAt: time.Now().UTC().Format(time.RFC3339)})
	ed = e.edits[id]
	if ed == nil || ed.Op == "delete" && id == target {
		return ed == nil, nil
	}
	if id != target {
		if err := e.renamed(id, target, ed); err != nil {
			return false, err
		}
		ed = e.edits[target]
	}
	defer e.notify(Event{Kind: "tree"})
	if ed == nil {
		return true, nil
	}
	if ed.Op == "delete" {
		e.schedule(0)
		return true, nil
	}
	if ed.Rev == f.Rev {
		e.dropEdit(target)
		if er := e.editors[target]; er != nil {
			e.notify(Event{Kind: "saved", ID: target})
		}
		return true, nil
	}
	p, _ := notecrypto.ParsePayload(f.Raw)
	ed.Base, ed.Flight, ed.Orig, ed.Resolve = version, nil, textDigest(p), ""
	if id != target { // under its new ID the next sync sends the rest
		e.schedule(sendAfter)
		return true, e.putEdit(ed)
	}
	return false, e.putEdit(ed)
}

// renamed moves everything that knows an object by its local ID to its server ID. Each step can
// be repeated, so a crash in between loses nothing.
func (e *Engine) renamed(from, to string, ed *edit) error {
	e.aliases[from] = to
	for _, other := range e.editList() {
		i := e.item(other.ID)
		if i == nil || i.Section != from && i.Group != from {
			continue
		}
		set := map[string]any{}
		if i.Section == from {
			set["section"] = to
		}
		if i.Group == from {
			set["group"] = to
		}
		raw, err := withFields(other.Raw, set)
		if err != nil {
			return err
		}
		other.Raw = raw
		if err := e.putEdit(other); err != nil {
			return err
		}
	}
	moved := *ed
	moved.ID, moved.Remote = to, ""
	if err := e.putEdit(&moved); err != nil {
		return err
	}
	if er := e.editors[from]; er != nil {
		e.editors[to] = er
		delete(e.editors, from)
	}
	e.dropEdit(from)
	e.notify(Event{Kind: "renamed", ID: from, To: to})
	return nil
}

func (e *Engine) sendDelete(ctx context.Context, id string) error {
	e.mu.Lock()
	target := e.edits[id].target()
	e.mu.Unlock()
	found := true
	if target != "" {
		err := e.api.DeleteObject(ctx, target)
		if s := api.Status(err); s == http.StatusNotFound || s == http.StatusGone {
			found, err = false, nil // the change feed says whether it is deleted
		}
		if err != nil {
			return e.refused(id, target, err)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.dropEdit(id)
	if found {
		e.dropObject(target)
	}
	return nil
}

// refused decides what becomes of an edit the server did not take.
func (e *Engine) refused(id, target string, err error) error {
	status := api.Status(err)
	switch {
	case api.Offline(err), status == 0, status == http.StatusUnauthorized:
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ed := e.edits[id]
	if ed == nil {
		return nil
	}
	if (status == http.StatusNotFound || status == http.StatusGone) && target != "" {
		ed.lost = true // nothing is given up before the change feed says that it is deleted (pull)
		return nil
	}
	ed.Problem = "The server refused this change: " + err.Error()
	if status == http.StatusForbidden {
		ed.Problem = "You can no longer change this notebook. This change is kept on this device until you discard it."
	}
	e.notify(Event{Kind: "tree"})
	e.notify(Event{Kind: "page", ID: id})
	return e.putEdit(ed)
}

// editOf is the unsent edit of the object the server calls id.
func (e *Engine) editOf(id string) *edit {
	if ed := e.edits[id]; ed != nil {
		return ed
	}
	for _, ed := range e.edits {
		if ed.Remote == id {
			return ed
		}
	}
	return nil
}

// recover keeps the text of a page someone deleted while it was being edited here. The caller holds
// e.mu.
func (e *Engine) recover(ed *edit, target string) error {
	id := ed.ID
	e.commit(id)
	ed = e.edits[id]
	i := e.item(id)
	if i != nil && i.Type == "page" && ed.textChanged() {
		if err := e.keepCopy(ed, i, " (recovered copy)", "del"+target, ""); err != nil {
			return err
		}
		e.notify(Event{Kind: "conflict", ID: id, To: e.copyID("del" + target), Text: "This page was deleted elsewhere. Your unsent text is in a recovered copy."})
	}
	e.dropEdit(id)
	e.dropObject(target)
	delete(e.editors, id)
	e.notify(Event{Kind: "tree"})
	return nil
}

func (ed *edit) textChanged() bool {
	return ed.Base == 0 || slices.Contains(ed.Fields, "body") || slices.Contains(ed.Fields, "title")
}

func (e *Engine) copyID(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return localID(sum[:])
}

// keepCopy writes the user's text as a new page beside the original, before anything is dropped.
// The seed makes a repeated run write the same page.
func (e *Engine) keepCopy(ed *edit, i *Item, suffix, seed, conflict string) error {
	title := i.Title
	if title == "" {
		title = "Untitled page"
	}
	list := e.pagesIn(i.Container, e.sectionOf(i))
	at := slices.IndexFunc(list, func(p *Item) bool { return p.ID == i.ID })
	order := ""
	if at >= 0 && i.Order != "" {
		next := ""
		if at+1 < len(list) {
			next = list[at+1].Order
		}
		order, _ = keyBetween(i.Order, next)
	}
	if order == "" {
		order = endOrder(list)
	}
	raw, err := withFields(i.raw, map[string]any{"title": title + suffix, "legacy": map[string]string{}, "order": order})
	if err != nil {
		return err
	}
	defer e.schedule(0)
	return e.putEdit(&edit{ID: e.copyID(seed), Container: i.Container, Op: "save", Raw: raw, Rev: 1, Resolve: conflict, From: ed.ID})
}

// conflicted handles a save that lost to another one. Changes to different fields are merged;
// text changed on both sides keeps the server's page and puts this device's text beside it.
func (e *Engine) conflicted(ctx context.Context, id, target, conflict string) error {
	current, err := e.api.Object(ctx, target)
	if err != nil {
		return e.refused(id, target, err)
	}
	e.mu.Lock()
	ed := e.edits[id]
	if ed == nil {
		e.mu.Unlock()
		return nil
	}
	b := e.books[ed.Container]
	key := b.readKey(current.Generation)
	if key == nil {
		e.mu.Unlock()
		return errStaleKeys
	}
	raw, theirs, err := notecrypto.OpenObjectJSON(key, ed.Container, target, current.Sealed, !b.Migrated)
	if err != nil {
		e.mu.Unlock()
		return errors.New("Another version of a page cannot be opened, so your change was not sent. It is kept on this device.")
	}
	e.commit(id)
	i := e.item(id)
	if i == nil { // deleted here meanwhile
		e.mu.Unlock()
		return nil
	}
	keepCopy := ""
	fields := slices.Clone(ed.Fields)
	if i.Type == "page" && ed.textChanged() && textDigest(theirs) != ed.Orig {
		if textDigest(theirs) != textDigest(i.payload) {
			if err := e.keepCopy(ed, i, " (conflicting copy)", conflict, conflict); err != nil {
				e.mu.Unlock()
				return err
			}
			keepCopy = e.copyID(conflict)
		}
		fields = slices.DeleteFunc(fields, func(f string) bool { return f == "title" || f == "body" })
	}
	e.putObject(&object{ID: target, Container: ed.Container, Raw: raw, Version: current.Version, SavedAt: current.SavedAt})
	if len(fields) == 0 || isLocal(id) {
		if isLocal(id) {
			_ = e.renamed(id, target, ed)
		}
		e.dropEdit(target)
	} else {
		var mine map[string]json.RawMessage
		_ = json.Unmarshal(ed.Raw, &mine)
		set := map[string]any{}
		for _, f := range fields {
			set[f] = nil
			if v, ok := mine[f]; ok {
				set[f] = v
			}
		}
		merged, err := withFields(raw, set)
		if err == nil {
			ed.Raw, ed.Fields, ed.Base, ed.Orig, ed.Flight = merged, fields, current.Version, textDigest(theirs), nil
			err = e.putEdit(ed)
		}
		if err != nil {
			e.mu.Unlock()
			return err
		}
	}
	if er := e.editors[target]; er != nil && (keepCopy != "" || !slices.Contains(fields, "body")) {
		er.dirty = false
		delete(e.editors, target)
	}
	e.mu.Unlock()
	e.notify(Event{Kind: "tree"})
	if keepCopy != "" {
		e.notify(Event{Kind: "conflict", ID: target, To: keepCopy, Text: "This page was changed on another device too. Your version is kept beside it as a conflicting copy."})
		return nil // resolved once the copy is on the server
	}
	e.notify(Event{Kind: "page", ID: target})
	err = e.api.ResolveConflict(ctx, conflict)
	if api.Status(err) == http.StatusNotFound || api.Status(err) == http.StatusForbidden {
		err = nil
	}
	return err
}

// StepUpNeeded: the server wants the password again before it takes keys.
var StepUpNeeded = errors.New("Enter your password to create a notebook.")

// maxNameBytes keeps a sealed name under the server's 4096 bytes. A longer one is refused before a
// notebook is made that could never get its name.
const maxNameBytes = 2000

func bookName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", ErrName
	}
	if len(name) > maxNameBytes {
		return "", errors.New("That name is too long.")
	}
	return name, nil
}

// CreateNotebook makes a notebook and its first key. If the server wants the password first, the
// half-made notebook is finished by the next call.
func (e *Engine) CreateNotebook(ctx context.Context, name string) (string, error) {
	name, err := bookName(name)
	if err != nil {
		return "", err
	}
	if e.api == nil {
		e.mu.Lock()
		defer e.mu.Unlock()
		id := localID(nil)
		e.books[id] = &book{ID: id, Name: name, Role: "owner"}
		e.notify(Event{Kind: "tree"})
		return id, nil
	}
	if len(e.me.Private) != teamkeys.PQPrivateBytes {
		return "", errors.New("Sign in to the web app once to upgrade this account's encryption key. Then you can create notebooks here.")
	}
	e.net.Lock()
	defer e.net.Unlock()
	list, err := e.api.Containers(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(list, func(c api.Container) bool { return c.ID == e.half && c.SharedGeneration == 0 })
	var c api.Container
	if i >= 0 {
		c = list[i]
	} else if c, err = e.api.CreateContainer(ctx); err != nil {
		return "", err
	}
	e.half = c.ID
	key := make([]byte, 32)
	rand.Read(key)
	generation := c.KeyGeneration + 1
	env, err := teamkeys.SealPQEnvelope(key, e.public, e.me.OrgID, c.ID, uint32(generation), e.me.DeviceID, e.me.Private, e.me.DeviceID)
	if err != nil {
		return "", err
	}
	got, err := e.api.RotateKeys(ctx, c.ID, c.KeyGeneration, []api.Envelope{{DeviceID: e.me.DeviceID, KeyGeneration: generation, Alg: teamkeys.PQEnvelopeAlg, Envelope: base64.StdEncoding.EncodeToString(env)}})
	var refusal *api.Error
	if errors.As(err, &refusal) && refusal.Code == "step_up_required" {
		return "", StepUpNeeded
	}
	if err != nil {
		return "", err
	}
	if got != generation {
		return "", errors.New("the server's answer could not be read")
	}
	e.half = ""
	meta, err := notecrypto.SealContainerName(key, c.ID, name, true)
	if err != nil {
		return "", err
	}
	if err := e.api.PatchContainer(ctx, c.ID, base64.StdEncoding.EncodeToString(meta), c.MetaVersion, generation); err != nil {
		return "", err
	}
	return c.ID, e.reopen(ctx, c.ID)
}

func (e *Engine) reopen(ctx context.Context, id string) error {
	list, err := e.api.Containers(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.ID == id {
			return e.openBook(ctx, c, true)
		}
	}
	return ErrGone
}

func (e *Engine) RenameNotebook(ctx context.Context, id, name string) error {
	name, err := bookName(name)
	if err != nil {
		return err
	}
	if e.api == nil {
		e.mu.Lock()
		defer e.mu.Unlock()
		if b := e.books[id]; b != nil {
			b.Name = name
		}
		e.notify(Event{Kind: "tree"})
		return nil
	}
	e.net.Lock()
	defer e.net.Unlock()
	if err := e.reopen(ctx, id); err != nil {
		return err
	}
	e.mu.Lock()
	b := *e.books[id]
	e.mu.Unlock()
	if !b.canWrite() {
		return ErrReadOnly
	}
	key := b.writeKey()
	if key == nil {
		return errNoKey
	}
	meta, err := notecrypto.SealContainerName(key, id, name, b.Migrated)
	if err != nil {
		return err
	}
	if err := e.api.PatchContainer(ctx, id, base64.StdEncoding.EncodeToString(meta), b.MetaVersion, b.Generation); err != nil {
		return err
	}
	return e.reopen(ctx, id)
}

// DeleteNotebook deletes it for everyone in it.
func (e *Engine) DeleteNotebook(ctx context.Context, id string) error {
	if e.api != nil {
		e.net.Lock()
		defer e.net.Unlock()
		if err := e.api.DeleteContainer(ctx, id); err != nil && api.Status(err) != http.StatusNotFound {
			return err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ed := range e.editList() {
		if ed.Container == id {
			delete(e.editors, ed.ID)
			e.dropEdit(ed.ID)
		}
	}
	e.forget(id)
	e.notify(Event{Kind: "tree"})
	return nil
}
