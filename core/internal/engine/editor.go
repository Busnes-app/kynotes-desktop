package engine

import (
	"errors"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
)

const maxUndo = 100

// editor is an open page. Its document is ahead of the edit record by at most persistAfter.
type editor struct {
	doc        *doc.Document
	dirty      bool
	undo, redo []string
	last       string // the text block being typed in, one undo step
	at         time.Time
	timer      *time.Timer
}

// Page is an open page as the editor shows it.
type Page struct {
	ID       string     `json:"id"`
	Notebook string     `json:"notebook"`
	Section  string     `json:"section"`
	Title    string     `json:"title"`
	CanWrite bool       `json:"canWrite"`
	Problem  string     `json:"problem"`
	SavedAt  string     `json:"savedAt"`
	Pending  bool       `json:"pending"`
	CanUndo  bool       `json:"canUndo"`
	CanRedo  bool       `json:"canRedo"`
	Local    bool       `json:"local"` // the server has not seen it
	View     doc.View   `json:"view"`
	Focus    *doc.Focus `json:"focus,omitempty"`
}

func (e *Engine) editor(id string) (*editor, *Item, error) {
	i := e.item(id)
	if i == nil || i.Type != "page" {
		return nil, nil, ErrGone
	}
	ed := e.editors[i.ID]
	if ed == nil {
		ed = &editor{doc: doc.Open(i.Body)}
		e.editors[i.ID] = ed
	}
	return ed, i, nil
}

func (e *Engine) OpenPage(id string) (Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ed, i, err := e.editor(id)
	if err != nil {
		return Page{}, err
	}
	return e.page(ed, i), nil
}

func (e *Engine) page(ed *editor, i *Item) Page {
	b := e.books[i.Container]
	return Page{ID: i.ID, Notebook: i.Container, Section: e.sectionOf(i), Title: i.Title, Problem: i.Problem, SavedAt: i.SavedAt,
		CanWrite: b != nil && b.canWrite() && !e.locked(b) && ed.doc.ReadOnly() == "", Pending: i.Pending || ed.dirty,
		CanUndo: len(ed.undo) > 0, CanRedo: len(ed.redo) > 0, Local: e.objects[i.ID] == nil, View: ed.doc.View()}
}

// EditPage applies one editor operation and returns the page after it.
func (e *Engine) EditPage(id string, op doc.Edit) (Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ed, i, err := e.editor(id)
	if err != nil {
		return Page{}, err
	}
	if _, err := e.writable(i.Container); err != nil {
		return Page{}, err
	}
	same := op.Op == "text" && ed.last == op.Path && time.Since(ed.at) < time.Second
	before := ""
	if !same {
		before = ed.doc.Body()
	}
	focus, err := ed.doc.Apply(op)
	if err != nil {
		return Page{}, err
	}
	if !same {
		ed.push(before)
	}
	ed.last, ed.at = "", time.Now()
	if op.Op == "text" {
		ed.last = op.Path
	}
	e.touch(i.ID, ed)
	p := e.page(ed, i)
	if focus.Path != "" {
		p.Focus = &focus
	}
	return p, nil
}

func (ed *editor) push(body string) {
	if len(ed.undo) >= maxUndo {
		ed.undo = ed.undo[1:]
	}
	ed.undo, ed.redo = append(ed.undo, body), nil
}

func (e *Engine) touch(id string, ed *editor) {
	ed.dirty = true
	if ed.timer != nil {
		ed.timer.Stop()
	}
	ed.timer = time.AfterFunc(persistAfter, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if !e.closed {
			e.commit(e.real(id))
		}
	})
}

// Undo steps back; Redo forward.
func (e *Engine) Undo(id string, redo bool) (Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ed, i, err := e.editor(id)
	if err != nil {
		return Page{}, err
	}
	if _, err := e.writable(i.Container); err != nil {
		return Page{}, err
	}
	from, to := &ed.undo, &ed.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return e.page(ed, i), nil
	}
	*to = append(*to, ed.doc.Body())
	body := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	ed.doc, ed.last = doc.Open(body), ""
	e.touch(i.ID, ed)
	return e.page(ed, i), nil
}

// commit moves an open page's changes into its edit record, on disk.
func (e *Engine) commit(id string) {
	ed := e.editors[id]
	if ed == nil || !ed.dirty {
		return
	}
	i := e.item(id)
	if i == nil {
		return
	}
	body := ed.doc.Body()
	if body == i.Body {
		ed.dirty = false
		return
	}
	if err := e.record(id, map[string]any{"body": body}); err != nil {
		e.problem = "This page could not be saved on this device: " + err.Error()
		e.notify(Event{Kind: "status"})
		return
	}
	ed.dirty = false
	e.notify(Event{Kind: "tree"})
}

func (e *Engine) commitAll() {
	for id := range e.editors {
		e.commit(id)
	}
}

// reload shows a page's new server copy, unless the user is in the middle of an edit.
func (e *Engine) reload(id string) {
	ed := e.editors[id]
	if ed == nil || ed.dirty || e.edits[id] != nil {
		return
	}
	i := e.item(id)
	if i == nil {
		delete(e.editors, id)
		e.notify(Event{Kind: "page", ID: id})
		return
	}
	if ed.doc.Body() != i.Body {
		ed.doc, ed.undo, ed.redo, ed.last = doc.Open(i.Body), nil, nil, ""
	}
	e.notify(Event{Kind: "page", ID: id})
}

// PageText is a page as plain text, for copying out what the server refused.
func (e *Engine) PageText(id string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ed, i, err := e.editor(id)
	if err != nil {
		return "", err
	}
	text := ed.doc.PlainText()
	if i.Title != "" {
		text = i.Title + "\n\n" + text
	}
	return text, nil
}

var errOffline = errors.New("You are offline. This needs the server.")
