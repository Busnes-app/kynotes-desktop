//go:build kynotes_loopback

package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/notecrypto"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
)

var ctx = context.Background()

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// titles are a notebook's page titles, sorted.
func titles(e *Engine, container string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, p := range e.items(container, "page") {
		out = append(out, p.Title)
	}
	slices.Sort(out)
	return out
}

func text(t *testing.T, e *Engine, id string) string {
	t.Helper()
	p, err := e.OpenPage(id)
	must(t, err)
	var out []string
	for _, b := range p.View.Blocks {
		out = append(out, b.Text)
	}
	return strings.Join(out, "\n")
}

func typeText(t *testing.T, e *Engine, id, s string) {
	t.Helper()
	_, err := e.EditPage(id, doc.Edit{Op: "text", Path: "0.0", Text: s})
	must(t, err)
}

func only(t *testing.T, e *Engine, container, title string) string {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.items(container, "page") {
		if p.Title == title {
			return p.ID
		}
	}
	t.Fatalf("no page %q", title)
	return ""
}

// pair is one person on two devices with a synced page.
func pair(t *testing.T) (f *fake, a, b *Engine, book, page string) {
	f = newFake(t)
	srv := f.serve(t)
	me := f.person()
	a, _ = f.engine(srv, me, nil, nil)
	b, _ = f.engine(srv, me, nil, nil)
	book, err := a.CreateNotebook(ctx, "Work")
	must(t, err)
	page, err = a.CreatePage(book, Quick, "Plan")
	must(t, err)
	typeText(t, a, page, "first")
	must(t, a.Sync(ctx, false))
	must(t, b.Sync(ctx, false))
	page = only(t, b, book, "Plan")
	return
}

func TestNewFoldersAndPagesReachAnotherDevice(t *testing.T) {
	f := newFake(t)
	srv := f.serve(t)
	me := f.person()
	a, events := f.engine(srv, me, nil, nil)
	book, err := a.CreateNotebook(ctx, "Work")
	must(t, err)
	outer, err := a.CreateGroup(book, "", "Outer", "blue")
	must(t, err)
	inner, err := a.CreateGroup(book, outer, "Inner", "red")
	must(t, err)
	sec, err := a.CreateSection(book, inner, "Sec", "green")
	must(t, err)
	page, err := a.CreatePage(book, sec, "Deep")
	must(t, err)
	typeText(t, a, page, "hello")
	must(t, a.Sync(ctx, false))
	if n := a.Unsent(); n != 0 {
		t.Fatal(n, "edits left")
	}
	if !slices.ContainsFunc(*events, func(ev Event) bool { return ev.Kind == "renamed" && ev.ID == page }) {
		t.Fatal("the open page was not told its new ID")
	}
	typeText(t, a, page, "hello again") // the window may still use the old ID
	must(t, a.Sync(ctx, true))
	b, _ := f.engine(srv, me, nil, nil)
	must(t, b.Sync(ctx, false))
	got := ""
	for _, r := range b.Folders(book) {
		got += strings.Repeat(">", r.Depth) + r.Title + " "
	}
	if got != "Outer >Inner >>Sec Quick Notes " {
		t.Fatal(got)
	}
	if s := text(t, b, only(t, b, book, "Deep")); s != "hello again" {
		t.Fatal(s)
	}
	if n := b.Notebooks(); len(n) != 1 || n[0].Name != "Work" || !n[0].CanWrite {
		t.Fatal(n)
	}
}

func TestOfflineEditsSurviveARestart(t *testing.T) {
	f := newFake(t)
	srv := f.serve(t)
	me := f.person()
	dir, key := t.TempDir(), store.NewKey()
	open := func() *Engine {
		st, err := store.Open(dir, key)
		must(t, err)
		e, _ := f.engine(srv, me, st, nil)
		return e
	}
	a := open()
	book, err := a.CreateNotebook(ctx, "Work")
	must(t, err)
	must(t, a.Sync(ctx, false))
	f.set(func() { f.down = true })
	page, err := a.CreatePage(book, Quick, "Train")
	must(t, err)
	typeText(t, a, page, "written on a train")
	if err := a.Sync(ctx, true); err == nil || a.Status().Online {
		t.Fatal("did not notice the server is gone")
	}
	a.Close()
	a = open()
	if s := text(t, a, page); s != "written on a train" {
		t.Fatal(s)
	}
	f.set(func() { f.down = false })
	must(t, a.Sync(ctx, false))
	if a.Unsent() != 0 || len(titles(a, book)) != 1 {
		t.Fatal(a.Unsent(), titles(a, book))
	}
}

