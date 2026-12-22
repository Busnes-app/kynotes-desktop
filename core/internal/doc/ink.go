package doc

import (
	"errors"
	"math"
	"slices"
)

// Stroke is one ink stroke; Points is flat [x, y, pressure, ...] in page pixels
// (web/src/document.ts CanvasStroke).
type Stroke struct {
	ID     string    `json:"id"`
	Tool   string    `json:"tool"`
	Color  string    `json:"color"`
	Size   float64   `json:"size"`
	Points []float64 `json:"points"`
}

var inkColors = []string{"ink", "blue", "red", "green", "orange", "yellow"}

// strokes narrows the stored strokes for drawing only; the stored ones are never rewritten.
func (d *Document) strokes() []Stroke {
	out := []Stroke{}
	all := d.root.get("strokes")
	if !d.canvas || !all.is('a') {
		return out
	}
	seen := map[string]bool{}
	for i, s := range all.kids {
		id, pts := s.get("id").text(), s.get("points")
		if i >= maxStrokes || !itemID.MatchString(id) || seen[id] || !pts.is('a') {
			continue
		}
		st := Stroke{ID: id, Tool: "pen", Color: "ink", Size: clamp(s.get("size"), 1, 64, 4)}
		if s.get("tool").text() == "highlighter" {
			st.Tool = "highlighter"
		}
		if c := s.get("color").text(); slices.Contains(inkColors, c) {
			st.Color = c
		}
		for k := 0; k+2 < min(len(pts.kids), maxStrokePoints*3); k += 3 {
			x, okX := pts.kids[k].num()
			y, okY := pts.kids[k+1].num()
			p, okP := pts.kids[k+2].num()
			if okX && okY && okP {
				st.Points = append(st.Points, min(maxCoord, max(0, x)), min(maxCoord, max(0, y)), min(1, max(0, p)))
			}
		}
		if len(st.Points) > 0 {
			seen[id] = true
			out = append(out, st)
		}
	}
	return out
}

// toCanvas gives a text page the canvas format, exactly as the web editor opens it: one box named
// "legacy" at the origin. Anything else stored beside the document is kept.
func (d *Document) toCanvas() {
	if d.canvas {
		return
	}
	blocks := d.root.get("document").clone()
	d.root.set("format", value(FormatCanvas))
	d.root.del("document")
	d.root.set("boxes", value([]*node{object("id", "legacy", "x", 0, "y", 0, "width", defaultWidth, "blocks", blocks)}))
	d.root.set("strokes", value([]*node{}))
	d.canvas = true
}

func (d *Document) addStroke(s *Stroke) error {
	if s == nil || len(s.Points) < 3 || len(s.Points)%3 != 0 || !slices.Contains(inkColors, s.Color) || s.Tool != "pen" && s.Tool != "highlighter" {
		return errors.New("invalid ink stroke")
	}
	if len(s.Points) > maxStrokePoints*3 {
		s.Points = s.Points[:maxStrokePoints*3]
	}
	points := make([]*node, len(s.Points))
	for i, v := range s.Points {
		high := float64(maxCoord)
		if i%3 == 2 {
			high = 1
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("invalid ink stroke")
		}
		points[i] = value(math.Round(min(high, max(0, v))*100) / 100)
	}
	d.toCanvas()
	if !d.root.get("strokes").is('a') {
		d.root.set("strokes", value([]*node{}))
	}
	all := d.root.get("strokes")
	if len(all.kids) >= maxStrokes {
		return ErrTooBig
	}
	if !itemID.MatchString(s.ID) {
		s.ID = newID()
	}
	all.kids = append(all.kids, object("id", s.ID, "tool", s.Tool, "color", s.Color, "size", min(64, max(1, s.Size)), "points", points))
	return nil
}

func (d *Document) erase(ids []string) error {
	all := d.root.get("strokes")
	if !d.canvas || !all.is('a') {
		return ErrNoBlock
	}
	all.kids = slices.DeleteFunc(all.kids, func(s *node) bool { return slices.Contains(ids, s.get("id").text()) })
	return nil
}

// ForShare is the body a share link carries: the shared view shows text only, so ink is left out
// (web/src/document.ts withoutInk). text is false for a page that is only a drawing.
func ForShare(body string) (shared string, text bool) {
	d := Open(body)
	text = d.PlainText() != ""
	if d.canvas && len(d.strokes()) > 0 {
		d.root.set("strokes", value([]*node{}))
		return d.root.String(), text
	}
	return body, text
}
