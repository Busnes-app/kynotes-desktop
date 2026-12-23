package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/notecrypto"
)

var (
	ErrGone     = errors.New("That is no longer in this notebook.")
	ErrReadOnly = errors.New("You can read this notebook but not change it.")
	ErrName     = errors.New("Enter a name.")
)

// edit is one object's unsent change, and its draft: it is written to disk as the user types and
// deleted once the server has it.
type edit struct {
	ID        string          `json:"id"`
	Container string          `json:"container"`
	Op        string          `json:"op"` // save, delete
	Raw       json.RawMessage `json:"raw,omitempty"`
	Fields    []string        `json:"fields,omitempty"` // payload fields the user changed
	Orig      string          `json:"orig,omitempty"`   // digest of the text this edit started from
	Base      int64           `json:"base"`
	Rev       int64           `json:"rev"`
	Remote    string          `json:"remote,omitempty"` // server ID, once a local object has one
	Flight    *flight         `json:"flight,omitempty"`
	Resolve   string          `json:"resolve,omitempty"` // conflict this copy keeps the text of
	From      string          `json:"from,omitempty"`    // object whose text this copy keeps
	Problem   string          `json:"problem,omitempty"` // refused: kept until the user decides

	item *Item
	lost bool // the server did not find the object; the change feed decides
}

// flight is a save whose answer is not known. It is sent again exactly as it was, so the server
// replays its first answer instead of recording a conflict with ourselves.
type flight struct {
	Raw  json.RawMessage `json:"raw"`
	Idem string          `json:"idem"`
	Rev  int64           `json:"rev"`
	Base int64           `json:"base"`
}