func TestLostAnswerIsNotAConflict(t *testing.T) {
	f, a, _, book, page := pair(t)
	typeText(t, a, page, "second")
	f.set(func() { f.dropping = true })
	if a.Sync(ctx, true) == nil {
		t.Fatal("the answer was not lost")
	}
	f.set(func() { f.dropping = false })
	typeText(t, a, page, "third") // typed before the retry
	must(t, a.Sync(ctx, true))
	if len(f.conflicts) != 0 || len(titles(a, book)) != 1 || a.Unsent() != 0 {
		t.Fatal(f.conflicts, titles(a, book), a.Unsent())
	}
	if s := text(t, a, page); s != "third" {
		t.Fatal(s)
	}
}

func TestTextChangedOnBothSidesKeepsBoth(t *testing.T) {
	f, a, b, book, page := pair(t)
	typeText(t, a, page, "from a")
	typeText(t, b, page, "from b")
	must(t, a.Sync(ctx, true))
	must(t, b.Sync(ctx, true))
	must(t, b.Sync(ctx, true))
	must(t, a.Sync(ctx, false))
	for _, e := range []*Engine{a, b} {
		if got := titles(e, book); !slices.Equal(got, []string{"Plan", "Plan (conflicting copy)"}) {
			t.Fatal(got)
		}
		if s := text(t, e, page); s != "from a" {
			t.Fatal(s)
		}
		if s := text(t, e, only(t, e, book, "Plan (conflicting copy)")); s != "from b" {
			t.Fatal(s)
		}
	}
	if len(f.conflicts) != 0 {
		t.Fatal("conflict left open")
	}
}

func TestDifferentFieldsMerge(t *testing.T) {
	f, a, b, book, page := pair(t)
	sec, err := a.CreateSection(book, "", "Sec", "red")
	must(t, err)
	must(t, a.MovePage(page, sec))
	must(t, a.Sync(ctx, true))
	typeText(t, b, page, "new text")
	must(t, b.Sync(ctx, true))
	must(t, a.Sync(ctx, false))
	if got := titles(a, book); len(got) != 1 || len(f.conflicts) != 0 {
		t.Fatal(got, f.conflicts)
	}
	p, err := a.OpenPage(page)
	must(t, err)
	if text(t, a, page) != "new text" || p.Section == Quick {
		t.Fatal(text(t, a, page), p.Section)
	}
}

func TestPageDeletedElsewhereIsRecovered(t *testing.T) {
	_, a, b, book, page := pair(t)
	must(t, a.Delete(page))
	must(t, a.Sync(ctx, true))
	typeText(t, b, page, "precious")
	must(t, b.Sync(ctx, false))
	must(t, b.Sync(ctx, false))
	if got := titles(b, book); !slices.Equal(got, []string{"Plan (recovered copy)"}) {
		t.Fatal(got)
	}
	if s := text(t, b, only(t, b, book, "Plan (recovered copy)")); s != "precious" {
		t.Fatal(s)
	}
}

func TestRefusedEditIsKept(t *testing.T) {
	f, a, _, _, page := pair(t)
	typeText(t, a, page, "not allowed")
	f.set(func() { f.refuse = 403 })
	must(t, a.Sync(ctx, true))
	p, err := a.OpenPage(page)
	must(t, err)
	if p.Problem == "" || text(t, a, page) != "not allowed" || a.Status().Refused != 1 {
		t.Fatalf("%+v", p)
	}
	a.Discard(page)
	if s := text(t, a, page); s != "first" {
		t.Fatal(s)
	}
}

func TestTypingDuringASaveIsSentToo(t *testing.T) {
	f, a, b, _, page := pair(t)
	typeText(t, a, page, "one")
	f.set(func() { f.onSave = func() { typeText(t, a, page, "one two") } })
	must(t, a.Sync(ctx, true))
	must(t, a.Sync(ctx, true))
	must(t, b.Sync(ctx, false))
	if s := text(t, b, page); s != "one two" || len(f.conflicts) != 0 {
		t.Fatal(s, f.conflicts)
	}
}

func TestLostMembershipKeepsUnsentText(t *testing.T) {
	f, a, _, book, page := pair(t)
	typeText(t, a, page, "mine")
	f.mu.Lock()
	f.containers[book].roles = map[string]string{}
	f.mu.Unlock()
	must(t, a.Sync(ctx, false))
	if n := a.Notebooks(); len(n) != 1 || n[0].Problem == "" || n[0].CanWrite || text(t, a, page) != "mine" {
		t.Fatal(n)
	}
	a.Discard(page)
	if n := a.Notebooks(); len(n) != 0 {
		t.Fatal(n)
	}
}

