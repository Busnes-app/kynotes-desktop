package engine

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Status is the line at the foot of the sidebar.
type Status struct {
	Online   bool   `json:"online"`
	Problem  string `json:"problem"`
	Unsent   int    `json:"unsent"`
	Refused  int    `json:"refused"`
	Damaged  int    `json:"damaged"` // edits on disk that no longer open
	LastSync string `json:"lastSync"`
	Expired  bool   `json:"expired"`
	Changed  int    `json:"changedKeys"`
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Status{Online: e.online, Problem: e.problem, Unsent: len(e.edits), Damaged: e.damaged, Expired: e.expired, Changed: len(e.trust.Changed)}
	for _, ed := range e.edits {
		if ed.Problem != "" {
			s.Refused++
		}
	}
	if !e.lastSync.IsZero() {
		s.LastSync = e.lastSync.UTC().Format(time.RFC3339)
	}
	return s
}

type Notebook struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CanWrite   bool   `json:"canWrite"`
	CanDelete  bool   `json:"canDelete"`
	Problem    string `json:"problem"`
	Unreadable int    `json:"unreadable"`
	Pages      int    `json:"pages"`
}

func (e *Engine) Notebooks() []Notebook {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Notebook{}
	for _, b := range e.books {
		if b.Role == "" && b.Name == "" && b.problem == "" {
			continue // still being read for the first time
		}
		if b.Gone && !slices.ContainsFunc(e.editList(), func(ed *edit) bool { return ed.Container == b.ID }) {
			continue
		}
		n := Notebook{ID: b.ID, Name: b.Name, CanWrite: b.canWrite() && !e.locked(b), CanDelete: b.Role == "owner" && !b.Gone, Problem: b.problem, Unreadable: len(b.Unreadable), Pages: len(e.items(b.ID, "page"))}
		if b.Gone {
			n.Problem = "The server no longer lists this notebook. Your unsent changes are kept on this device until you discard them."
		}
		if n.Name == "" {
			n.Name = "Locked notebook"
			if b.Shared == 0 {
				n.Name = "Unfinished notebook"
				n.Problem = cmp.Or(n.Problem, "This notebook has no encryption key yet. Open it in the web app to finish setting it up, or delete it.")
			} else if b.unnamed {
				n.Name = "Unnamed notebook"
			} else {
				n.Problem = cmp.Or(n.Problem, errNoKey.Error())
			}
		}
		if b.canWrite() && e.locked(b) {
			n.Problem = cmp.Or(n.Problem, errNoKey.Error())
		}
		if n.Unreadable > 0 {
			n.Problem = cmp.Or(n.Problem, "Some pages cannot be opened with the keys this device has.")
		}
		if b.unnamed && b.Name == "" {
			n.Problem = cmp.Or(n.Problem, "This notebook's name cannot be opened. Its pages still sync. Renaming the notebook replaces the name.")
		} else if b.unnamed {
			n.Problem = cmp.Or(n.Problem, "This notebook's current name cannot be opened, so you see the last one this device could read. Its pages still sync. Renaming the notebook replaces the name.")
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b Notebook) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

// Folder is a row of the section list: a group, a section, or Quick Notes.
type Folder struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Color string `json:"color"`
	Group string `json:"group"`
	Depth int    `json:"depth"`
	Pages int    `json:"pages"`
}

func (e *Engine) Folders(container string) []Folder {
	e.mu.Lock()
	defer e.mu.Unlock()
	groups, sections := e.groups(container), e.items(container, "section")
	out := []Folder{}
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, s := range sections {
			if parentOf(s, groups) == parent {
				out = append(out, Folder{s.ID, "section", s.Title, s.Color, parent, depth, len(e.pagesIn(container, s.ID))})
			}
		}
		for _, g := range e.items(container, "group") {
			if parentOf(g, groups) == parent {
				out = append(out, Folder{g.ID, "group", g.Title, g.Color, parent, depth, 0})
				walk(g.ID, depth+1)
			}
		}
	}
	walk("", 0)
	if e.books[container] != nil {
		out = append(out, Folder{ID: Quick, Type: "quick", Title: "Quick Notes", Color: "gray", Pages: len(e.pagesIn(container, Quick))})
	}
	return out
}

type PageRow struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Snippet  string `json:"snippet"`
	Level    int    `json:"level"`
	Children bool   `json:"children"`
	SavedAt  string `json:"savedAt"`
	Pending  bool   `json:"pending"`
	Problem  string `json:"problem"`
}

