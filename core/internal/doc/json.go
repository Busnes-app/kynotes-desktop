// Package doc edits a page body without losing anything it does not understand.
//
// A body is parsed into an ordered JSON tree whose scalars and keys keep their exact source
// bytes. An edit changes only the nodes it touches, so blocks, props and inline items this app
// cannot show (and whatever a later web editor adds) are written back as they were read.
package doc

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// maxDepth bounds recursion over a body another member's client wrote. BlockNote nests about
// three JSON levels per block level, so this is far past any page a person indents.
const maxDepth = 400

var errJSON = errors.New("doc: invalid or too deeply nested JSON")

// node is one JSON value. Scalars keep their source text in raw; objects keep key order and any
// duplicate keys.
type node struct {
	kind byte // 'o' object, 'a' array, 's' string, 'v' number, true, false or null
	raw  string
	keys []string // quoted source text, one per kids entry in an object
	kids []*node
}

func parse(src string) (*node, error) {
	if !json.Valid([]byte(src)) || !utf8.ValidString(src) {
		return nil, errJSON
	}
	p := parser{src: src}
	n := p.value(0)
	if p.deep {
		return nil, errJSON
	}
	return n, nil
}

// parser runs only over text json.Valid accepted, so it never needs to report syntax.
type parser struct {
	src  string
	at   int
	deep bool
}

func (p *parser) space() {
	for p.at < len(p.src) && strings.IndexByte(" \t\r\n", p.src[p.at]) >= 0 {
		p.at++
	}
}

func (p *parser) str() string {
	from := p.at
	for p.at++; p.src[p.at] != '"'; p.at++ {
		if p.src[p.at] == '\\' {
			p.at++
		}
	}
	p.at++
	return p.src[from:p.at]
}

func (p *parser) value(depth int) *node {
	if p.deep = p.deep || depth > maxDepth; p.deep {
		return &node{kind: 'v', raw: "null"}
	}
	p.space()
	switch c := p.src[p.at]; c {
	case '"':
		return &node{kind: 's', raw: p.str()}
	case '{', '[':
		n := &node{kind: 'a'}
		if c == '{' {
			n.kind = 'o'
		}
		p.at++
		for {
			p.space()
			switch p.src[p.at] {
			case '}', ']':
				p.at++
				return n
			case ',':
				p.at++
				continue
			}
			if n.kind == 'o' {
				n.keys = append(n.keys, p.str())
				p.space()
				p.at++ // ':'
			}
			n.kids = append(n.kids, p.value(depth+1))
			if p.deep {
				return n
			}
		}
	}
	from := p.at
	for p.at < len(p.src) && strings.IndexByte(" \t\r\n,]}", p.src[p.at]) < 0 {
		p.at++
	}
	return &node{kind: 'v', raw: p.src[from:p.at]}
}

func (n *node) write(b *strings.Builder) {
	switch n.kind {
	case 'o', 'a':
		open, end := byte('['), byte(']')
		if n.kind == 'o' {
			open, end = '{', '}'
		}
		b.WriteByte(open)
		for i, kid := range n.kids {
			if i > 0 {
				b.WriteByte(',')
			}
			if n.kind == 'o' {
				b.WriteString(n.keys[i])
				b.WriteByte(':')
			}
			kid.write(b)
		}
		b.WriteByte(end)
	default:
		b.WriteString(n.raw)
	}
}

func (n *node) String() string {
	var b strings.Builder
	n.write(&b)
	return b.String()
}

func (n *node) clone() *node {
	c := *n
	c.keys = append([]string(nil), n.keys...)
	c.kids = make([]*node, len(n.kids))
	for i, kid := range n.kids {
		c.kids[i] = kid.clone()
	}
	return &c
}

func (n *node) is(kind byte) bool { return n != nil && n.kind == kind }

// get returns an object's member, or nil. JSON.parse keeps the last of duplicate keys; so does this.
func (n *node) get(key string) *node {
	if !n.is('o') {
		return nil
	}
	for i := len(n.keys) - 1; i >= 0; i-- {
		if k := n.keys[i]; k[1:len(k)-1] == key || strings.IndexByte(k, '\\') >= 0 && string(utf16.Decode(unquote(k))) == key {
			return n.kids[i]
		}
	}
	return nil
}

