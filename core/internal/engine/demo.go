package engine

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
)

// DemoUser is shown as the account in demo mode. The .invalid domain can never be real.
const DemoUser = "demo@example.invalid"

type demoPage struct{ section, title, savedAt, body string }

// Demo returns an engine over sample notes: no server, no disk, no Secret Service.
func Demo(brand string, notify func(Event)) (*Engine, error) {
	st := store.Memory()
	put := func(container, id, savedAt string, payload map[string]any) error {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		return st.Put("obj-"+id, object{ID: id, Container: container, Raw: raw, Version: 1, SavedAt: savedAt})
	}
	books := []struct {
		id, name string
		sections [][3]string
		pages    []demoPage
	}{
		{"cnt_00000000000000000000000001", "Personal", [][3]string{
			{"obj_00000000000000000000000001", "Getting started", "purple"},
			{"obj_00000000000000000000000002", "Ideas", "teal"},
		}, []demoPage{
			{"obj_00000000000000000000000001", "Welcome to " + brand, "2026-12-04T10:00:00Z", blocks(
				h(1, "Welcome to "+brand),
				p("This offline demo runs entirely on your device. Explore notebooks, sections, rich blocks, on-device search, and Settings without signing in."),
				check(true, "Browse notebooks and sections"),
				check(true, "Edit rich block notes offline"),
				check(false, "Try on-device Search and Appearance settings"),
				block("quote", nil, "Nothing created or edited in demo mode is uploaded or saved to disk."))},
			{"obj_00000000000000000000000001", "Sketch: garden plan", "2026-12-04T09:20:00Z", demoInk()},
			{"obj_00000000000000000000000002", "Weekend Packing List", "2026-12-03T15:30:00Z", blocks(
				h(2, "Weekend Packing List"),
				bullet("Charger and travel adapter"), bullet("Rain jacket and trail shoes"), bullet("Paper notebook and pen"))},
			{"", "Friday Errands", "2026-12-04T08:15:00Z", blocks(
				p("Remember to pick up coffee beans and check the train schedule for Friday."))},
		}},
		{"cnt_00000000000000000000000002", "Project Plan", [][3]string{{"obj_00000000000000000000000003", "Meetings", "blue"}}, []demoPage{
			{"obj_00000000000000000000000003", "Launch Readiness Notes", "2026-12-04T09:45:00Z", blocks(
				h(1, "Launch Readiness Notes"),
				p("Key milestones for the upcoming release across mobile, web and Linux."),
				block("codeBlock", map[string]any{"language": "sh"}, "make check && make bundle"),
				check(true, "Verify light and dark themes"),
				check(false, "Review the narrow window layout"))},
		}},
	}
	n := 100
	for _, b := range books {
		if err := st.Put("book-"+b.id, book{ID: b.id, Name: b.name, Role: "owner", Migrated: true}); err != nil {
			return nil, err
		}
		order := ""
		for _, s := range b.sections {
			order, _ = keyBetween(order, "")
			if err := put(b.id, s[0], "", map[string]any{"type": "section", "title": s[1], "color": s[2], "order": order}); err != nil {
				return nil, err
			}
		}
		for _, pg := range b.pages {
			n++
			order, _ = keyBetween(order, "")
			page := map[string]any{"type": "page", "title": pg.title, "body": pg.body, "order": order, "level": 0}
			if pg.section != "" {
				page["section"] = pg.section
			}
			id := "obj_" + strings.Repeat("0", 23) + string("0123456789"[n/100]) + string("0123456789"[n/10%10]) + string("0123456789"[n%10])
			if err := put(b.id, id, pg.savedAt, page); err != nil {
				return nil, err
			}
		}
	}
	// Android's three sample colleagues: compared, key changed, not compared yet.
	key := func(b byte) string {
		return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(rune(b)), 32)))
	}
	t := (&Trust{}).init()
	t.Pins["usr_demoada000000000000000000"], t.Verified["usr_demoada000000000000000000"] = key(2), key(2)
	t.Pins["usr_demoben000000000000000000"], t.Changed["usr_demoben000000000000000000"] = key(3), key(4)
	t.Pins["usr_democy0000000000000000000"] = key(5)
	t.Names["usr_demoada000000000000000000"], t.Names["usr_demoben000000000000000000"], t.Names["usr_democy0000000000000000000"] = "Ada (sample)", "Ben (sample)", "Cy (sample)"
	e, err := New(Options{Store: st, Trust: t, Notify: notify})
	if err == nil {
		e.public = []byte(strings.Repeat("\x01", 32))
	}
	return e, err
}

func block(kind string, props map[string]any, text string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	return map[string]any{"type": kind, "props": props, "content": []any{map[string]any{"type": "text", "text": text, "styles": map[string]any{}}}, "children": []any{}}
}

func h(level int, text string) map[string]any {
	return block("heading", map[string]any{"level": level}, text)
}
func p(text string) map[string]any      { return block("paragraph", nil, text) }
func bullet(text string) map[string]any { return block("bulletListItem", nil, text) }
func check(done bool, text string) map[string]any {
	return block("checkListItem", map[string]any{"checked": done}, text)
}

func blocks(list ...map[string]any) string {
	b, _ := json.Marshal(map[string]any{"format": doc.FormatBlockNote, "document": list})
	return string(b)
}

// demoInk is a small drawing: a bed, a path and a highlighted corner.
func demoInk() string {
	line := func(pts ...float64) []float64 {
		var out []float64
		for i := 0; i+3 < len(pts); i += 2 {
			for s := 0; s < 12; s++ {
				t := float64(s) / 12
				out = append(out, pts[i]+(pts[i+2]-pts[i])*t, pts[i+1]+(pts[i+3]-pts[i+1])*t, 0.3+0.5*t)
			}
		}
		return append(out, pts[len(pts)-2], pts[len(pts)-1], 0.5)
	}
	stroke := func(id, tool, color string, size int, pts []float64) map[string]any {
		return map[string]any{"id": id, "tool": tool, "color": color, "size": size, "points": pts}
	}
	b, _ := json.Marshal(map[string]any{"format": doc.FormatCanvas,
		"boxes": []any{map[string]any{"id": "box-1", "x": 24, "y": 24, "width": 320, "blocks": []any{
			h(2, "Garden plan"), p("Raised bed by the south wall. Leave the path one metre wide.")}}},
		"strokes": []any{
			stroke("bed", "pen", "green", 4, line(40, 190, 230, 182, 236, 268, 44, 274, 40, 190)),
			stroke("path", "pen", "ink", 3, line(30, 330, 110, 312, 190, 326, 300, 306)),
			stroke("sun", "highlighter", "yellow", 18, line(60, 210, 210, 206)),
			stroke("mark", "pen", "red", 4, line(262, 206, 276, 224, 304, 184)),
		}})
	return string(b)
}
