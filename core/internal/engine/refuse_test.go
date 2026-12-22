//go:build kynotes_loopback

package engine

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
)

// What a request holds is its own: changing it changes nothing the engine keeps, and the engine
// goes on beside it.
func TestRequestsGetCopies(t *testing.T) {
	_, a, _, book, page := pair(t)
	b, i, err := a.lookup(page)
	must(t, err)
	b.Name, i.Title, i.Version = "changed", "changed", 99
	if a.Notebooks()[0].Name == "changed" {
		t.Fatal("a request changed the engine's notebook")
	}
	if p, err := a.OpenPage(page); err != nil || p.Title == "changed" {
		t.Fatal("a request changed the engine's page", err)
	}
	_, i, err = a.settle(ctx, page)
	must(t, err)
	i.Title = "changed"
	if p, _ := a.OpenPage(page); p.Title == "changed" {
		t.Fatal("a request changed the engine's page")
	}
	a.Pages(book, Quick)[0].Title = "changed"
	if a.Pages(book, Quick)[0].Title == "changed" {
		t.Fatal("a list is shared with the engine")
	}
	view, err := a.OpenPage(page)
	must(t, err)
	view.View.Blocks[0].Text = "changed"
	if text(t, a, page) != "first" {
		t.Fatal("a page's blocks are shared with the engine")
	}

	// Run with -race: readers beside a writer.
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			for range 20 {
				_, i, err := a.lookup(page)
				if err != nil {
					t.Error(err)
					return
				}
				i.Problem = i.Title
				a.Pages(book, Quick)
				a.Folders(book)
				a.Notebooks()
			}
		})
	}
	for range 20 {
		must(t, a.Rename(page, "Plan"))
	}
	all.Wait()
}

func TestNothingIsSentThatCannotBeFinished(t *testing.T) {
	f := newFake(t)
	srv := f.serve(t)
	owner, reader := f.person(), f.person()
	a, _ := f.engine(srv, owner, nil, nil)
	uploads := func() int { return len(f.files) + len(f.upload) }
	write := func(e *Engine, page, s string) error {
		_, err := e.EditPage(page, doc.Edit{Op: "text", Path: "0.0", Text: s})
		return err
	}

	if _, err := a.CreateNotebook(ctx, strings.Repeat("x", 5000)); err == nil || len(f.containers) != 0 {
		t.Fatal("a notebook was made for a name the server does not take", err)
	}
	book, err := a.CreateNotebook(ctx, "Shared")
	must(t, err)
	page, err := a.CreatePage(book, Quick, "Note")
	must(t, err)
	must(t, a.Sync(ctx, false))
	page = a.real(page)
	f.share(a, owner, reader, book, "reader")
	b, _ := f.engine(srv, reader, nil, nil)
	must(t, b.Sync(ctx, false))

	// Read only: no upload, no new name.
	if _, err := b.AddFile(ctx, page, "a.txt", "text/plain", []byte("x")); !errors.Is(err, ErrReadOnly) || uploads() != 0 {
		t.Fatal(err, uploads())
	}
	if err := b.RenameNotebook(ctx, book, "Mine"); !errors.Is(err, ErrReadOnly) || f.containers[book].metaVersion != 1 {
		t.Fatal(err)
	}

	// The keys rotated and this device was not given the new one.
	must(t, write(a, page, "typed before"))
	f.set(func() { f.containers[book].generation++ })
	_ = a.Sync(ctx, false)
	if _, err := a.AddFile(ctx, page, "a.txt", "text/plain", []byte("x")); !errors.Is(err, errNoKey) || uploads() != 0 {
		t.Fatal(err, uploads())
	}
	if _, err := a.CreatePage(book, Quick, "never"); !errors.Is(err, errNoKey) {
		t.Fatal("a page was started that cannot be sent:", err)
	}
	if err := write(a, page, "never"); !errors.Is(err, errNoKey) {
		t.Fatal("typing was taken that cannot be sent:", err)
	}
	if n := a.Notebooks()[0]; n.CanWrite || n.Problem == "" {
		t.Fatal(n)
	}
	if p, _ := a.OpenPage(page); p.CanWrite {
		t.Fatal("the page looks editable")
	}
	// What was typed while it still could be sent stays.
	if got := text(t, a, page); got != "typed before" || a.Unsent() != 1 {
		t.Fatal(got, a.Unsent())
	}

	// A notebook without any key.
	f.set(func() {
		f.containers["cnt_x"] = &fakeBook{id: "cnt_x", generation: 1, seq: 1, roles: map[string]string{owner.id: "owner"}}
	})
	_ = a.Sync(ctx, false)
	if _, err := a.CreatePage("cnt_x", Quick, "never"); !errors.Is(err, errNoKey) {
		t.Fatal("a page was started in a notebook without a key:", err)
	}
}

// Typing that was not on disk yet when the notebook closed is kept, not dropped.
func TestTypingIsKeptWhenTheNotebookCloses(t *testing.T) {
	_, a, _, book, page := pair(t)
	typeText(t, a, page, "last words")
	a.mu.Lock()
	a.books[book].Role = "reader"
	a.mu.Unlock()
	a.Close()
	if ed := a.edits[a.real(page)]; ed == nil || !strings.Contains(string(ed.Raw), "last words") {
		t.Fatal("the typing is gone")
	}
}