func (n *node) set(key string, v *node) {
	if old := n.get(key); old != nil {
		*old = *v
		return
	}
	n.keys = append(n.keys, quote(utf16.Encode([]rune(key))))
	n.kids = append(n.kids, v)
}

func (n *node) del(key string) {
	for {
		old := n.get(key)
		if old == nil {
			return
		}
		for i := range n.kids {
			if n.kids[i] == old {
				n.keys = append(n.keys[:i:i], n.keys[i+1:]...)
				n.kids = append(n.kids[:i:i], n.kids[i+1:]...)
				break
			}
		}
	}
}

func (n *node) insert(at int, items ...*node) {
	n.kids = append(n.kids[:at:at], append(items, n.kids[at:]...)...)
}

func (n *node) removeAt(at int) { n.kids = append(n.kids[:at:at], n.kids[at+1:]...) }

// text is a string value's text, "" for anything else.
func (n *node) text() string {
	if !n.is('s') {
		return ""
	}
	return string(utf16.Decode(unquote(n.raw)))
}

func (n *node) units() []uint16 {
	if !n.is('s') {
		return nil
	}
	return unquote(n.raw)
}

func (n *node) num() (float64, bool) {
	if !n.is('v') {
		return 0, false
	}
	f, err := strconv.ParseFloat(n.raw, 64)
	return f, err == nil
}

func (n *node) yes() bool { return n.is('v') && n.raw == "true" }

func object(pairs ...any) *node {
	n := &node{kind: 'o'}
	for i := 0; i < len(pairs); i += 2 {
		n.set(pairs[i].(string), value(pairs[i+1]))
	}
	return n
}

func value(v any) *node {
	switch v := v.(type) {
	case *node:
		return v
	case string:
		return &node{kind: 's', raw: quote(utf16.Encode([]rune(v)))}
	case []uint16:
		return &node{kind: 's', raw: quote(v)}
	case bool:
		return &node{kind: 'v', raw: strconv.FormatBool(v)}
	case int:
		return &node{kind: 'v', raw: strconv.Itoa(v)}
	case float64:
		return &node{kind: 'v', raw: strconv.FormatFloat(v, 'f', -1, 64)}
	case []*node:
		return &node{kind: 'a', kids: v}
	}
	panic("doc: unsupported value")
}

// unquote decodes a JSON string to UTF-16, the unit both editors count in. A lone surrogate,
// which JavaScript can write and Go's decoder would replace, is kept.
func unquote(raw string) []uint16 {
	s := raw[1 : len(raw)-1]
	out := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			r, size := utf8.DecodeRuneInString(s[i:])
			out = utf16.AppendRune(out, r)
			i += size
			continue
		}
		switch c := s[i+1]; c {
		case 'u':
			v, _ := strconv.ParseUint(s[i+2:i+6], 16, 16)
			out = append(out, uint16(v))
			i += 6
			continue
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		default:
			out = append(out, uint16(c))
		}
		i += 2
	}
	return out
}

func quote(units []uint16) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u == '"' || u == '\\':
			b.WriteByte('\\')
			b.WriteByte(byte(u))
		case u == '\n':
			b.WriteString(`\n`)
		case u == '\r':
			b.WriteString(`\r`)
		case u == '\t':
			b.WriteString(`\t`)
		case u < 0x20:
			b.WriteString(escape(u))
		case !utf16.IsSurrogate(rune(u)):
			b.WriteRune(rune(u))
		default:
			if i+1 < len(units) {
				if r := utf16.DecodeRune(rune(u), rune(units[i+1])); r != utf8.RuneError {
					b.WriteRune(r)
					i++
					continue
				}
			}
			b.WriteString(escape(u))
		}
	}
	b.WriteByte('"')
	return b.String()
}

func escape(u uint16) string {
	const hex = "0123456789abcdef"
	return string([]byte{'\\', 'u', hex[u>>12], hex[u>>8&15], hex[u>>4&15], hex[u&15]})
}
