package doc

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// web.json holds a canvas page as the web editor stores it: every block type its schema offers,
// nested children, coloured text, a link, ink, and fields and types this app has never heard of.
func webPage(t testing.TB) string {
	b, err := os.ReadFile("testdata/web.json")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestUneditedBodyIsReturnedByteForByte(t *testing.T) {
	for _, body := range []string{
		webPage(t), Empty(), "", "  ", "plain text\nsecond line", "{broken", `[1,2]`,
		`{"format":"kynotes.future.v9","x":1}`, `{ "format" : "kynotes.blocknote.v1", "document":[ {"type":"paragraph","content":"\ud800 lone"} ] }`,
		`{"format":"kynotes.canvas.v1","boxes":7}`, strings.Repeat("[", 5000),
	} {
		d := Open(body)
		d.View()
		d.PlainText()
		if d.Body() != body {
			t.Fatalf("body changed without an edit:\n%s\n%s", body, d.Body())
		}
	}
}

func TestParserKeepsEveryByteOfCompactJSON(t *testing.T) {
	body := webPage(t)
	n, err := parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if n.String() != body {
		t.Fatal("tree does not write back what it read")
	}
}

// Editing any one block changes that block's own text and nothing else in the page.
func TestEditingOneBlockPreservesAllOthers(t *testing.T) {
	body := webPage(t)
	edited := 0
	for _, target := range Open(body).View().Blocks {
		d := Open(body)
		_, err := d.Apply(Edit{Op: "text", Path: target.Path, Text: target.Text + " added"})
		if !target.Editable {
			if err == nil || d.Body() != body {
				t.Fatalf("%s block accepted a text edit", target.Type)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		edited++
		// Undo the one change by hand: the page must then equal the original in every field.
		list, at, err := d.find(target.Path)
		if err != nil {
			t.Fatal(err)
		}
		original := Open(body)
		olist, oat, _ := original.find(target.Path)
		list.kids[at].set("content", olist.kids[oat].get("content"))
		if !sameJSON(t, d.Body(), body) {
			t.Fatalf("editing %s %s changed something else", target.Path, target.Type)
		}
		if olist.kids[oat].get("content").is('a') && d.Body() != body {
			t.Fatalf("editing %s %s changed bytes elsewhere", target.Path, target.Type)
		}
	}
	if edited < 10 {
		t.Fatalf("only %d editable blocks in the fixture", edited)
	}
}

func sameJSON(t testing.TB, a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		t.Fatal("invalid JSON")
	}
	return reflect.DeepEqual(x, y)
}

func TestInkAndUnknownDataSurviveEveryKindOfEdit(t *testing.T) {
	d := Open(webPage(t))
	for _, e := range []Edit{
		{Op: "text", Path: "0.0", Text: "New title"},
		{Op: "split", Path: "0.1", Start: 3, End: 3},
		{Op: "style", Path: "0.1", Start: 0, End: 2, Style: "bold", On: true},
		{Op: "insert", Path: "0.0", Type: "checkListItem"},
		{Op: "check", Path: "0.1", On: true},
		{Op: "remove", Path: "0.1"},
		{Op: "stroke", Stroke: &Stroke{Tool: "pen", Color: "blue", Size: 4, Points: []float64{1, 2, .5, 3, 4, .6}}},
	} {
		if _, err := d.Apply(e); err != nil {
			t.Fatalf("%s: %v", e.Op, err)
		}
	}
	out := d.Body()
	for _, want := range []string{
		`"futureStroke":{"tilt":[1,2.50]}`, `"pageSetting":{"grid":true}`, `"zIndex":12`,
		`{"type":"mention","props":{"user":"usr_x"}}`, `"type":"kanbanBoard"`, `"tableContent"`,
		`"url":"attachment://att_00000000000000000000000001"`, `"previewWidth":420.0`, `1e-2`, `"\ud83d"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lost %s", want)
		}
	}
	if n := len(d.View().Strokes); n != 3 {
		t.Fatalf("%d strokes, want 3", n)
	}
}

func blocks(kids ...string) string {
	return `{"format":"kynotes.blocknote.v1","document":[` + strings.Join(kids, ",") + `]}`
}

func only(t *testing.T, d *Document, path string) *node {
	list, at, err := d.find(path)
	if err != nil {
		t.Fatal(err)
	}
	return list.kids[at]
}

func TestTextEditsKeepStylesAndLinks(t *testing.T) {
	src := `{"type":"paragraph","content":[{"type":"text","text":"Hello ","styles":{}},{"type":"text","text":"bold","styles":{"bold":true,"textColor":"red"}},{"type":"link","href":"https://a.example","rel":"x","content":[{"type":"text","text":"site","styles":{}}]}]}`
	for _, c := range []struct{ text, want string }{
		{"Hello, boldsite", `[{"type":"text","text":"Hello, ","styles":{}},{"type":"text","text":"bold","styles":{"bold":true,"textColor":"red"}},{"type":"link","href":"https://a.example","rel":"x","content":[{"type":"text","text":"site","styles":{}}]}]`},
		{"Hello bolderite", `[{"type":"text","text":"Hello ","styles":{}},{"type":"text","text":"bold","styles":{"bold":true,"textColor":"red"}},{"type":"link","href":"https://a.example","rel":"x","content":[{"type":"text","text":"erite","styles":{}}]}]`}, // typed over linked text
		{"Hello boldersite", `[{"type":"text","text":"Hello ","styles":{}},{"type":"text","text":"bolder","styles":{"bold":true,"textColor":"red"}},{"type":"link","href":"https://a.example","rel":"x","content":[{"type":"text","text":"site","styles":{}}]}]`},
		{"Hello boldsite!", `[{"type":"text","text":"Hello ","styles":{}},{"type":"text","text":"bold","styles":{"bold":true,"textColor":"red"}},{"type":"link","href":"https://a.example","rel":"x","content":[{"type":"text","text":"site","styles":{}}]},{"type":"text","text":"!","styles":{}}]`},
		{"Hello boldsuite", `[{"type":"text","text":"Hello ","styles":{}},{"type":"text","text":"bold","styles":{"bold":true,"textColor":"red"}},{"type":"link","href":"https://a.example","rel":"x","content":[{"type":"text","text":"suite","styles":{}}]}]`},
		{"", `[]`},
	} {
		d := Open(blocks(src))
		if _, err := d.Apply(Edit{Op: "text", Path: "0.0", Text: c.text}); err != nil {
			t.Fatal(err)
		}
		if got := only(t, d, "0.0").get("content").String(); got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.text, got, c.want)
		}
	}
}

func TestOpaqueInlineItemsCannotBeTypedOrLostByAccident(t *testing.T) {
	src := blocks(`{"type":"paragraph","content":[{"type":"text","text":"hi ","styles":{}},{"type":"mention","props":{"user":"u"}},{"type":"text","text":" bye","styles":{}}]}`)
	d := Open(src)
	b := d.View().Blocks[0]
	if b.Text != "hi \uFFFC bye" || b.Spans[0].Item != "mention" {
		t.Fatalf("%+v", b)
	}
	d.Apply(Edit{Op: "text", Path: "0.0", Text: "hi \uFFFC goodbye\uFFFC"})
	got := only(t, d, "0.0").get("content").String()
	if strings.Count(got, `{"type":"mention","props":{"user":"u"}}`) != 1 || !strings.Contains(got, `" goodbye"`) {
		t.Fatal(got)
	}
}

func TestStyleAndLinkRanges(t *testing.T) {
	d := Open(blocks(`{"type":"paragraph","content":"one two 😀 three"}`))
	step := func(e Edit) {
		t.Helper()
		e.Path = "0.0"
		if _, err := d.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	step(Edit{Op: "style", Start: 4, End: 10, Style: "italic", On: true})
	step(Edit{Op: "link", Start: 0, End: 7, Href: "https://b.example"})
	v := d.View().Blocks[0]
	want := []Span{{Start: 0, End: 4, Href: "https://b.example"}, {Start: 4, End: 7, Italic: true, Href: "https://b.example"}, {Start: 7, End: 10, Italic: true}}
	if v.Text != "one two 😀 three" || !slices.Equal(v.Spans, want) {
		t.Fatalf("%+v", v)
	}
	step(Edit{Op: "link", Start: 2, End: 5})
	if got := d.View().Blocks[0].Spans; got[0].End != 2 || got[0].Href == "" || got[2].Start != 5 || got[2].Href == "" {
		t.Fatalf("split link: %+v", got)
	}
	step(Edit{Op: "style", Start: 0, End: 16, Style: "italic"})
	step(Edit{Op: "link", Start: 0, End: 16})
	if got := only(t, d, "0.0").get("content").String(); got != `[{"type":"text","text":"one two 😀 three","styles":{}}]` {
		t.Fatal(got)
	}
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "https://", "https://a b"} {
		if _, err := d.Apply(Edit{Op: "link", Path: "0.0", End: 3, Href: bad}); err == nil {
			t.Errorf("accepted link %q", bad)
		}
	}
}

func outline(d *Document) string {
	var out []string
	for _, b := range d.View().Blocks {
		out = append(out, strings.Repeat(">", b.Depth)+b.Type[:1]+":"+b.Text)
	}
	return strings.Join(out, "|")
}

func TestStructureEdits(t *testing.T) {
	d := Open(blocks(
		`{"type":"heading","props":{"level":2},"content":"Head"}`,
		`{"type":"bulletListItem","content":"ab","children":[{"type":"bulletListItem","content":"kid"},{"type":"paragraph","content":"p2"}]}`,
		`{"type":"paragraph","content":"end"}`))
	for _, c := range []struct {
		e     Edit
		want  string
		focus Focus
	}{
		{Edit{Op: "split", Path: "0.0", Start: 2, End: 3}, "h:He|p:d|b:ab|>b:kid|>p:p2|p:end", Focus{"0.1", 0}},
		{Edit{Op: "merge", Path: "0.1"}, "h:Hed|b:ab|>b:kid|>p:p2|p:end", Focus{"0.0", 2}},
		{Edit{Op: "split", Path: "0.1", Start: 1, End: 1}, "h:Hed|b:a|b:b|>b:kid|>p:p2|p:end", Focus{"0.2", 0}},
		{Edit{Op: "outdent", Path: "0.2.0"}, "h:Hed|b:a|b:b|b:kid|>p:p2|p:end", Focus{"0.3", 0}},
		{Edit{Op: "indent", Path: "0.2"}, "h:Hed|b:a|>b:b|b:kid|>p:p2|p:end", Focus{"0.1.0", 0}},
		{Edit{Op: "merge", Path: "0.3"}, "h:Hed|b:a|>b:b|b:kid|>p:p2end", Focus{"0.2.0", 2}},
		{Edit{Op: "insert", Path: "0.0", Type: "divider"}, "h:Hed|d:|p:|b:a|>b:b|b:kid|>p:p2end", Focus{"0.2", 0}},
		{Edit{Op: "merge", Path: "0.2"}, "h:Hed|p:|b:a|>b:b|b:kid|>p:p2end", Focus{"0.1", 0}},
		{Edit{Op: "remove", Path: "0.1"}, "h:Hed|b:a|>b:b|b:kid|>p:p2end", Focus{"0.0", 0}},
		{Edit{Op: "down", Path: "0.0"}, "b:a|>b:b|h:Hed|b:kid|>p:p2end", Focus{"0.1", 0}},
		{Edit{Op: "append", Type: "quote"}, "b:a|>b:b|h:Hed|b:kid|>p:p2end|q:", Focus{"0.3", 0}},
	} {
		f, err := d.Apply(c.e)
		if err != nil {
			t.Fatalf("%+v: %v", c.e, err)
		}
		if got := outline(d); got != c.want || f != c.focus {
			t.Fatalf("%s %s:\n got %s %+v\nwant %s %+v", c.e.Op, c.e.Path, got, f, c.want, c.focus)
		}
	}
}

func TestEditsInPlaceLeaveTheCaretAlone(t *testing.T) {
	d := Open(blocks(`{"type":"checkListItem","content":"one"}`))
	for _, e := range []Edit{
		{Op: "text", Path: "0.0", Text: "two"},
		{Op: "style", Path: "0.0", End: 2, Style: "bold", On: true},
		{Op: "link", Path: "0.0", End: 2, Href: "https://krotri.com"},
		{Op: "check", Path: "0.0", On: true},
		{Op: "type", Path: "0.0", Type: "quote"},
	} {
		if f, err := d.Apply(e); err != nil || f != (Focus{}) {
			t.Fatal(e.Op, f, err)
		}
	}
}

func TestDrawingOnATextPageMatchesTheWebConversion(t *testing.T) {
	d := Open(`{"format":"kynotes.blocknote.v1","document":[{"type":"paragraph","content":"x"}],"extra":1}`)
	if _, err := d.Apply(Edit{Op: "stroke", Stroke: &Stroke{ID: "s1", Tool: "highlighter", Color: "yellow", Size: 20, Points: []float64{0, 0, 1, 10.123, -4, 2}}}); err != nil {
		t.Fatal(err)
	}
	want := `{"format":"kynotes.canvas.v1","extra":1,"boxes":[{"id":"legacy","x":0,"y":0,"width":640,"blocks":[{"type":"paragraph","content":"x"}]}],"strokes":[{"id":"s1","tool":"highlighter","color":"yellow","size":20,"points":[0,0,1,10.12,0,1]}]}`
	if d.Body() != want {
		t.Fatal(d.Body())
	}
	if _, err := d.Apply(Edit{Op: "erase", IDs: []string{"s1"}}); err != nil || len(d.View().Strokes) != 0 {
		t.Fatal(err)
	}
	if shared, text := ForShare(want); !text || strings.Contains(shared, `"s1"`) || !strings.Contains(shared, `"content":"x"`) {
		t.Fatal(shared)
	}
}

func TestDrawingWithoutTextGetsABoxBelowTheInk(t *testing.T) {
	d := Open(`{"format":"kynotes.canvas.v1","boxes":[],"strokes":[{"id":"a","tool":"pen","color":"ink","size":4,"points":[5,300,0.5]}]}`)
	f, err := d.Apply(Edit{Op: "append"})
	if err != nil || f.Path != "0.0" || d.View().Boxes[0].Y != 324 {
		t.Fatal(f, err, d.Body())
	}
	if _, text := ForShare(d.Body()); text {
		t.Fatal("a drawing alone has no shareable text")
	}
}

func TestLegacyFormats(t *testing.T) {
	good := `{"format":"kynotes.tiptap.v1","document":{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"T"}]},{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"i","marks":[{"type":"bold"}]}]}]}]}]}}`
	d := Open(good)
	if d.ReadOnly() != "" || outline(d) != "h:T|b:i" || d.Body() != good {
		t.Fatal(outline(d), d.ReadOnly())
	}
	if _, err := d.Apply(Edit{Op: "text", Path: "0.0", Text: "T2"}); err != nil || Open(d.Body()).root.get("format").text() != FormatBlockNote {
		t.Fatal(err)
	}
	lossy := Open(`{"type":"doc","content":[{"type":"image","attrs":{"src":"x"}},{"type":"paragraph","content":[{"type":"text","text":"p"}]}]}`)
	if _, err := lossy.Apply(Edit{Op: "text", Path: "0.0", Text: "gone"}); err != ErrReadOnly || lossy.PlainText() != "p" {
		t.Fatal(err)
	}
}

func FuzzOpenAndEdit(f *testing.F) {
	f.Add(webPage(f), "0.1", "typed", 2)
	f.Add(blocks(`{"type":"paragraph","content":[{"type":"link","content":[null,1,"x"]}],"children":[{}]}`), "0.0.0", "a", 1)
	f.Add(`{"format":"kynotes.canvas.v1","boxes":[{"blocks":null},3]}`, "0.0", "", 0)
	f.Fuzz(func(t *testing.T, body, path, text string, at int) {
		d := Open(body)
		if d.Body() != body {
			t.Fatal("unedited body changed")
		}
		for _, op := range []string{"text", "split", "merge", "indent", "outdent", "type", "style", "link", "append", "remove"} {
			before := d.Body()
			if _, err := d.Apply(Edit{Op: op, Path: path, Text: text, Start: at, End: at + 1, Type: "bulletListItem", Style: "bold", On: true, Href: "https://x.example"}); err != nil && d.Body() != before {
				t.Fatalf("%s failed but changed the page", op)
			}
			if !json.Valid([]byte(d.Body())) && d.dirty {
				t.Fatalf("%s wrote invalid JSON", op)
			}
			d.View()
		}
	})
}