func TestEndedSessionKeepsEdits(t *testing.T) {
	f, a, _, _, page := pair(t)
	typeText(t, a, page, "still here")
	f.mu.Lock()
	f.people = map[string]*person{}
	f.mu.Unlock()
	if err := a.Sync(ctx, true); !errors.Is(err, ErrSignedOut) {
		t.Fatal(err)
	}
	if a.Unsent() != 1 || !a.Status().Expired {
		t.Fatal(a.Status())
	}
}

func TestUnknownFieldsSurviveARealSave(t *testing.T) {
	f, a, b, book, _ := pair(t)
	web := `{"format":"kynotes.canvas.v1","boxes":[{"id":"b","x":1,"y":2,"width":300,"glow":true,"blocks":[{"id":"1","type":"paragraph","props":{},"content":[{"type":"text","text":"hi","styles":{}}],"children":[]},{"id":"2","type":"hologram","props":{"spin":1.50},"children":[]}]}],"strokes":[{"id":"s","tool":"pen","color":"ink","size":3,"points":[1,2,0.5],"tilt":[3]}],"future":{"a":1}}`
	id := f.mint("obj")
	key := a.books[book].writeKey()
	raw, _ := encode(map[string]any{"type": "page", "title": "Web", "body": web, "order": "zz", "stamp": map[string]any{"by": "web"}})
	sealed, err := notecrypto.SealObjectJSON(key, book, id, raw)
	must(t, err)
	f.mu.Lock()
	c := f.containers[book]
	c.seq++
	f.objects[id] = &fakeObject{container: book, body: sealed, version: 1, generation: c.generation, seq: c.seq}
	f.mu.Unlock()
	must(t, a.Sync(ctx, false))
	typeText(t, a, id, "hi there")
	must(t, a.Rename(id, "Web 2"))
	must(t, a.Sync(ctx, true))
	must(t, b.Sync(ctx, false))
	var got struct {
		Title, Body string
		Stamp       map[string]any
	}
	must(t, json.Unmarshal(b.objects[id].Raw, &got))
	want := strings.Replace(web, `"text":"hi"`, `"text":"hi there"`, 1)
	if got.Body != want || got.Stamp["by"] != "web" || got.Title != "Web 2" {
		t.Fatalf("\n got %s\nwant %s\n%v", got.Body, want, got)
	}
}

func TestReaderCannotWriteAndSeesSharedPages(t *testing.T) {
	f := newFake(t)
	srv := f.serve(t)
	owner, reader := f.person(), f.person()
	a, _ := f.engine(srv, owner, nil, nil)
	book, err := a.CreateNotebook(ctx, "Shared")
	must(t, err)
	_, err = a.CreatePage(book, Quick, "Note")
	must(t, err)
	must(t, a.Sync(ctx, false))
	f.share(a, owner, reader, book, "reader")
	b, _ := f.engine(srv, reader, nil, nil)
	must(t, b.Sync(ctx, false))
	if got := titles(b, book); len(got) != 1 {
		t.Fatal(got)
	}
	if _, err := b.CreatePage(book, Quick, "x"); !errors.Is(err, ErrReadOnly) {
		t.Fatal(err)
	}
	if c := b.Colleagues(); len(c) != 1 || c[0].UserID != owner.id || c[0].Verified || len(c[0].SafetyNumber) != 71 {
		t.Fatal(c)
	}

	// The server shows another key for the owner: nothing it seals is taken until the user agrees.
	evil := f.person()
	f.mu.Lock()
	owner.shown = evil.shown
	f.mu.Unlock()
	b.books[book].keyed = b.books[book].keyed.Add(-2 * keysFor)
	must(t, b.Sync(ctx, false))
	n, c := b.Notebooks()[0], b.Colleagues()
	if n.Problem == "" || c[0].ChangedTo != evil.shown || c[0].Pinned == evil.shown {
		t.Fatal(n, c)
	}
	if err := b.TrustNewKey(ctx, owner.id, owner.device); err == nil {
		t.Fatal("trusted a key that was never shown")
	}
	if err := b.Verify(owner.id, "x"); !errors.Is(err, errKeyMoved) {
		t.Fatal(err)
	}
	must(t, b.TrustNewKey(ctx, owner.id, evil.shown))
	if c := b.Colleagues(); c[0].Pinned != evil.shown || c[0].Verified {
		t.Fatal(c)
	}
}

