// Package engine is the app without a window: notebooks, unsent edits, sync and key trust.
//
// Two locks. mu guards state and is never held across a request; net admits one sync at a time.
// The server's copy of an object (objects) and the user's unsent edit of it (edits) are kept
// apart; every reader sees the edit laid over the copy.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/notecrypto"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// Quick is the section ID of pages without a section.
const Quick = "quick"

const (
	persistAfter = 400 * time.Millisecond
	sendAfter    = 2 * time.Second
	keysFor      = 5 * time.Minute
)

// Account is who is signed in. Private never leaves the core or the Secret Service.
type Account struct {
	Origin   string `json:"origin"`
	UserID   string `json:"userId"`
	Username string `json:"username"`
	OrgID    string `json:"orgId"`
	DeviceID string `json:"deviceId"` // the encryption identity's ID
	Private  []byte `json:"private"`
}

// Event tells the UI what to read again.
type Event struct {
	Kind string `json:"kind"`           // tree, page, renamed, conflict, status, session
	ID   string `json:"id,omitempty"`   // page
	To   string `json:"to,omitempty"`   // renamed, conflict: the new page
	Text string `json:"text,omitempty"` // conflict: a sentence for the user
}

// Options configure an engine. A nil Client is demo mode: everything stays in memory.
type Options struct {
	Client    *api.Client
	Account   Account
	Store     Records
	Trust     *Trust
	SaveTrust func(*Trust) error
	Notify    func(Event)
}

// Records are this account's sealed records on disk (package store).
type Records interface {
	Get(record string, v any) (bool, error)
	Put(record string, v any) error
	Delete(record string) error
	List(prefix string) ([]string, error)
}

type Engine struct {
	api       *api.Client
	me        Account
	public    []byte
	st        Records
	saveTrust func(*Trust) error
	notify    func(Event)

	net sync.Mutex // one sync at a time

	mu       sync.Mutex
	trust    *Trust
	books    map[string]*book
	objects  map[string]*object
	edits    map[string]*edit
	aliases  map[string]string // local ID → server ID, this run
	editors  map[string]*editor
	half     string // a notebook created on the server that has no key yet
	online   bool
	problem  string
	expired  bool
	damaged  int
	closed   bool
	lastSync time.Time
	timer    *time.Timer
	wake     chan struct{}
}

// book is a notebook's stored state; the lower fields live in memory only.
type book struct {
	ID          string           `json:"id"`
	Kind        string           `json:"kind"`
	Name        string           `json:"name"`
	Role        string           `json:"role"`
	MetaVersion int64            `json:"metaVersion"`
	Generation  int64            `json:"generation"`
	Shared      int64            `json:"shared"`
	Migrated    bool             `json:"migrated"`
	Cursor      string           `json:"cursor"`
	Unreadable  map[string]int64 `json:"unreadable"`          // object ID → change sequence
	Gone        bool             `json:"gone,omitempty"`      // not listed any more: only pages with unsent edits show
	Asked       time.Time        `json:"asked,omitzero"`      // when the server first said that it is lost (askAbout)
	Confirmed   bool             `json:"confirmed,omitempty"` // and said so again: erased once it holds no unsent edits

	ring    map[int64][]byte
	keyed   time.Time // when ring was read
	problem string
	unnamed bool      // the server's copy of the name does not open; Name is the last one that did
	asking  time.Time // when the server was last asked about a notebook it does not list
}

// object is the server's copy of a page, section or group.
type object struct {
	ID        string          `json:"id"`
	Container string          `json:"container"`
	Raw       json.RawMessage `json:"raw"`
	Version   int64           `json:"version"`
	Seq       int64           `json:"seq"`
	SavedAt   string          `json:"savedAt"`

	item *Item
}

// Item is a page, section or group as the user sees it, unsent edits included.
type Item struct {
	ID, Container, Type, Title string
	Section, Group, Color      string
	Order                      string
	Level                      int
	SavedAt                    string
	Pending                    bool
	Problem                    string
	Version                    int64
	Body                       string
	raw                        json.RawMessage
	payload                    notecrypto.Payload
	plain                      *string
}

func New(o Options) (*Engine, error) {
	e := &Engine{api: o.Client, me: o.Account, st: o.Store, trust: o.Trust, saveTrust: o.SaveTrust, notify: o.Notify,
		books: map[string]*book{}, objects: map[string]*object{}, edits: map[string]*edit{},
		aliases: map[string]string{}, editors: map[string]*editor{}, wake: make(chan struct{}, 1), online: true}
	if e.trust == nil {
		e.trust = &Trust{}
	}
	e.trust.init()
	if e.notify == nil {
		e.notify = func(Event) {}
	}
	if e.saveTrust == nil {
		e.saveTrust = func(*Trust) error { return nil }
	}
	if e.api != nil {
		var err error
		if e.public, err = teamkeys.IdentityPublic(e.me.Private); err != nil {
			return nil, errors.New("this account's encryption key could not be read")
		}
	}
	return e, e.load()
}

// load reads the stored state. A damaged server copy is dropped and fetched again; a damaged edit
// is kept on disk and counted, never deleted.
func (e *Engine) load() error {
	names, err := e.st.List("")
	if err != nil {
		return err
	}
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, "book-"):
			var b book
			if _, err := e.st.Get(n, &b); err == nil && b.ID != "" {
				e.books[b.ID] = &b
			}
		case strings.HasPrefix(n, "obj-"):
			var o object
			if _, err := e.st.Get(n, &o); err == nil && o.ID != "" {
				e.objects[o.ID] = &o
			}
		case strings.HasPrefix(n, "edit-"):
			var ed edit
			if _, err := e.st.Get(n, &ed); err != nil || ed.ID == "" {
				e.damaged++
				continue
			}
			e.edits[ed.ID] = &ed
		}
	}
	// A change feed read past a copy that is now missing would never offer it again.
	if len(e.objects) < e.count(names, "obj-") {
		for _, b := range e.books {
			b.Cursor = ""
		}
	}
	for id, b := range e.books { // a crash between two records leaves edits whose notebook is known
		b.ID = id
	}
	return nil
}

