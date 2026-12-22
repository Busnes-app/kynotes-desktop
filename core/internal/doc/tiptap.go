package doc

import "slices"

// tiptapBlocks converts the oldest page format as web/src/document.ts legacyBlocks does. lossless
// is false when the source holds anything the conversion would drop.
func tiptapBlocks(contentNode *node) (blocks []*node, lossless bool) {
	lossless = true
	only := func(n *node, allowed ...string) {
		if n == nil {
			return
		}
		for i := range n.keys {
			if k := n.keys[i]; n.kids[i].raw != "null" && !slices.Contains(allowed, k[1:len(k)-1]) {
				lossless = false
			}
		}
	}
	var inline func(n *node) []*node
	inline = func(list *node) []*node {
		out := []*node{}
		if list == nil {
			return out
		}
		for _, n := range list.kids {
			only(n, "type", "text", "marks", "content")
			switch n.get("type").text() {
			case "hardBreak":
				out = append(out, textItem([]uint16{'\n'}))
				continue
			case "text":
			default:
				lossless = false
				out = append(out, inline(n.get("content"))...)
				continue
			}
			item, href := textItem(n.get("text").units()), ""
			if marks := n.get("marks"); marks.is('a') {
				for _, m := range marks.kids {
					kind := m.get("type").text()
					switch {
					case slices.Contains(toggles, kind):
						only(m.get("attrs"))
						item.get("styles").set(kind, value(true))
					case kind == "link":
						only(m.get("attrs"), "href")
						href = m.get("attrs").get("href").text()
					default:
						lossless = false
					}
				}
			}
			if href != "" {
				item = object("type", "link", "href", href, "content", []*node{item})
			}
			out = append(out, item)
		}
		return out
	}
	var walk func(list *node) []*node
	items := func(list *node, kind string) []*node {
		var out []*node
		if list == nil {
			return nil
		}
		for _, n := range list.kids {
			if n.get("type").text() != "listItem" {
				lossless = false
				continue
			}
			only(n.get("attrs"))
			inner := walk(n.get("content"))
			first := newBlock("paragraph", nil)
			if len(inner) > 0 {
				first, inner = inner[0], inner[1:]
				if typeOf(first) != "paragraph" {
					lossless = false
				}
			}
			first.set("type", value(kind))
			first.set("children", value(slices.Clone(inner)))
			out = append(out, first)
		}
		return out
	}
	walk = func(list *node) []*node {
		var out []*node
		if list == nil {
			return nil
		}
		for _, n := range list.kids {
			only(n, "type", "attrs", "content")
			attrs, body := n.get("attrs"), n.get("content")
			block := func(kind string) *node {
				b := newBlock(kind, nil)
				b.set("content", value(inline(body)))
				return b
			}
			switch n.get("type").text() {
			case "paragraph":
				only(attrs)
				out = append(out, block("paragraph"))
			case "heading":
				only(attrs, "level")
				b := block("heading")
				propsOf(b).set("level", value(int(clamp(attrs.get("level"), 1, 6, 1))))
				out = append(out, b)
			case "bulletList":
				only(attrs)
				out = append(out, items(body, "bulletListItem")...)
			case "orderedList":
				only(attrs)
				out = append(out, items(body, "numberedListItem")...)
			case "blockquote":
				only(attrs)
				b := newBlock("quote", nil)
				b.set("children", value(walk(body)))
				out = append(out, b)
			case "codeBlock":
				only(attrs, "language")
				b := newBlock("codeBlock", plain(leaves(value(inline(body)))))
				propsOf(b).set("language", value(attrs.get("language").text()))
				out = append(out, b)
			case "horizontalRule":
				only(attrs)
				out = append(out, object("id", newID(), "type", "divider", "props", object(), "children", []*node{}))
			default:
				lossless = false
				if body != nil {
					out = append(out, walk(body)...)
				}
			}
		}
		return out
	}
	return walk(contentNode), lossless
}