func TestRollbackIsRefused(t *testing.T) {
	f, a, _, book, page := pair(t)
	f.mu.Lock()
	f.containers[book].generation = 1
	f.mu.Unlock()
	must(t, a.Sync(ctx, false))
	if n := a.Notebooks()[0]; n.Problem != ErrRollback.Error() {
		t.Fatal(n)
	}
	if text(t, a, page) != "first" {
		t.Fatal("what was already on this device should stay readable")
	}
}

func TestAttachmentRoundTrip(t *testing.T) {
	f, a, b, _, page := pair(t)
	data := bytes.Repeat([]byte("picture "), 500)
	file, err := a.AddFile(ctx, page, "../../.evil\u202egnp.exe", "image/png", data)
	must(t, err)
	if strings.ContainsAny(file.Name, "/\u202e") || strings.HasPrefix(file.Name, ".") {
		t.Fatalf("%q", file.Name)
	}
	if bytes.Contains(f.files[file.ID], []byte("picture")) {
		t.Fatal("sent in the clear")
	}
	got, plain, err := b.ReadFile(ctx, page, file.ID)
	must(t, err)
	if !bytes.Equal(plain, data) || got.Name != file.Name || got.Size != int64(len(data)) {
		t.Fatal(got)
	}
	other, err := a.AddFile(ctx, page, "other.txt", "text/plain", []byte("other"))
	must(t, err)
	f.set(func() { f.files[file.ID], f.files[other.ID] = f.files[other.ID], f.files[file.ID] })
	for _, id := range []string{file.ID, other.ID} {
		if _, plain, err := b.ReadFile(ctx, page, id); plain != nil || !errors.Is(err, errOtherFile) {
			t.Fatal("another file of the same page opened in its place", err)
		}
	}
	f.set(func() { f.files[file.ID], f.files[other.ID] = f.files[other.ID], f.files[file.ID] })
	f.files[file.ID][20] ^= 1
	if _, _, err := b.ReadFile(ctx, page, file.ID); err == nil {
		t.Fatal("a changed file opened")
	}
}

// Metadata without a digest.
func TestFileWithoutADigestIsListedButNotOpened(t *testing.T) {
	f, a, _, book, page := pair(t)
	file, err := a.AddFile(ctx, page, "web.txt", "text/plain", []byte("from the web"))
	must(t, err)
	if file.Problem != "" {
		t.Fatal(file)
	}
	meta, err := notecrypto.SealAttachmentMeta(a.books[book].writeKey(), book, page, notecrypto.AttachmentMeta{Name: "web.txt", Type: "text/plain", Size: 12})
	must(t, err)
	f.set(func() { f.metas[file.ID] = b64(meta); delete(f.files, file.ID) })
	files, err := a.Files(ctx, page)
	must(t, err)
	if len(files) != 1 || files[0].Name != "web.txt" || files[0].Size != 12 || files[0].Problem == "" {
		t.Fatal(files)
	}
	if _, plain, err := a.ReadFile(ctx, page, file.ID); plain != nil || err == nil || err.Error() != files[0].Problem {
		t.Fatal("opened, or asked the server for it", err)
	}
}

func TestShareLinkOpensWithItsKeyOnly(t *testing.T) {
	f, a, _, _, page := pair(t)
	url, err := a.Share(ctx, page, 7)
	must(t, err)
	link, key, _ := strings.Cut(url, "#")
	if !strings.HasSuffix(link, "/share/token-token-token-1") {
		t.Fatal(url)
	}
	sealed, err := base64.RawURLEncoding.DecodeString(f.shares["token-token-token-1"])
	must(t, err)
	plain, err := notecrypto.OpenShare(sealed, key)
	must(t, err)
	if !strings.Contains(string(plain), "first") || !strings.Contains(string(plain), `"title":"Plan"`) {
		t.Fatal(string(plain))
	}
}

func TestUndoRedo(t *testing.T) {
	_, _, a, _, page := pair(t) // the device that did not type "first"
	typeText(t, a, page, "sec")
	typeText(t, a, page, "second") // one step with the last
	_, err := a.EditPage(page, doc.Edit{Op: "append", Type: "heading"})
	must(t, err)
	for _, want := range []string{"second", "first"} {
		_, err := a.Undo(page, false)
		must(t, err)
		if s := text(t, a, page); s != want {
			t.Fatalf("%q, want %q", s, want)
		}
	}
	p, err := a.Undo(page, true)
	must(t, err)
	if text(t, a, page) != "second" || !p.CanRedo || !p.CanUndo {
		t.Fatal(p)
	}
}
