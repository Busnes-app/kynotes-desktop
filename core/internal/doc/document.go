package doc

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Page body formats (KyNotes-server web/src/document.ts).
const (
	FormatBlockNote = "kynotes.blocknote.v1"
	FormatCanvas    = "kynotes.canvas.v1"
	formatTiptap    = "kynotes.tiptap.v1"

	maxCoord        = 100_000
	maxBoxes        = 500
	maxStrokes      = 5_000
	maxStrokePoints = 10_000
	defaultWidth    = 640
	// MaxBytes keeps a page under the server's 10 MiB ciphertext limit (web/src/canvas.ts).
	MaxBytes = 9 * 1024 * 1024
)

var (
	ErrReadOnly = errors.New("this page can be read here but not edited")
	ErrNoBlock  = errors.New("that part of the page is no longer there")
	ErrTooBig   = errors.New("this page is full")
	itemID      = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

// Document is an open page body.
type Document struct {
	original string
	root     *node
	canvas   bool
	dirty    bool
	readOnly string
}

// Empty is the body of a new page.
func Empty() string {
	return object("format", FormatBlockNote, "document", []*node{newBlock("paragraph", nil)}).String()
}

// Open reads any stored body. It never fails: a body it cannot edit safely opens read-only, and
// Body returns it unchanged.
func Open(body string) *Document {
	d := &Document{original: body}
	fromText := func() *Document {
		d.root = object("format", FormatBlockNote, "document", []*node{newBlock("paragraph", utf16.Encode([]rune(body)))})
		return d
	}
	if strings.TrimSpace(body) == "" {
		return fromText()
	}
	n, err := parse(body)
	if err != nil {
		fromText()
		if c := strings.TrimSpace(body)[0]; c == '{' || c == '[' {
			d.readOnly = "This page's content is damaged or too deeply nested to edit here."
		}
		return d
	}
	switch format := n.get("format").text(); {
	case format == FormatCanvas:
		d.root, d.canvas = n, true
		if b := n.get("boxes"); b != nil && !b.is('a') {
			d.readOnly = "This page's layout is damaged."
		}
	case format == FormatBlockNote && n.get("document").is('a'):
		d.root = n
	case format == formatTiptap || n.get("type").text() == "doc":
		tip := n
		if format == formatTiptap {
			tip = n.get("document")
		}
		blocks, lossless := tiptapBlocks(tip.get("content"))
		if len(blocks) == 0 {
			blocks = []*node{newBlock("paragraph", nil)}
		}
		d.root = object("format", FormatBlockNote, "document", blocks)
		if !lossless {
			d.readOnly = "This page uses an older format. Open it once in the web app to convert it."
		}
	case format != "":
		fromText()
		d.readOnly = "This page was made by a newer version. Update the app to open it."
	default:
		fromText()
	}
	return d
}

// Body returns the page body to store: the original bytes until something was edited.
func (d *Document) Body() string {
	if !d.dirty {
		return d.original
	}
	return d.root.String()
}

func (d *Document) ReadOnly() string { return d.readOnly }
func (d *Document) Canvas() bool     { return d.canvas }

// box is a list of blocks: the document itself, or one canvas text box.
type box struct {
	index         int
	list          *node // array of blocks
	id            string
	x, y, w       float64
	hiddenNoArray bool
}

// boxes are in reading order: top to bottom, then left to right.
func (d *Document) boxes() []box {
	if !d.canvas {
		return []box{{list: d.root.get("document"), w: defaultWidth}}
	}
	var out []box
	all := d.root.get("boxes")
	if !all.is('a') {
		return nil
	}
	for i, b := range all.kids {
		if i >= maxBoxes || !b.is('o') {
			continue
		}
		out = append(out, box{index: i, list: b.get("blocks"), id: b.get("id").text(), hiddenNoArray: !b.get("blocks").is('a'),
			x: clamp(b.get("x"), 0, maxCoord, 0), y: clamp(b.get("y"), 0, maxCoord, 0), w: clamp(b.get("width"), 160, 2000, defaultWidth)})
	}
	slices.SortStableFunc(out, func(a, b box) int {
		if a.y != b.y {
			return cmp(a.y, b.y)
		}
		return cmp(a.x, b.x)
	})
	return out
}

func cmp(a, b float64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func clamp(n *node, low, high, fallback float64) float64 {
	if v, ok := n.num(); ok {
		return min(high, max(low, v))
	}
	return fallback
}

// Span is a styled run of a block's text, in UTF-16 units.
type Span struct {
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Under  bool   `json:"underline,omitempty"`
	Strike bool   `json:"strike,omitempty"`
	Code   bool   `json:"code,omitempty"`
	Href   string `json:"href,omitempty"`
	Item   string `json:"item,omitempty"` // an inline item shown as one placeholder character
}

// Block is one block as the editor shows it.
type Block struct {
	Path     string `json:"path"`
	Depth    int    `json:"depth"`
	Box      int    `json:"box"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	Spans    []Span `json:"spans"`
	Editable bool   `json:"editable"`
	Level    int    `json:"level,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Ordinal  int    `json:"ordinal,omitempty"`
	Language string `json:"language,omitempty"`
	URL      string `json:"url,omitempty"`
	Name     string `json:"name,omitempty"`
}

// Box is a canvas text box's place on the page.
type Box struct {
	Box   int     `json:"box"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Width float64 `json:"width"`
}

// View is everything the editor draws.
type View struct {
	Canvas   bool     `json:"canvas"`
	ReadOnly string   `json:"readOnly"`
	Boxes    []Box    `json:"boxes"`
	Blocks   []Block  `json:"blocks"`
	Strokes  []Stroke `json:"strokes"`
}

var textTypes = []string{"paragraph", "heading", "bulletListItem", "numberedListItem", "checkListItem", "toggleListItem", "quote", "codeBlock"}

func (d *Document) View() View {
	v := View{Canvas: d.canvas, ReadOnly: d.readOnly, Boxes: []Box{}, Blocks: []Block{}, Strokes: d.strokes()}
	for _, b := range d.boxes() {
		v.Boxes = append(v.Boxes, Box{b.index, b.x, b.y, b.w})
		if b.list.is('a') {
			d.view(&v.Blocks, b.list, strconv.Itoa(b.index), b.index, 0)
		}
	}
	return v
}

func (d *Document) view(out *[]Block, list *node, prefix string, box, depth int) {
	ordinal := 0
	for i, b := range list.kids {
		if !b.is('o') {
			ordinal = 0
			continue
		}
		path := prefix + "." + strconv.Itoa(i)
		blk := d.block(b, path, box, depth)
		if blk.Type == "numberedListItem" {
			ordinal++
			if start, ok := b.get("props").get("start").num(); ok && ordinal == 1 {
				ordinal = int(start)
			}
			blk.Ordinal = ordinal
		} else {
			ordinal = 0
		}
		*out = append(*out, blk)
		if kids := b.get("children"); kids.is('a') {
			d.view(out, kids, path, box, depth+1)
		}
	}
}

func typeOf(b *node) string {
	if t := b.get("type").text(); t != "" {
		return t
	}
	return "paragraph"
}

// editable reports whether a block's text can be edited in place: a known text block whose content
// is absent, text, or a list of inline items.
func editable(b *node) bool {
	c := b.get("content")
	return slices.Contains(textTypes, typeOf(b)) && (c == nil || c.is('s') || c.is('a') || c.raw == "null")
}

func (d *Document) block(b *node, path string, box, depth int) Block {
	props := b.get("props")
	out := Block{Path: path, Depth: depth, Box: box, Type: typeOf(b), Spans: []Span{}, Editable: editable(b) && d.readOnly == "",
		Checked: props.get("checked").yes(), Language: props.get("language").text(), Name: props.get("name").text()}
	if out.Type == "heading" {
		out.Level = 1
		if l, ok := props.get("level").num(); ok && l >= 1 && l <= 6 {
			out.Level = int(l)
		}
	}
	if u := props.get("url").text(); strings.HasPrefix(u, "attachment://") {
		out.URL = u
	}
	if !editable(b) {
		out.Text = strings.TrimSpace(looseText(b.get("content")))
		return out
	}
	ls := leaves(b.get("content"))
	var units []uint16
	for _, l := range ls {
		s := Span{Start: len(units), End: len(units) + len(l.units), Href: l.link.get("href").text()}
		units = append(units, l.units...)
		if l.opaque {
			if s.Item = l.item.get("type").text(); s.Item == "" {
				s.Item = "item"
			}
		} else {
			st := l.item.get("styles")
			s.Bold, s.Italic, s.Under = st.get("bold").yes(), st.get("italic").yes(), st.get("underline").yes()
			s.Strike, s.Code = st.get("strike").yes(), st.get("code").yes()
		}
		if s != (Span{Start: s.Start, End: s.End}) {
			out.Spans = append(out.Spans, s)
		}
	}
	out.Text = string(utf16.Decode(units))
	return out
}

// looseText collects text from content of any shape: a table's rows become lines.
func looseText(n *node) string {
	switch {
	case n.is('s'):
		return n.text()
	case n.is('a'):
		var b strings.Builder
		for _, kid := range n.kids {
			b.WriteString(looseText(kid))
		}
		return b.String()
	case n.is('o'):
		if t := n.get("text"); t.is('s') {
			return t.text()
		}
		if rows := n.get("rows"); rows.is('a') {
			var lines []string
			for _, row := range rows.kids {
				var cells []string
				if c := row.get("cells"); c.is('a') {
					for _, cell := range c.kids {
						cells = append(cells, looseText(cell))
					}
				}
				lines = append(lines, strings.Join(cells, " | "))
			}
			return strings.Join(lines, "\n")
		}
		return looseText(n.get("content"))
	}
	return ""
}

// PlainText is the page's text for search and previews.
func (d *Document) PlainText() string {
	var lines []string
	for _, b := range d.View().Blocks {
		if t := strings.ReplaceAll(b.Text, string(rune(placeholder)), ""); t != "" {
			lines = append(lines, t)
		} else if b.Name != "" {
			lines = append(lines, "["+b.Name+"]")
		}
	}
	return strings.Join(lines, "\n")
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func newBlock(kind string, text []uint16) *node {
	return object("id", newID(), "type", kind, "props", object(), "content", text, "children", []*node{})
}

// find resolves a path to a block, the list that holds it and its index there.
func (d *Document) find(path string) (list *node, at int, err error) {
	parts := strings.Split(path, ".")
	idx := make([]int, len(parts))
	for i, p := range parts {
		if idx[i], err = strconv.Atoi(p); err != nil || idx[i] < 0 {
			return nil, 0, ErrNoBlock
		}
	}
	if len(idx) < 2 {
		return nil, 0, ErrNoBlock
	}
	if d.canvas {
		all := d.root.get("boxes")
		if !all.is('a') || idx[0] >= len(all.kids) {
			return nil, 0, ErrNoBlock
		}
		list = all.kids[idx[0]].get("blocks")
	} else if idx[0] == 0 {
		list = d.root.get("document")
	}
	for i, k := range idx[1:] {
		if !list.is('a') || k >= len(list.kids) || !list.kids[k].is('o') {
			return nil, 0, ErrNoBlock
		}
		if i == len(idx)-2 {
			return list, k, nil
		}
		list = list.kids[k].get("children")
	}
	return nil, 0, ErrNoBlock
}

func sibling(path string, delta int) string {
	cut := strings.LastIndexByte(path, '.')
	at, _ := strconv.Atoi(path[cut+1:])
	return path[:cut+1] + strconv.Itoa(at+delta)
}

func parent(path string) string { return path[:strings.LastIndexByte(path, '.')] }

// Focus is where the caret goes after an edit that moves blocks. An empty Path leaves it alone:
// the window is ahead of the core while someone types.
type Focus struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
}

// Edit is one change from the editor.
type Edit struct {
	Op     string   `json:"op"`
	Path   string   `json:"path"`
	Text   string   `json:"text"`
	Start  int      `json:"start"`
	End    int      `json:"end"`
	Type   string   `json:"type"`
	Level  int      `json:"level"`
	Style  string   `json:"style"`
	Href   string   `json:"href"`
	On     bool     `json:"on"`
	Stroke *Stroke  `json:"stroke"`
	IDs    []string `json:"ids"`
}

// Apply makes one edit. On an error nothing changed.
func (d *Document) Apply(e Edit) (Focus, error) {
	if d.readOnly != "" {
		return Focus{}, ErrReadOnly
	}
	before, canvas, dirty := d.root.clone(), d.canvas, d.dirty
	f, err := d.apply(e)
	if err == nil && len(d.root.String()) > MaxBytes {
		err = ErrTooBig
	}
	if err != nil {
		d.root, d.canvas, d.dirty = before, canvas, dirty
		return Focus{}, err
	}
	d.dirty = true
	return f, nil
}

func (d *Document) apply(e Edit) (Focus, error) {
	switch e.Op {
	case "stroke":
		return Focus{}, d.addStroke(e.Stroke)
	case "erase":
		return Focus{}, d.erase(e.IDs)
	case "image": // an attached picture, after a block or at the end
		return d.image(e)
	case "append": // a new block at the end of the page
		return d.appendBlock(e.Type)
	}
	list, at, err := d.find(e.Path)
	if err != nil {
		return Focus{}, err
	}
	b := list.kids[at]
	here := Focus{Path: e.Path, Offset: e.End}
	switch e.Op {
	case "text", "style", "link", "split":
		if !editable(b) {
			return Focus{}, ErrNoBlock
		}
	}
	size := func() int { return len(plain(leaves(b.get("content")))) }
	if e.Op == "style" || e.Op == "link" || e.Op == "split" {
		if e.Start < 0 || e.End < e.Start || e.End > size() {
			return Focus{}, ErrNoBlock
		}
	}
	switch e.Op {
	case "text":
		d.setLeaves(b, retext(leaves(b.get("content")), utf16.Encode([]rune(e.Text))))
	case "style":
		if !slices.Contains(toggles, e.Style) || typeOf(b) == "codeBlock" {
			return Focus{}, errors.New("that style does not apply here")
		}
		d.setLeaves(b, restyle(leaves(b.get("content")), e.Start, e.End, e.Style, e.On))
	case "link":
		if e.Href != "" && !safeHref(e.Href) {
			return Focus{}, errors.New("links must start with https://, http:// or mailto:")
		}
		if typeOf(b) == "codeBlock" {
			return Focus{}, errors.New("code blocks cannot hold links")
		}
		d.setLeaves(b, relink(leaves(b.get("content")), e.Start, e.End, e.Href))
	case "type":
		if !editable(b) || !slices.Contains(textTypes, e.Type) {
			return Focus{}, errors.New("this block cannot change type here")
		}
		d.setType(b, e.Type, e.Level)
	case "check":
		if typeOf(b) != "checkListItem" {
			return Focus{}, ErrNoBlock
		}
		propsOf(b).set("checked", value(e.On))
	case "split":
		return d.split(list, at, e), nil
	case "merge":
		return d.merge(list, at, e.Path)
	case "insert":
		kind := e.Type
		if kind != "divider" && !slices.Contains(textTypes, kind) {
			return Focus{}, errors.New("unknown block type")
		}
		if kind == "divider" {
			rule := object("id", newID(), "type", "divider", "props", object(), "children", []*node{})
			list.insert(at+1, rule, newBlock("paragraph", nil))
			return Focus{Path: sibling(e.Path, 2)}, nil
		}
		fresh := newBlock(kind, nil)
		d.setType(fresh, kind, e.Level)
		list.insert(at+1, fresh)
		return Focus{Path: sibling(e.Path, 1)}, nil
	case "remove":
		list.removeAt(at)
		if len(list.kids) == 0 && strings.Count(e.Path, ".") == 1 {
			list.insert(0, newBlock("paragraph", nil))
		}
		if at > 0 {
			return Focus{Path: sibling(e.Path, -1)}, nil
		}
		if len(list.kids) > 0 {
			return Focus{Path: e.Path}, nil
		}
		return Focus{Path: parent(e.Path)}, nil
	case "up", "down":
		to := at + 1
		if e.Op == "up" {
			to = at - 1
		}
		if to < 0 || to >= len(list.kids) {
			return here, nil
		}
		list.kids[at], list.kids[to] = list.kids[to], list.kids[at]
		return Focus{Path: sibling(e.Path, to-at), Offset: e.End}, nil
	case "indent":
		if at == 0 || !list.kids[at-1].is('o') {
			return here, nil
		}
		into := childrenOf(list.kids[at-1])
		list.removeAt(at)
		into.kids = append(into.kids, b)
		return Focus{Path: sibling(e.Path, -1) + "." + strconv.Itoa(len(into.kids)-1), Offset: e.End}, nil
	case "outdent":
		up := parent(e.Path)
		if strings.Count(up, ".") == 0 {
			return here, nil
		}
		outer, outerAt, err := d.find(up)
		if err != nil {
			return Focus{}, err
		}
		// Later siblings stay below this block, as its children.
		if rest := slices.Clone(list.kids[at+1:]); len(rest) > 0 {
			into := childrenOf(b)
			into.kids = append(into.kids, rest...)
		}
		list.kids = list.kids[:at:at]
		outer.insert(outerAt+1, b)
		return Focus{Path: sibling(up, 1), Offset: e.End}, nil
	default:
		return Focus{}, errors.New("unknown edit")
	}
	return Focus{}, nil
}

func safeHref(s string) bool {
	for _, p := range []string{"https://", "http://", "mailto:"} {
		if len(s) > len(p) && strings.EqualFold(s[:len(p)], p) {
			return !strings.ContainsAny(s, " \t\r\n\"<>")
		}
	}
	return false
}

func propsOf(b *node) *node {
	if !b.get("props").is('o') {
		b.set("props", object())
	}
	return b.get("props")
}

func childrenOf(b *node) *node {
	if !b.get("children").is('a') {
		b.set("children", value([]*node{}))
	}
	return b.get("children")
}

func (d *Document) setLeaves(b *node, ls []leaf) {
	if typeOf(b) == "codeBlock" && !slices.ContainsFunc(ls, func(l leaf) bool { return l.opaque }) {
		b.set("content", value(plain(ls)))
		return
	}
	b.set("content", content(ls))
}

// setType changes a block's type and drops only the props that belonged to the old one.
func (d *Document) setType(b *node, kind string, level int) {
	props := propsOf(b)
	switch old := typeOf(b); old {
	case kind:
	case "heading":
		props.del("level")
		props.del("isToggleable")
	case "checkListItem":
		props.del("checked")
	case "codeBlock":
		props.del("language")
	case "numberedListItem":
		props.del("start")
	}
	b.set("type", value(kind))
	switch kind {
	case "heading":
		props.set("level", value(min(6, max(1, level))))
	case "checkListItem":
		if props.get("checked") == nil {
			props.set("checked", value(false))
		}
	case "codeBlock":
		// Code holds plain text only; colours and alignment do not apply to it.
		for _, k := range []string{"textColor", "backgroundColor", "textAlignment"} {
			props.del(k)
		}
		d.setLeaves(b, leaves(b.get("content")))
	}
}

// split is Enter: the text after the caret moves to a new block that also takes the children.
func (d *Document) split(list *node, at int, e Edit) Focus {
	b := list.kids[at]
	ls, i := splitAt(leaves(b.get("content")), e.Start)
	_, j := splitAt(ls, e.End)
	ls, j = splitAt(ls, e.End)
	kind := typeOf(b)
	if kind == "heading" || kind == "quote" {
		kind = "paragraph"
	}
	next := newBlock(kind, nil)
	if kind == "checkListItem" {
		propsOf(next).set("checked", value(false))
	}
	tail := slices.Clone(ls[j:])
	d.setLeaves(b, ls[:i:i])
	d.setLeaves(next, join(tail))
	if kids := b.get("children"); kids.is('a') && len(kids.kids) > 0 {
		childrenOf(next).kids = kids.kids
		b.set("children", value([]*node{}))
	}
	list.insert(at+1, next)
	return Focus{Path: sibling(e.Path, 1)}
}

// merge is Backspace at the start of a block: a styled block becomes a paragraph, a nested one
// moves out, and a plain one joins the text above it.
func (d *Document) merge(list *node, at int, path string) (Focus, error) {
	b := list.kids[at]
	if !editable(b) {
		return Focus{Path: path}, nil
	}
	if typeOf(b) != "paragraph" {
		d.setType(b, "paragraph", 0)
		return Focus{Path: path}, nil
	}
	if at == 0 {
		if strings.Count(path, ".") > 1 {
			return d.apply(Edit{Op: "outdent", Path: path})
		}
		return Focus{Path: path}, nil
	}
	prev, prevPath := list.kids[at-1], sibling(path, -1)
	for kids := prev.get("children"); kids.is('a') && len(kids.kids) > 0; kids = prev.get("children") {
		prevPath += "." + strconv.Itoa(len(kids.kids)-1)
		prev = kids.kids[len(kids.kids)-1]
	}
	if typeOf(prev) == "divider" {
		list.removeAt(at - 1)
		return Focus{Path: sibling(path, -1)}, nil
	}
	if !editable(prev) {
		return Focus{Path: path}, nil
	}
	head := leaves(prev.get("content"))
	offset := len(plain(head))
	d.setLeaves(prev, join(append(head, leaves(b.get("content"))...)))
	var orphans []*node
	if kids := b.get("children"); kids.is('a') {
		orphans = kids.kids
	}
	list.removeAt(at)
	list.insert(at, orphans...)
	return Focus{Path: prevPath, Offset: offset}, nil
}

// appendBlock adds a block after everything else, making a text box when a drawing has none.
func (d *Document) appendBlock(kind string) (Focus, error) {
	if kind == "" {
		kind = "paragraph"
	}
	if !slices.Contains(textTypes, kind) {
		return Focus{}, errors.New("unknown block type")
	}
	fresh := newBlock(kind, nil)
	d.setType(fresh, kind, 2)
	boxes := d.boxes()
	for i := len(boxes) - 1; i >= 0; i-- {
		if b := boxes[i]; b.list.is('a') {
			b.list.insert(len(b.list.kids), fresh)
			return Focus{Path: fmt.Sprintf("%d.%d", b.index, len(b.list.kids)-1)}, nil
		}
	}
	all := d.root.get("boxes")
	if all == nil {
		d.root.set("boxes", value([]*node{}))
		all = d.root.get("boxes")
	}
	if len(all.kids) >= maxBoxes {
		return Focus{}, ErrTooBig
	}
	bottom := 0.0
	for _, s := range d.strokes() {
		for i := 1; i < len(s.Points); i += 3 {
			bottom = max(bottom, s.Points[i]+24)
		}
	}
	all.kids = append(all.kids, object("id", newID(), "x", 0, "y", min(maxCoord, float64(int(bottom))), "width", defaultWidth, "blocks", []*node{fresh}))
	return Focus{Path: fmt.Sprintf("%d.0", len(all.kids)-1)}, nil
}

var attachmentURL = regexp.MustCompile(`^attachment://att_[0-9a-z]{26}$`)

// image adds a block that shows one of the page's attachments, as the web editor stores it.
func (d *Document) image(e Edit) (Focus, error) {
	if !attachmentURL.MatchString(e.Href) {
		return Focus{}, errors.New("invalid picture")
	}
	pic := object("id", newID(), "type", "image", "props", object("name", e.Text, "url", e.Href, "caption", "", "showPreview", true), "children", []*node{})
	if e.Path != "" {
		list, at, err := d.find(e.Path)
		if err != nil {
			return Focus{}, err
		}
		list.insert(at+1, pic)
		return Focus{Path: sibling(e.Path, 1)}, nil
	}
	f, err := d.appendBlock("paragraph")
	if err != nil {
		return Focus{}, err
	}
	list, at, err := d.find(f.Path)
	if err != nil {
		return Focus{}, err
	}
	list.insert(at, pic)
	return Focus{Path: sibling(f.Path, 1)}, nil
}
