//go:build kynotes_loopback

package engine

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
)

// held is a person's device with a synced page, and a way to restart it.
func held(t *testing.T) (f *fake, a *Engine, book, page string, restart func() *Engine) {
	f = newFake(t)
	srv := f.serve(t)
	me := f.person()
	st := store.Memory()
	restart = func() *Engine { e, _ := f.engine(srv, me, st, nil); return e }
	a = restart()
	book, err := a.CreateNotebook(ctx, "Work")
	must(t, err)
	_, err = a.CreatePage(book, Quick, "Plan")
	must(t, err)
	must(t, a.Sync(ctx, false))
	page = only(t, a, book, "Plan")
	typeText(t, a, page, "precious")
	must(t, a.Sync(ctx, false))
	return
}

// kept reports whether a notebook's page is still in the store.
func kept(e *Engine, page string) bool {
	found, _ := e.st.Get("obj-"+page, new(object))
	return found
}

// later lets the time between two questions pass.
func later(e *Engine, book string, d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if b := e.books[book]; b != nil {
		b.asking = time.Time{}
		if !b.Asked.IsZero() {
			b.Asked = b.Asked.Add(-d)
		}
	}
}

// hidden checks that nothing of a notebook can be seen or opened.
func hidden(t *testing.T, e *Engine, book, page string) {
	t.Helper()
	if n := e.Notebooks(); len(n) != 0 {
		t.Fatal("still listed", n)
	}
	if hits := e.Search("precious"); len(hits) != 0 || len(e.Pages(book, Quick)) != 0 {
		t.Fatal("its page is still found", hits)
	}
	if _, err := e.OpenPage(page); !errors.Is(err, ErrGone) {
		t.Fatal("its page still opens", err)
	}
}

// An empty list, whatever stands behind it, erases nothing. The notebook is back with the next
// honest list, also offline after a restart.
func TestAMissingNotebookIsNotErased(t *testing.T) {
	for name, c := range map[string]struct{ break_, mend func(*fake, *fakeBook) }{
		"a faulty list":             {func(f *fake, _ *fakeBook) { f.unlisted = true }, func(f *fake, _ *fakeBook) { f.unlisted = false }},
		"and no answer about it":    {func(f *fake, b *fakeBook) { f.unlisted, b.answer = true, 500 }, func(f *fake, b *fakeBook) { f.unlisted, b.answer = false, 0 }},
		"and refused":               {func(f *fake, b *fakeBook) { f.unlisted, b.answer = true, 403 }, func(f *fake, b *fakeBook) { f.unlisted, b.answer = false, 0 }},
		"and a 404 of another kind": {func(f *fake, b *fakeBook) { f.unlisted, b.answer = true, 404 }, func(f *fake, b *fakeBook) { f.unlisted, b.answer = false, 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			f, a, book, page, restart := held(t)
			f.set(func() { c.break_(f, f.containers[book]) })
			for range 4 {
				must(t, a.Sync(ctx, false))
				hidden(t, a, book, page)
				later(a, book, 2*goneAfter)
			}
			a = restart()
			hidden(t, a, book, page)
			must(t, a.Sync(ctx, false))
			if !kept(a, page) {
				t.Fatal("erased")
			}
			f.set(func() { c.mend(f, f.containers[book]) })
			must(t, a.Sync(ctx, false))
			if n := a.Notebooks(); len(n) != 1 || n[0].Problem != "" || text(t, a, page) != "precious" {
				t.Fatal("did not come back", n)
			}
			if b := a.books[book]; b.Gone || b.Confirmed || !b.Asked.IsZero() {
				t.Fatalf("%+v", b)
			}
		})
	}
}

// A suspension ends the sessions, and an outage answers nothing: neither says anything about a
// notebook, however long it lasts.
func TestAnEndedSessionOrAnOutageErasesNothing(t *testing.T) {
	for name, stop := range map[string]func(*fake){
		"suspended": func(f *fake) { f.people = map[string]*person{} },
		"down":      func(f *fake) { f.down = true },
	} {
		t.Run(name, func(t *testing.T) {
			f, a, book, page, restart := held(t)
			f.set(func() { f.containers[book].roles = map[string]string{} })
			must(t, a.Sync(ctx, false)) // the first answer
			f.set(func() { stop(f) })
			for range 3 {
				later(a, book, 2*goneAfter)
				if a.Sync(ctx, false) == nil {
					t.Fatal("no error")
				}
				a = restart()
			}
			if !kept(a, page) {
				t.Fatal("erased")
			}
		})
	}
}

