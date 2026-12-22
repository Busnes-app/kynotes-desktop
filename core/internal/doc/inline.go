package doc

import "slices"

// placeholder stands for an inline item this app cannot edit (a mention, say): one character that
// can be deleted or moved past but never typed.
const placeholder = 0xFFFC

// leaf is one run of a block's inline content: a text item, or an opaque item.
type leaf struct {
	item   *node // the {"type":"text"} object, or the opaque item itself
	link   *node // the enclosing link, or nil
	units  []uint16
	opaque bool
}

func leaves(content *node) []leaf {
	var out []leaf
	var walk func(n, link *node)
	walk = func(n, link *node) {
		switch {
		case n.is('s'):
			if u := n.units(); len(u) > 0 {
				out = append(out, leaf{item: textItem(u), link: link, units: u})
			}
		case n.is('a'):
			for _, kid := range n.kids {
				walk(kid, link)
			}
		case n.is('o') && n.get("type").text() == "text" && n.get("text").is('s'):
			out = append(out, leaf{item: n, link: link, units: n.get("text").units()})
		case n.is('o') && n.get("type").text() == "link" && link == nil && n.get("content") != nil:
			walk(n.get("content"), n)
		default:
			out = append(out, leaf{item: n, link: link, units: []uint16{placeholder}, opaque: true})
		}
	}
	if content != nil && !(content.is('v') && content.raw == "null") {
		walk(content, nil)
	}
	return out
}

func textItem(u []uint16) *node {
	return object("type", "text", "text", u, "styles", object())
}

// content rebuilds a block's inline content from its leaves. Neighbouring leaves of one link stay
// in that link; when a link was split, its second part is a copy.
func content(ls []leaf) *node {
	out := &node{kind: 'a'}
	used := map[*node]bool{}
	var open *node // the source link of the last item written
	var into *node
	for _, l := range ls {
		if len(l.units) == 0 {
			continue
		}
		item := l.item
		if !l.opaque && !slices.Equal(item.get("text").units(), l.units) {
			item.set("text", value(l.units))
		}
		if l.link == nil {
			open = nil
			out.kids = append(out.kids, item)
			continue
		}
		if l.link != open {
			open = l.link
			target := l.link
			if used[target] {
				target = target.clone()
			}
			used[l.link] = true
			into = &node{kind: 'a'}
			target.set("content", into)
			into = target.get("content")
			out.kids = append(out.kids, target)
		}
		into.kids = append(into.kids, item)
	}
	return out
}

func plain(ls []leaf) []uint16 {
	var out []uint16
	for _, l := range ls {
		out = append(out, l.units...)
	}
	return out
}

// splitAt cuts the leaves so that a boundary falls at offset, and returns the index of the leaf
// that starts there.
func splitAt(ls []leaf, offset int) ([]leaf, int) {
	at := 0
	for i, l := range ls {
		if offset <= at {
			return ls, i
		}
		if offset < at+len(l.units) {
			tail := l
			tail.item = l.item.clone()
			cut := offset - at
			ls = slices.Clone(ls)
			ls[i].units, tail.units = l.units[:cut:cut], l.units[cut:]
			return slices.Insert(ls, i+1, tail), i + 1
		}
		at += len(l.units)
	}
	return ls, len(ls)
}

// retext applies a plain-text edit by its common prefix and suffix, leaving every other run's
// styles, link and unknown fields alone.
func retext(ls []leaf, next []uint16) []leaf {
	old := plain(ls)
	prefix := 0
	for prefix < len(old) && prefix < len(next) && old[prefix] == next[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(old)-prefix && suffix < len(next)-prefix && old[len(old)-1-suffix] == next[len(next)-1-suffix] {
		suffix++
	}
	added := slices.DeleteFunc(slices.Clone(next[prefix:len(next)-suffix]), func(u uint16) bool { return u == placeholder })
	ls, from := splitAt(ls, prefix)
	ls, to := splitAt(ls, len(old)-suffix)
	replaced := ls[from:to]
	var fresh []leaf
	if len(added) > 0 {
		// Typed text takes the style of what it replaces, else of the run before it, else after.
		// It joins a link only when it lands inside one.
		var like *leaf
		switch {
		case len(replaced) > 0 && !replaced[0].opaque:
			like = &replaced[0]
		case from > 0 && !ls[from-1].opaque:
			like = &ls[from-1]
		case from == 0 && to < len(ls) && !ls[to].opaque:
			like = &ls[to]
		}
		l := leaf{item: textItem(added), units: added}
		if like != nil {
			l.item, l.link = like.item.clone(), like.link
			inside := from > 0 && to < len(ls) && ls[from-1].link == like.link && ls[to].link == like.link
			if l.link != nil && !inside && len(replaced) == 0 {
				l.item, l.link = textItem(added), nil
			}
		}
		fresh = []leaf{l}
	}
	return join(slices.Concat(ls[:from], fresh, ls[to:]))
}

// join merges neighbouring text runs that differ only in their text.
func join(ls []leaf) []leaf {
	var out []leaf
	for _, l := range ls {
		if len(l.units) == 0 {
			continue
		}
		if n := len(out); n > 0 && !l.opaque && !out[n-1].opaque && out[n-1].link == l.link && sameButText(out[n-1].item, l.item) {
			out[n-1].units = slices.Concat(out[n-1].units, l.units)
			continue
		}
		out = append(out, l)
	}
	return out
}

func sameButText(a, b *node) bool {
	x, y := a.clone(), b.clone()
	x.set("text", value(""))
	y.set("text", value(""))
	return x.String() == y.String()
}

var toggles = []string{"bold", "italic", "underline", "strike", "code"}

// restyle sets or clears one style over [from, to).
func restyle(ls []leaf, from, to int, style string, on bool) []leaf {
	ls, i := splitAt(ls, from)
	ls, j := splitAt(ls, to)
	for ; i < j; i++ {
		if ls[i].opaque {
			continue
		}
		item := ls[i].item
		if !item.get("styles").is('o') {
			item.set("styles", object())
		}
		if on {
			item.get("styles").set(style, value(true))
		} else {
			item.get("styles").del(style)
		}
	}
	return join(ls)
}

// relink points [from, to) at href, or removes its links when href is empty.
func relink(ls []leaf, from, to int, href string) []leaf {
	ls, i := splitAt(ls, from)
	ls, j := splitAt(ls, to)
	var link *node
	if href != "" {
		link = object("type", "link", "href", href, "content", []*node{})
	}
	for ; i < j; i++ {
		ls[i].link = link
	}
	return join(ls)
}
