package view

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
)

// selLeaf is one selected text line: the hit the view recorded for it,
// its box, and the overlay segments its draw reported.
type selLeaf struct {
	name  string
	leaf  int
	box   ui.Rect
	text  string
	spans []ui.Span
	font  ui.Font
	align ui.Align
	segs  []segment
}

// linkSelView builds a document of two prose paragraphs, one whose text is
// a link, selects both lines, and keeps the frames before and after the
// selection so a pixel can be judged as ground by its change.
type linkSelView struct {
	m      *doc.Model
	st     *State
	tt     *ui.Tester
	ctx    *ui.Context
	ground ui.Color
	base   *image.RGBA
	leaves []selLeaf
}

func newLinkSelView(t *testing.T) *linkSelView {
	t.Helper()
	v := &linkSelView{m: doc.New("Plain prose line.\n\n[Linked prose text](https://example.com)\n")}
	v.st = &State{AnchorOf: anchorsOf(v.m)}
	v.tt = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		v.ctx = c
		v.ground = c.Theme().Selection
		ScrollView(c, v.m, v.st)
	}, 640, 400)
	v.tt.Frame()
	v.base = v.tt.Image()
	sel := selection.All(v.m)
	v.st.SetSelection(sel.Anchor, sel.Caret)
	v.tt.Frame()
	for leaf, hit := range v.st.hitTexts {
		var name string
		switch {
		case strings.Contains(hit.text, "Plain prose line."):
			name = "prose"
		case strings.Contains(hit.text, "Linked prose text"):
			name = "link"
		default:
			continue
		}
		box, ok := v.tt.Find(hit.text)
		if !ok {
			t.Fatalf("texts %v: %q not found", v.tt.Texts(), hit.text)
		}
		segs := v.st.overlaySegments(v.ctx, v.m, leaf, hit.spans)
		if len(segs) == 0 {
			t.Fatalf("%s leaf %d got no highlight segments", name, leaf)
		}
		v.leaves = append(v.leaves, selLeaf{name: name, leaf: leaf, box: box,
			text: hit.text, spans: hit.spans, font: hit.font, align: hit.align, segs: segs})
	}
	if len(v.leaves) != 2 {
		t.Fatalf("want the plain and the link leaf, got %d of %v", len(v.leaves), v.st.hitTexts)
	}
	return v
}

// groundShare returns the fraction of the selection rectangles' strip that
// the redraw actually painted: a pixel counts when it changed with the
// selection, which on this ground can only be a highlight.
func (v *linkSelView) groundShare(t *testing.T, l selLeaf) float64 {
	t.Helper()
	layout := ui.ShapeRichTextWith(l.spans, l.font, ui.TextShape{Width: l.box.W, Align: l.align})
	if layout == nil {
		t.Fatalf("%s: no layout", l.name)
	}
	after := v.tt.Image()
	x0, x1 := float32(1<<30), float32(0)
	for _, s := range l.segs {
		rr := ui.TextInputRange{Start: utf16Units(l.text, s.from), End: utf16Units(l.text, s.to)}
		for _, r := range layout.SelectionRects(rr) {
			x0, x1 = min(x0, l.box.X+r.X), max(x1, l.box.X+r.X+r.W)
		}
	}
	if x1 <= x0 {
		t.Fatalf("%s: no selection rects", l.name)
	}
	y0, y1 := int(l.box.Y)+2, int(l.box.Y+l.box.H)-2
	n, total := 0, 0
	for y := y0; y < y1; y++ {
		for x := int(x0); x < int(x1); x++ {
			total++
			i := y*after.Stride + x*4
			j := y*v.base.Stride + x*4
			for c := 0; c < 3; c++ {
				if absDiff(v.base.Pix[j+c], after.Pix[i+c]) > 12 {
					n++
					break
				}
			}
		}
	}
	return float64(n) / float64(total)
}

// TestLinkChildPaintsSelectionGround samples the selected pixels over a
// plain paragraph and over a link child: on the GPU path the paragraph's
// highlight rectangles pass under the link's inline element unseen, so
// the child must carry the ground on its own spans, and the two shares
// then agree. The carves keep the shares independent: the paragraph fills
// none of the link's runes, the link's spans none of the plain ones.
func TestLinkChildPaintsSelectionGround(t *testing.T) {
	v := newLinkSelView(t)
	var link, prose *selLeaf
	for i := range v.leaves {
		if v.leaves[i].name == "link" {
			link = &v.leaves[i]
		} else {
			prose = &v.leaves[i]
		}
	}
	linkShare := v.groundShare(t, *link)
	proseShare := v.groundShare(t, *prose)
	t.Logf("selection ground share: link %.3f, plain %.3f", linkShare, proseShare)
	if proseShare < 0.5 {
		t.Fatalf("the plain paragraph shows little selection ground: %.3f", proseShare)
	}
	if linkShare < 0.5 {
		t.Fatalf("the link child paints no selection ground over its text: prose share %.3f, link share %.3f", proseShare, linkShare)
	}
	if diff := linkShare - proseShare; diff > 0.15 || diff < -0.15 {
		t.Fatalf("selection ground share over the link (%.3f) diverges from the plain paragraph (%.3f)", linkShare, proseShare)
	}
}