func (e *Engine) count(names []string, prefix string) (n int) {
	for _, s := range names {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

// Run syncs until ctx ends: at once, every interval, and shortly after an edit.
func (e *Engine) Run(ctx context.Context, interval time.Duration) {
	if e.api == nil {
		return
	}
	full, next := true, time.Time{}
	for {
		if full {
			next = time.Now().Add(interval)
		}
		_ = e.Sync(ctx, !full)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
			full = true
		case <-e.wake:
			full = !time.Now().Before(next)
		}
	}
}

// Close writes what is still in memory.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.commitAll()
		e.closed = true
	}
	if e.timer != nil {
		e.timer.Stop()
	}
}

var idEncoding = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

func localID(seed []byte) string {
	if seed == nil {
		seed = make([]byte, 16)
		rand.Read(seed)
	}
	return "new_" + idEncoding.EncodeToString(seed[:16])
}

func isLocal(id string) bool { return strings.HasPrefix(id, "new_") }

// real follows a local ID to the server's.
func (e *Engine) real(id string) string {
	if to, ok := e.aliases[id]; ok {
		return to
	}
	return id
}

func newItem(id, container string, raw json.RawMessage) (*Item, error) {
	p, err := notecrypto.ParsePayload(raw)
	if err != nil {
		return nil, err
	}
	i := &Item{ID: id, Container: container, Type: p.Type, Title: p.Title, Section: p.Section, Group: p.Group, Color: p.Color, Order: p.Order, Body: p.Body, raw: raw, payload: p}
	if p.Level != nil {
		i.Level = *p.Level
	}
	// References to sections and groups the server has not seen yet.
	var local struct{ Section, Group any }
	_ = json.Unmarshal(raw, &local)
	if s, ok := local.Section.(string); ok && isLocal(s) {
		i.Section = s
	}
	if s, ok := local.Group.(string); ok && isLocal(s) {
		i.Group = s
	}
	return i, nil
}

func (i *Item) text() string {
	if i.plain == nil {
		s := doc.Open(i.Body).PlainText()
		i.plain = &s
	}
	return *i.plain
}

// item returns one object with the unsent edit over it, or nil. Of a notebook that is gone only the
// unsent edits are there.
func (e *Engine) item(id string) *Item {
	id = e.real(id)
	if ed := e.edits[id]; ed != nil {
		if ed.Op == "delete" {
			return nil
		}
		if ed.item == nil {
			ed.item, _ = newItem(id, ed.Container, ed.Raw)
			if ed.item == nil {
				return nil
			}
			ed.item.Pending = true
			if o := e.objects[id]; o != nil {
				ed.item.SavedAt, ed.item.Version = o.SavedAt, o.Version
			}
		}
		ed.item.Problem = ed.Problem
		return ed.item
	}
	o := e.objects[id]
	if o == nil {
		return nil
	}
	if b := e.books[o.Container]; b != nil && b.Gone {
		return nil
	}
	if o.item == nil {
		o.item, _ = newItem(id, o.Container, o.Raw)
		if o.item == nil {
			return nil
		}
		o.item.SavedAt, o.item.Version = o.SavedAt, o.Version
	}
	return o.item
}

// items returns a notebook's items of one type, in order.
func (e *Engine) items(container, kind string) []*Item {
	var out []*Item
	add := func(id, c string) {
		if c != container {
			return
		}
		if i := e.item(id); i != nil && i.Type == kind {
			out = append(out, i)
		}
	}
	for id, o := range e.objects {
		add(id, o.Container)
	}
	for id, ed := range e.edits {
		if e.objects[id] == nil {
			add(id, ed.Container)
		}
	}
	slices.SortFunc(out, compareItems)
	return out
}

// pagesIn returns a section's pages; Quick also holds pages whose section is gone.
func (e *Engine) pagesIn(container, section string) []*Item {
	known := map[string]bool{}
	for _, s := range e.items(container, "section") {
		known[s.ID] = true
	}
	section = e.real(section)
	return slices.DeleteFunc(e.items(container, "page"), func(p *Item) bool {
		s := e.real(p.Section)
		if section == Quick {
			return known[s]
		}
		return s != section
	})
}

// levels are the depths pages show at: at most one deeper than the page above.
func levels(pages []*Item) []int {
	out, prev := make([]int, len(pages)), -1
	for i, p := range pages {
		out[i] = min(max(p.Level, 0), prev+1, 2)
		prev = out[i]
	}
	return out
}

func (b *book) canWrite() bool {
	return !b.Gone && (b.Role == "owner" || b.Role == "admin" || b.Role == "editor")
}

// writeKey is the current generation's key; the server takes nothing sealed under another.
func (b *book) writeKey() []byte {
	if b.Shared == 0 {
		return nil
	}
	return b.ring[b.Generation]
}

// readKey opens a row only with its own generation's key, at or above the first keyed one.
func (b *book) readKey(generation int64) []byte {
	if b.Shared == 0 || generation < b.Shared {
		return nil
	}
	return b.ring[generation]
}