func TestALostNotebookIsErasedAfterTwoAnswers(t *testing.T) {
	for name, lose := range map[string]func(*fake, string){
		"removed from it": func(f *fake, id string) { f.containers[id].roles = map[string]string{} },
		"deleted":         func(f *fake, id string) { f.erase(id) },
	} {
		t.Run(name, func(t *testing.T) {
			f, a, book, page, restart := held(t)
			f.set(func() { lose(f, book) })
			for range 3 { // asked again too soon
				must(t, a.Sync(ctx, false))
				hidden(t, a, book, page)
				later(a, book, 0)
				if !kept(a, page) {
					t.Fatal("erased after one answer")
				}
			}
			later(a, book, goneAfter)
			a.mu.Lock()
			must(t, a.st.Put("book-"+book, a.books[book]))
			a.mu.Unlock()
			a = restart() // the first answer is remembered
			must(t, a.Sync(ctx, false))
			if kept(a, page) || a.books[book] != nil {
				t.Fatal("not erased after the second answer")
			}
			if left, _ := a.st.List(""); len(left) != 0 {
				t.Fatal("left on disk:", left)
			}
		})
	}
}

// The second answer has to say the same, or the count starts again.
func TestAnAnswerCanBeTakenBack(t *testing.T) {
	f, a, book, page, _ := held(t)
	roles := f.containers[book].roles
	f.set(func() { f.containers[book].roles = map[string]string{} })
	must(t, a.Sync(ctx, false))
	later(a, book, goneAfter)
	f.set(func() { f.containers[book].roles, f.unlisted = roles, true })
	must(t, a.Sync(ctx, false)) // unlisted, but the page is there
	f.set(func() { f.containers[book].roles = map[string]string{} })
	later(a, book, 0)
	must(t, a.Sync(ctx, false))
	if !kept(a, page) || a.books[book].Asked.IsZero() {
		t.Fatal("two answers with a denial between them counted")
	}
	// A clock that was set back does not shorten the time.
	a.books[book].Asked = time.Now().Add(100 * goneAfter)
	later(a, book, 0)
	must(t, a.Sync(ctx, false))
	if !kept(a, page) || a.books[book].Asked.After(time.Now()) {
		t.Fatal("a wrong clock counted")
	}
}

// Unsent edits keep their pages in sight and are never erased.
func TestALostNotebookKeepsUnsentEdits(t *testing.T) {
	f, a, book, page, _ := held(t)
	other, err := a.CreatePage(book, Quick, "Other")
	must(t, err)
	must(t, a.Sync(ctx, false))
	other = a.real(other)
	typeText(t, a, page, "mine")
	f.set(func() { f.containers[book].roles = map[string]string{} })
	for range 3 {
		must(t, a.Sync(ctx, false))
		later(a, book, goneAfter)
		if n := a.Notebooks(); len(n) != 1 || n[0].Problem == "" || n[0].CanWrite || text(t, a, page) != "mine" {
			t.Fatal(n)
		}
		if got := titles(a, book); !slices.Equal(got, []string{"Plan"}) {
			t.Fatal("more is shown than the unsent page", got)
		}
	}
	if _, err := a.OpenPage(other); !errors.Is(err, ErrGone) || a.Unsent() != 1 {
		t.Fatal(err, a.Unsent())
	}
	a.Discard(page)
	if a.books[book] != nil || kept(a, page) || kept(a, other) {
		t.Fatal("confirmed twice and still on disk")
	}
}

// Typing that was not recorded yet when the notebook went missing.
func TestTypingIsKeptWhenTheNotebookGoesMissing(t *testing.T) {
	f, a, book, page, _ := held(t)
	f.set(func() {
		f.unlisted = true
		f.listing = func() { f.listing = nil; typeText(t, a, page, "last words") }
	})
	must(t, a.Sync(ctx, false))
	if a.Unsent() != 1 || text(t, a, page) != "last words" {
		t.Fatal(a.Notebooks())
	}
	f.set(func() { f.unlisted = false })
	must(t, a.Sync(ctx, false))
	if a.Unsent() != 0 || a.Notebooks()[0].Problem != "" || text(t, a, page) != "last words" {
		t.Fatal(a.Notebooks(), book)
	}
}