func textDigest(p notecrypto.Payload) string {
	b, _ := json.Marshal([]string{p.Title, p.Body})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// withFields returns raw with top-level fields replaced (nil removes one). Other fields keep
// their exact JSON.
func withFields(raw json.RawMessage, set map[string]any) (json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	for k, v := range set {
		if v == nil {
			delete(m, k)
			continue
		}
		b, err := encode(v)
		if err != nil {
			return nil, err
		}
		m[k] = b
	}
	return encode(m)
}

func encode(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

func (e *Engine) putEdit(ed *edit) error {
	ed.item = nil
	e.edits[ed.ID] = ed
	return e.st.Put("edit-"+ed.ID, ed)
}

func (e *Engine) dropEdit(id string) {
	delete(e.edits, id)
	_ = e.st.Delete("edit-" + id)
}

func (e *Engine) putObject(o *object) {
	o.item = nil
	e.objects[o.ID] = o
	if ed := e.edits[o.ID]; ed != nil {
		ed.item = nil
	}
	_ = e.st.Put("obj-"+o.ID, o)
}

func (e *Engine) dropObject(id string) {
	delete(e.objects, id)
	_ = e.st.Delete("obj-" + id)
}

func (e *Engine) writable(container string) (*book, error) {
	b := e.books[container]
	if b == nil {
		return nil, ErrGone
	}
	if !b.canWrite() {
		return nil, ErrReadOnly
	}
	if e.locked(b) {
		return nil, errNoKey
	}
	return b, nil
}

// locked reports that nothing can be sent to a notebook: it has no key, or this device was not
// given the current one. While this run has not read the keys yet, that is not known.
func (e *Engine) locked(b *book) bool {
	return e.api != nil && (b.Shared == 0 || b.ring != nil && b.writeKey() == nil)
}

// change records a change to an existing object, if the notebook takes changes.
func (e *Engine) change(id string, set map[string]any) error {
	i := e.item(id)
	if i == nil {
		return ErrGone
	}
	if _, err := e.writable(i.Container); err != nil {
		return err
	}
	return e.record(id, set)
}

// record keeps a change on this device whether or not it can be sent: what was typed before the
// notebook closed is not lost.
func (e *Engine) record(id string, set map[string]any) error {
	id = e.real(id)
	i := e.item(id)
	if i == nil {
		return ErrGone
	}
	raw, err := withFields(i.raw, set)
	if err != nil {
		return err
	}
	if _, err := notecrypto.ParsePayload(raw); err != nil {
		return err
	}
	ed := e.edits[id]
	if ed == nil {
		ed = &edit{ID: id, Container: i.Container, Base: i.Version, Orig: textDigest(i.payload)}
	}
	ed.Op, ed.Raw, ed.Problem = "save", raw, ""
	ed.Rev++
	for k := range set {
		if !slices.Contains(ed.Fields, k) {
			ed.Fields = append(ed.Fields, k)
		}
	}
	slices.Sort(ed.Fields)
	if err := e.putEdit(ed); err != nil {
		return err
	}
	e.landed(ed)
	return nil
}

// landed sends an edit on its way; demo mode has no server, so the edit becomes the copy.
func (e *Engine) landed(ed *edit) {
	if e.api != nil {
		e.schedule(sendAfter)
		return
	}
	delete(e.edits, ed.ID)
	_ = e.st.Delete("edit-" + ed.ID)
	if ed.Op == "delete" {
		e.dropObject(ed.ID)
		return
	}
	e.putObject(&object{ID: ed.ID, Container: ed.Container, Raw: ed.Raw, Version: ed.Base + 1, SavedAt: time.Now().UTC().Format(time.RFC3339)})
}

// schedule wakes Run after d, pushed back by each new edit.
func (e *Engine) schedule(d time.Duration) {
	if e.timer != nil {
		e.timer.Stop()
	}
	e.timer = time.AfterFunc(d, func() {
		e.mu.Lock()
		if !e.closed {
			e.commitAll()
		}
		e.mu.Unlock()
		select {
		case e.wake <- struct{}{}:
		default:
		}
	})
}

func (e *Engine) create(container string, p map[string]any) (string, error) {
	if _, err := e.writable(container); err != nil {
		return "", err
	}
	raw, err := encode(p)
	if err != nil {
		return "", err
	}
	if _, err := notecrypto.ParsePayload(raw); err != nil {
		return "", err
	}
	ed := &edit{ID: localID(nil), Container: container, Op: "save", Raw: raw, Rev: 1}
	if err := e.putEdit(ed); err != nil {
		return "", err
	}
	e.landed(ed)
	return ed.ID, nil
}

// ref is a section or group reference as stored: absent for Quick Notes and the top level.
func ref(id string) any {
	if id == "" || id == Quick {
		return nil
	}
	return id
}

func compact(m map[string]any) map[string]any {
	for k, v := range m {
		if v == nil || v == "" && (k == "order") {
			delete(m, k)
		}
	}
	return m
}

// CreatePage adds an empty page at the end of a section.
func (e *Engine) CreatePage(container, section, title string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	section = e.real(section)
	if section != Quick && section != "" {
		if s := e.item(section); s == nil || s.Type != "section" || s.Container != container {
			section = Quick
		}
	}
	return e.create(container, compact(map[string]any{"type": "page", "title": title, "body": doc.Empty(), "section": ref(section),
		"order": endOrder(e.pagesIn(container, section)), "level": 0, "legacy": map[string]string{}}))
}

func (e *Engine) CreateSection(container, group, title, color string) (string, error) {
	return e.createFolder("section", container, group, title, color)
}

func (e *Engine) CreateGroup(container, group, title, color string) (string, error) {
	return e.createFolder("group", container, group, title, color)
}

func (e *Engine) createFolder(kind, container, group, title, color string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", ErrName
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	group = e.real(group)
	return e.create(container, compact(map[string]any{"type": kind, "title": title, "color": color, "group": ref(group),
		"order": endOrder(e.siblings(container, kind, group))}))
}

// siblings are the sections, or the groups, shown under one parent.
func (e *Engine) siblings(container, kind, parent string) []*Item {
	groups := e.groups(container)
	return slices.DeleteFunc(e.items(container, kind), func(i *Item) bool { return parentOf(i, groups) != parent })
}

func (e *Engine) groups(container string) map[string]*Item {
	out := map[string]*Item{}
	for _, g := range e.items(container, "group") {
		out[g.ID] = g
	}
	return out
}

const maxGroupDepth = 4

// parentOf is where an item shows: a missing parent, a cycle or too deep a nest shows at the top.
func parentOf(i *Item, groups map[string]*Item) string {
	seen := map[string]bool{i.ID: true}
	for at, depth := i.Group, 1; at != ""; depth++ {
		g := groups[at]
		if g == nil {
			if depth == 1 {
				return ""
			}
			break
		}
		if seen[at] || depth > maxGroupDepth {
			return ""
		}
		seen[at] = true
		at = g.Group
	}
	return i.Group
}

func (e *Engine) Rename(id, title string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.commit(e.real(id))
	if i := e.item(id); i != nil && i.Type != "page" && strings.TrimSpace(title) == "" {
		return ErrName
	}
	return e.change(id, map[string]any{"title": title})
}

func (e *Engine) SetColor(id, color string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.change(id, map[string]any{"color": color})
}

// MovePage puts a page, with its subpages, at the end of another section.
func (e *Engine) MovePage(id, section string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	id = e.real(id)
	i := e.item(id)
	if i == nil || i.Type != "page" {
		return ErrGone
	}
	e.commitAll()
	block, depth := e.block(id)
	for n, p := range block {
		err := e.change(p.ID, map[string]any{"section": ref(e.real(section)), "order": endOrder(e.pagesIn(i.Container, section)), "level": depth[n] - depth[0]})
		if err != nil {
			return err
		}
	}
	return nil
}

// block is a page and the subpages under it, with the levels they show at.
func (e *Engine) block(id string) ([]*Item, []int) {
	i := e.item(id)
	list := e.pagesIn(i.Container, e.sectionOf(i))
	lv := levels(list)
	at := slices.IndexFunc(list, func(p *Item) bool { return p.ID == i.ID })
	end := at + 1
	for end < len(list) && lv[end] > lv[at] {
		end++
	}
	return slices.Clone(list[at:end]), lv[at:end]
}

func (e *Engine) sectionOf(p *Item) string {
	if s := e.item(p.Section); p.Section != "" && s != nil && s.Type == "section" {
		return s.ID
	}
	return Quick
}

// ShiftPage moves a page one place up (-1) or down (+1) among the pages around it, or changes its
// level with "in" and "out".
func (e *Engine) ShiftPage(id, how string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	id = e.real(id)
	i := e.item(id)
	if i == nil || i.Type != "page" {
		return ErrGone
	}
	list := e.pagesIn(i.Container, e.sectionOf(i))
	lv := levels(list)
	at := slices.IndexFunc(list, func(p *Item) bool { return p.ID == i.ID })
	switch how {
	case "in":
		if at == 0 || lv[at] >= 2 || lv[at] > lv[at-1] {
			return nil
		}
		return e.change(id, map[string]any{"level": lv[at] + 1})
	case "out":
		if lv[at] == 0 {
			return nil
		}
		return e.change(id, map[string]any{"level": lv[at] - 1})
	}
	block, depth := e.block(id)
	rest := slices.Concat(list[:at], list[at+len(block):])
	restLevels := levels(rest)
	to := at
	if how == "up" {
		if to == 0 {
			return nil
		}
		for to--; to > 0 && restLevels[to] > depth[0]; to-- {
		}
	} else {
		if to >= len(rest) {
			return nil
		}
		for to++; to < len(rest) && restLevels[to] > depth[0]; to++ {
		}
	}
	for n, p := range block {
		orders, err := reorder(rest, p.ID, to+n)
		if err != nil {
			return err
		}
		for moved, order := range orders {
			if err := e.change(moved, map[string]any{"order": order}); err != nil {
				return err
			}
		}
		for k, r := range rest {
			rest[k] = e.item(r.ID)
		}
		rest = slices.Insert(rest, to+n, e.item(p.ID))
	}
	return nil
}

// ShiftFolder moves a section or group one place among its siblings.
func (e *Engine) ShiftFolder(id string, delta int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := e.item(id)
	if i == nil || i.Type == "page" {
		return ErrGone
	}
	list := e.siblings(i.Container, i.Type, parentOf(i, e.groups(i.Container)))
	at := slices.IndexFunc(list, func(s *Item) bool { return s.ID == i.ID }) + delta
	if at < 0 || at >= len(list) {
		return nil
	}
	orders, err := reorder(list, i.ID, at)
	if err != nil {
		return err
	}
	for moved, order := range orders {
		if err := e.change(moved, map[string]any{"order": order}); err != nil {
			return err
		}
	}
	return nil
}

// MoveFolder puts a section or group under another group, or at the top with "".
func (e *Engine) MoveFolder(id, group string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := e.item(id)
	if i == nil || i.Type == "page" {
		return ErrGone
	}
	group = e.real(group)
	groups := e.groups(i.Container)
	if group != "" {
		depth := 0
		for at := group; at != ""; depth++ {
			if at == i.ID {
				return errors.New("A group cannot go inside itself.")
			}
			if groups[at] == nil || depth >= maxGroupDepth {
				return errors.New("Groups cannot nest that deeply.")
			}
			at = parentOf(groups[at], groups)
		}
	}
	return e.change(id, map[string]any{"group": ref(group), "order": endOrder(e.siblings(i.Container, i.Type, group))})
}

// Delete removes a page, or a section or group. What a folder held moves up: pages to Quick
// Notes, sections and groups to the top level.
func (e *Engine) Delete(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	id = e.real(id)
	i := e.item(id)
	if i == nil {
		return nil
	}
	if _, err := e.writable(i.Container); err != nil {
		return err
	}
	delete(e.editors, id)
	return e.remove(id)
}

func (e *Engine) remove(id string) error {
	ed := e.edits[id]
	if ed == nil {
		ed = &edit{ID: id, Container: e.objects[id].Container}
	}
	if isLocal(id) && ed.Remote == "" && e.objects[id] == nil {
		e.dropEdit(id)
		return nil
	}
	ed.Op, ed.Raw, ed.Flight, ed.Problem = "delete", nil, nil, ""
	ed.Rev++
	if err := e.putEdit(ed); err != nil {
		return err
	}
	e.landed(ed)
	return nil
}

// Discard gives up an unsent edit and shows the server's copy again.
func (e *Engine) Discard(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id = e.real(id)
	delete(e.editors, id)
	e.dropEdit(id)
	e.sweep()
}

// sweep erases the notebooks that the server confirmed twice are lost, once they hold no edits.
func (e *Engine) sweep() {
	for id, b := range e.books {
		if b.Gone && b.Confirmed && !slices.ContainsFunc(e.editList(), func(ed *edit) bool { return ed.Container == id }) {
			e.forget(id)
		}
	}
}

func (e *Engine) editList() []*edit {
	out := make([]*edit, 0, len(e.edits))
	for _, ed := range e.edits {
		out = append(out, ed)
	}
	slices.SortFunc(out, func(a, b *edit) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (e *Engine) forget(container string) {
	for id, o := range e.objects {
		if o.Container == container {
			e.dropObject(id)
			delete(e.editors, id)
		}
	}
	delete(e.books, container)
	_ = e.st.Delete("book-" + container)
}

// Unsent counts edits the server does not have.
func (e *Engine) Unsent() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.commitAll()
	return len(e.edits)
}