func (e *Engine) Pages(container, section string) []PageRow {
	e.mu.Lock()
	defer e.mu.Unlock()
	list := e.pagesIn(container, section)
	lv := levels(list)
	out := make([]PageRow, len(list))
	for n, p := range list {
		out[n] = PageRow{ID: p.ID, Title: p.Title, Snippet: cut(squash(p.text()), 0, 120), Level: lv[n],
			Children: n+1 < len(list) && lv[n+1] > lv[n], SavedAt: p.SavedAt, Pending: p.Pending, Problem: p.Problem}
	}
	return out
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func cut(s string, from, runes int) string {
	for from > 0 && from < len(s) && !utf8.RuneStart(s[from]) {
		from--
	}
	out := s[min(from, len(s)):]
	n := 0
	for i := range out {
		if n == runes {
			return out[:i] + "…"
		}
		n++
	}
	return out
}

type Hit struct {
	Notebook     string `json:"notebook"`
	NotebookName string `json:"notebookName"`
	Section      string `json:"section"`
	SectionTitle string `json:"sectionTitle"`
	Page         string `json:"page"`
	Title        string `json:"title"`
	Snippet      string `json:"snippet"`

	score int
}

// Search looks through every page on this device; the query never leaves it. Every word must
// appear in the title or the text.
func (e *Engine) Search(query string) []Hit {
	terms := strings.Fields(strings.ToLower(query))
	out := []Hit{}
	if len(terms) == 0 {
		return out
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.commitAll()
	for _, b := range e.books {
	pages:
		for _, p := range e.items(b.ID, "page") {
			title, text := strings.ToLower(p.Title), strings.ToLower(p.text())
			score := 0
			for _, t := range terms {
				inTitle, inText := strings.Contains(title, t), strings.Contains(text, t)
				if !inTitle && !inText {
					continue pages
				}
				if inTitle {
					score += 10
				}
				if strings.HasPrefix(title, t) {
					score += 5
				}
				if inText {
					score += 3
				}
			}
			h := Hit{Notebook: b.ID, NotebookName: b.Name, Section: e.sectionOf(p), SectionTitle: "Quick Notes", Page: p.ID, Title: p.Title, Snippet: snippet(p.text(), terms), score: score}
			if s := e.item(h.Section); s != nil {
				h.SectionTitle = s.Title
			}
			out = append(out, h)
		}
	}
	slices.SortFunc(out, func(a, b Hit) int {
		return cmp.Or(b.score-a.score, strings.Compare(a.Title, b.Title), strings.Compare(a.Page, b.Page))
	})
	return out[:min(len(out), 50)]
}

func snippet(text string, terms []string) string {
	text = squash(text)
	lower := strings.ToLower(text)
	for _, t := range terms {
		// Lower-casing can change lengths; the index is then only a guess, which cut keeps legal.
		if at := strings.Index(lower, t); at >= 0 {
			if at < 40 {
				return cut(text, 0, 120)
			}
			return "…" + cut(text, at-30, 120)
		}
	}
	return cut(text, 0, 120)
}

// Colleagues lists the keys this device trusts for other people.
func (e *Engine) Colleagues() []Colleague {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.trust.colleagues(e.public)
}

// OwnFingerprint is what a colleague compares when this account's key changed.
func (e *Engine) OwnFingerprint() string {
	return fingerprint(b64(e.public))
}

// Verify marks a key as compared in person. shown is the key the user looked at.
func (e *Engine) Verify(user, shown string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if shown == "" || e.trust.Pins[user] != shown || e.trust.Changed[user] != "" {
		return errKeyMoved
	}
	return e.amendTrust(func(t *Trust) { t.Verified[user] = shown })
}

// TrustNewKey replaces a pin with the changed key the user looked at, if the server still shows it.
func (e *Engine) TrustNewKey(ctx context.Context, user, shown string) error {
	if e.api != nil {
		id, err := e.api.UserIdentity(ctx, user)
		if err != nil {
			return err
		}
		if id == nil || !sameKey(id.PublicKey, shown) {
			return errKeyMoved
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if shown == "" || e.trust.Changed[user] != shown {
		return errKeyMoved
	}
	if err := e.amendTrust(func(t *Trust) {
		t.Pins[user] = shown
		delete(t.Changed, user)
		delete(t.Verified, user)
	}); err != nil {
		return err
	}
	for _, b := range e.books { // read every notebook's keys again
		b.keyed = time.Time{}
	}
	select {
	case e.wake <- struct{}{}:
	default:
	}
	return nil
}