// A page that is not found once is not a deleted page.
func TestAPageThatIsNotFoundIsKept(t *testing.T) {
	f, a, book, page, _ := held(t)
	sec, err := a.CreateSection(book, "", "Sec", "red")
	must(t, err)
	must(t, a.Sync(ctx, false))
	sec = a.real(sec)

	// Saving finds nothing; the change feed still has them.
	typeText(t, a, page, "newer")
	must(t, a.Rename(sec, "Renamed"))
	f.set(func() { f.refuse, f.refusals = http.StatusNotFound, 2 })
	must(t, a.Sync(ctx, false))
	if a.Unsent() != 2 || text(t, a, page) != "newer" || !slices.Equal(titles(a, book), []string{"Plan"}) {
		t.Fatal(a.Unsent(), titles(a, book))
	}
	must(t, a.Sync(ctx, false))
	if a.Unsent() != 0 || a.item(sec).Title != "Renamed" || a.objects[page] == nil {
		t.Fatal("not sent later", a.Unsent())
	}

	// Reading finds nothing: the copy from before stays, and it is asked for again.
	b := f.objects[page]
	f.set(func() { f.containers[book].seq++; b.seq, b.version, f.hide = f.containers[book].seq, b.version+1, page })
	must(t, a.Sync(ctx, false))
	if text(t, a, page) != "newer" {
		t.Fatal("dropped")
	}
	f.set(func() { f.hide = "" })
	must(t, a.Sync(ctx, false))
	if got := a.objects[page].Version; got != b.version || a.Notebooks()[0].Unreadable != 0 {
		t.Fatal("the new version was never read", got, b.version)
	}

	// Deleting finds nothing: the page is back, because the server never said that it is deleted.
	must(t, a.Delete(page))
	f.set(func() { f.hide = page })
	must(t, a.Sync(ctx, false))
	f.set(func() { f.hide = "" })
	if a.Unsent() != 0 || !slices.Equal(titles(a, book), []string{"Plan"}) {
		t.Fatal(a.Unsent(), titles(a, book))
	}
}

// Another device saves or deletes a page while the last letters typed here are not recorded yet.
func TestTypingBesideAnotherDevicesChange(t *testing.T) {
	_, a, b, book, page := pair(t)
	typeText(t, a, page, "from a")
	must(t, a.Sync(ctx, false))
	ed, _, err := b.editor(page)
	must(t, err)
	_, err = ed.doc.Apply(doc.Edit{Op: "text", Path: "0.0", Text: "from b"})
	must(t, err)
	ed.dirty = true
	must(t, b.pull(ctx, book)) // the change arrives before the letters are recorded
	must(t, b.Sync(ctx, false))
	must(t, b.Sync(ctx, false))
	if got := titles(b, book); !slices.Equal(got, []string{"Plan", "Plan (conflicting copy)"}) || text(t, b, page) != "from a" {
		t.Fatal("the other device's text was written over", got, text(t, b, page))
	}

	must(t, b.Sync(ctx, false))
	must(t, a.Delete(page))
	must(t, a.Sync(ctx, false))
	ed, _, err = b.editor(page)
	must(t, err)
	_, err = ed.doc.Apply(doc.Edit{Op: "text", Path: "0.0", Text: "last words"})
	must(t, err)
	ed.dirty = true
	must(t, b.pull(ctx, book))
	must(t, b.Sync(ctx, false))
	if s := text(t, b, only(t, b, book, "Plan (recovered copy)")); s != "last words" {
		t.Fatal(s)
	}
}

// Every page this device has is deleted, and there is a new one: the notebook is not lost.
func TestANotebookWithANewPageIsNotLost(t *testing.T) {
	f, a, book, page, _ := held(t)
	f.set(func() {
		f.unlisted = true
		c := f.containers[book]
		c.seq++
		f.objects[page].deleted, f.objects[page].seq = true, c.seq
		f.objects[f.mint("obj")] = &fakeObject{container: book, seq: c.seq}
	})
	for range 3 {
		must(t, a.Sync(ctx, false))
		later(a, book, 2*goneAfter)
	}
	if b := a.books[book]; b == nil || b.Confirmed || !b.Asked.IsZero() || !kept(a, page) {
		t.Fatalf("%+v", b)
	}
}
