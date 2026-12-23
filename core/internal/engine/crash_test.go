//go:build kynotes_loopback

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
)

// cutDisk is a disk that stops at one write, together with the network: from then on this process changes
// nothing any more, on disk or on the server, as when it is killed there.
type cutDisk struct {
	Records
	mu   sync.Mutex
	left int // writes until then; negative is never
	n    int
	stop func()
}

var errCut = errors.New("the power is cut")

func (c *cutDisk) write(do func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.left == 0 {
		c.stop()
		return errCut
	}
	c.left--
	c.n++
	return do()
}
func (c *cutDisk) Put(r string, v any) error {
	return c.write(func() error { return c.Records.Put(r, v) })
}
func (c *cutDisk) Delete(r string) error { return c.write(func() error { return c.Records.Delete(r) }) }

// everything is what a new device reads: every page by title, with its section and text.
func everything(t *testing.T, e *Engine, book string) map[string]string {
	t.Helper()
	out := map[string]string{}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, kind := range []string{"page", "section", "group"} {
		for _, i := range e.items(book, kind) {
			if _, twice := out[kind+" "+i.Title]; twice {
				t.Errorf("%s %q is there twice", kind, i.Title)
			}
			in := ""
			if s := e.item(i.Section); s != nil {
				in = s.Title
			} else if g := e.item(i.Group); g != nil {
				in = g.Title
			}
			out[kind+" "+i.Title] = in + ": " + strings.TrimSpace(i.text())
		}
	}
	return out
}

// The queue is cut at every write there is: while edits are recorded, sent, answered, given their
// server IDs, merged, copied and dropped. After a restart everything recorded arrives once.
func TestACrashAtEveryStepLosesNothing(t *testing.T) {
	// run plays the same day with the power cut at one write. It returns what a new device reads, the
	// number of writes, how many of them recorded edits, and what the user had been told is recorded.
	run := func(t *testing.T, at int) (end map[string]string, writes, recorded int, told []string) {
		f := newFake(t)
		srv := f.serve(t)
		me := f.person()
		other, _ := f.engine(srv, me, nil, nil)
		book, err := other.CreateNotebook(ctx, "Work")
		must(t, err)
		id := map[string]string{}
		for _, title := range []string{"Conflict", "Deleted there", "Moved", "Deleted here"} {
			id[title], err = other.CreatePage(book, Quick, title)
			must(t, err)
			typeText(t, other, id[title], "first")
		}
		must(t, other.Sync(ctx, false))
		for title := range id {
			id[title] = other.real(id[title])
		}
		disk := &cutDisk{Records: store.Memory(), left: -1, stop: func() { f.set(func() { f.down = true }) }}
		var trust *Trust
		open := func() *Engine {
			e, _ := f.engine(srv, me, disk, trust)
			return e
		}
		a := open()
		must(t, a.Sync(ctx, false))
		trust = a.trust

		// Meanwhile, on the other device.
		typeText(t, other, id["Conflict"], "theirs")
		typeText(t, other, id["Moved"], "text of the other device")
		must(t, other.Delete(id["Deleted there"]))
		must(t, other.Sync(ctx, false))

		disk.mu.Lock()
		disk.left, disk.n = at, 0
		disk.mu.Unlock()
		// do is one thing the user does. It counts once its record is on disk.
		do := func(what string, act func() error) {
			err := act()
			a.mu.Lock()
			a.commitAll()
			a.mu.Unlock()
			disk.mu.Lock()
			alive := disk.left != 0
			recorded = disk.n
			disk.mu.Unlock()
			if alive {
				must(t, err)
				told = append(told, what)
			}
		}
		write := func(page, s string) func() error {
			return func() error {
				_, err := a.EditPage(page, doc.Edit{Op: "text", Path: "0.0", Text: s})
				return err
			}
		}
		var group, section, page string
		do("group Group", func() (err error) { group, err = a.CreateGroup(book, "", "Group", "blue"); return })
		do("section Section", func() (err error) { section, err = a.CreateSection(book, group, "Section", "red"); return })
		do("page New", func() (err error) { page, err = a.CreatePage(book, section, "New"); return })
		do("new text", func() error { return write(page, "new text")() })
		do("mine", write(id["Conflict"], "mine"))
		do("last words", write(id["Deleted there"], "last words"))
		do("move", func() error { return a.MovePage(id["Moved"], section) })
		do("delete", func() error { return a.Delete(id["Deleted here"]) })
		for range 6 {
			if a.Sync(ctx, false) != nil {
				break
			}
		}
		disk.mu.Lock()
		writes, disk.left = disk.n, -1
		disk.mu.Unlock()
		a.Close()

		// The next start.
		f.set(func() { f.down = false })
		a = open()
		for range 6 {
			must(t, a.Sync(ctx, false))
		}
		if n := a.Unsent(); n != 0 || a.Status().Damaged != 0 {
			t.Errorf("%d edits are never sent: %+v", n, a.edits)
		}
		fresh, _ := f.engine(srv, me, nil, nil)
		must(t, fresh.Sync(ctx, false))
		end = everything(t, fresh, book)
		if here := everything(t, a, book); !maps.Equal(here, end) {
			t.Errorf("this device shows\n%v\nthe server has\n%v", here, end)
		}
		if len(f.conflicts) != 0 {
			t.Errorf("%d conflicts stay open", len(f.conflicts))
		}
		a.Close()
		fresh.Close()
		other.Close()
		return
	}

	want, writes, recorded, all := run(t, -1)
	if !maps.Equal(want, map[string]string{
		"group Group": ": ", "section Section": "Group: ", "page New": "Section: new text",
		"page Conflict": ": theirs", "page Conflict (conflicting copy)": ": mine",
		"page Deleted there (recovered copy)": ": last words", "page Moved": "Section: text of the other device",
	}) || len(all) != 8 || writes < 30 {
		t.Fatalf("without a cut: %v\n%d writes, told %v", want, writes, all)
	}
	t.Logf("%d writes, %d of them while recording", writes, recorded)
	for at := range writes {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			got, _, _, told := run(t, at)
			if len(told) == len(all) {
				if !maps.Equal(got, want) {
					t.Fatalf("got\n%v\nwant\n%v", got, want)
				}
				return
			}
			// Cut while recording: what the user was told is recorded arrives, and nothing twice.
			b, _ := json.Marshal(got)
			for _, what := range told {
				switch what {
				case "move":
					if !strings.HasPrefix(got["page Moved"], "Section: ") {
						t.Error("the move is lost", got)
					}
				case "delete":
					if _, there := got["page Deleted here"]; there {
						t.Error("the deletion is lost", got)
					}
				default:
					if _, title := got[what]; !title && strings.Count(string(b), what) != 1 {
						t.Errorf("%q is there %d times: %s", what, strings.Count(string(b), what), b)
					}
				}
			}
			if slices.Contains(told, "mine") && !strings.Contains(got["page Conflict"], "theirs") {
				t.Error("the other device's text was written over", got)
			}
		})
	}
}
