package engine

import (
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
)

func TestOrderKeys(t *testing.T) {
	var keys []string
	at := func(i int) string {
		if i < 0 || i >= len(keys) {
			return ""
		}
		return keys[i]
	}
	for range 5000 {
		i := rand.Intn(len(keys) + 1)
		k, err := keyBetween(at(i-1), at(i))
		if err != nil || !orderKey.MatchString(k) || k <= at(i-1) || at(i) != "" && k >= at(i) {
			t.Fatal(at(i-1), k, at(i), err)
		}
		keys = slices.Insert(keys, i, k)
	}
	last, first := "", ""
	for range 2000 {
		last, _ = keyBetween(last, "")
		first, _ = keyBetween("", first)
	}
	if len(last) > 80 || len(first) > 80 || last == "" || first == "" {
		t.Fatal(len(last), len(first))
	}
	for _, bad := range [][2]string{{"b", "a"}, {"b", "b"}} {
		if _, err := keyBetween(bad[0], bad[1]); err == nil {
			t.Fatal(bad)
		}
	}
	for high := "z"; ; {
		var err error
		if high, err = keyBetween("i", high); err != nil {
			break
		}
		if len(high) > maxOrderKey {
			t.Fatal("no cap")
		}
	}
}

func demo(t *testing.T) (*Engine, Notebook) {
	e, err := Demo("Krotri Notes", nil)
	if err != nil {
		t.Fatal(err)
	}
	n := e.Notebooks()
	if len(n) != 2 || n[0].Name != "Personal" {
		t.Fatal(n)
	}
	return e, n[0]
}

func rows(e *Engine, n Notebook, section string) string {
	var out []string
	for _, p := range e.Pages(n.ID, section) {
		out = append(out, strings.Repeat(">", p.Level)+p.Title)
	}
	return strings.Join(out, ",")
}

func TestDemoWorksWithoutAServer(t *testing.T) {
	e, n := demo(t)
	if e.Sync(t.Context(), false) != nil {
		t.Fatal("demo tried to sync")
	}
	if hits := e.Search("COFFEE friday"); len(hits) != 1 || hits[0].Title != "Friday Errands" || hits[0].SectionTitle != "Quick Notes" {
		t.Fatal(hits)
	}
	if c := e.Colleagues(); len(c) != 3 || !c[0].Verified || c[1].ChangedTo == "" || c[2].Verified {
		t.Fatal(c)
	}
	id, err := e.CreatePage(n.ID, Quick, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.EditPage(id, doc.Edit{Op: "text", Path: "0.0", Text: "typed"}); err != nil {
		t.Fatal(err)
	}
	if e.Unsent() != 0 || len(e.Search("typed")) != 1 {
		t.Fatal("demo edit was not kept")
	}
	for _, r := range e.Folders(n.ID) {
		for _, p := range e.Pages(n.ID, r.ID) {
			if _, err := e.OpenPage(p.ID); err != nil {
				t.Fatal(p, err)
			}
		}
	}
	if _, err := e.Share(t.Context(), id, 1); err == nil {
		t.Fatal("demo made a link")
	}
}

func TestMovingPagesTakesSubpagesAlong(t *testing.T) {
	e, n := demo(t)
	sec, err := e.CreateSection(n.ID, "", "S", "red")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, title := range []string{"A", "B", "C", "D"} {
		if ids[title], err = e.CreatePage(n.ID, sec, title); err != nil {
			t.Fatal(err)
		}
	}
	step := func(id, how, want string) {
		t.Helper()
		if err := e.ShiftPage(ids[id], how); err != nil {
			t.Fatal(err)
		}
		if got := rows(e, n, sec); got != want {
			t.Fatalf("%s %s: %s, want %s", id, how, got, want)
		}
	}
	step("A", "in", "A,B,C,D")
	step("B", "in", "A,>B,C,D")
	step("C", "in", "A,>B,>C,D")
	step("C", "in", "A,>B,>>C,D")
	step("D", "up", "D,A,>B,>>C")
	step("D", "down", "A,>B,>>C,D")
	step("A", "down", "D,A,>B,>>C")
	step("B", "out", "D,A,B,>C")
	step("B", "up", "D,B,>C,A")
	if err := e.MovePage(ids["B"], Quick); err != nil {
		t.Fatal(err)
	}
	if got := rows(e, n, sec) + "|" + rows(e, n, Quick); got != "D,A|Friday Errands,B,>C" {
		t.Fatal(got)
	}
	if err := e.Delete(sec); err != nil {
		t.Fatal(err)
	}
	if got := rows(e, n, Quick); !strings.Contains(got, "A") || !strings.Contains(got, "D") {
		t.Fatal(got)
	}
}

func TestGroupsNeverLoop(t *testing.T) {
	e, n := demo(t)
	a, _ := e.CreateGroup(n.ID, "", "a", "red")
	b, _ := e.CreateGroup(n.ID, a, "b", "red")
	if e.MoveFolder(a, b) == nil {
		t.Fatal("a group went inside itself")
	}
	// Another client wrote a loop: both groups still show.
	if err := e.change(a, map[string]any{"group": b}); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range e.Folders(n.ID) {
		if r.Type == "group" {
			seen++
		}
	}
	if seen != 2 {
		t.Fatal(seen)
	}
}
