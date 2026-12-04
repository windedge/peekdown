package view

import (
	"image"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
)

// linkSelDoc is the CHANGELOG's second line, two links in one prose line:
// the shape that lost the highlight after the first link.
const linkSelDoc = "The format is based on [Keep a Changelog](https://keepachangelog.com), and this project adheres to [Semantic Versioning](https://semver.org).\n"

// linkAfterView selects the whole line and keeps the leaf's text, spans,
// the box it drew in, the frames before and after the selection, and the
// pieces the paragraph's build walked with the selection set.
type linkAfterView struct {
	m      *doc.Model
	st     *State
	tt     *ui.Tester
	ctx    *ui.Context
	leaf   int
	text   string
	spans  []ui.Span
	font   ui.Font
	align  ui.Align
	box    ui.Rect
	base   *image.RGBA
	pieces []piece
}

func newLinkAfterView(t *testing.T) *linkAfterView {
	t.Helper()
	v := &linkAfterView{m: doc.New(linkSelDoc)}
	v.st = &State{AnchorOf: anchorsOf(v.m)}
	v.tt = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		v.ctx = c
		ScrollView(c, v.m, v.st)
		// The pieces as the paragraph's own build walks them, selection
		// included: the real path the ground's segments come from.
		v.pieces = v.st.pieces(c, v.m, v.leaf, style{})
	}, 900, 300)
	v.tt.Frame()
	if len(v.st.hitTexts) != 1 {
		t.Fatalf("want one leaf, got %d: %v", len(v.st.hitTexts), v.st.hitTexts)
	}
	for leaf, hit := range v.st.hitTexts {
		v.leaf = leaf
		v.text = hit.text
		v.spans = hit.spans
		v.font = hit.font
		v.align = hit.align
	}
	box, ok := v.tt.Find(v.text)
	if !ok {
		t.Fatalf("leaf text %q not found among %v", v.text, v.tt.Texts())
	}
	v.box = box
	v.base = v.tt.Image()
	sel := selection.All(v.m)
	v.st.SetSelection(sel.Anchor, sel.Caret)
	v.tt.Frame()
	return v
}

// paintedSegments returns the segments the paragraph's highlight draw
// paints, at leaf coordinates, and the links' own rune ranges beside
// them: those the draw carves off, whose ground the inline children tint
// onto their own spans. The segments come from the pieces the build
// recorded, stitched the way linkText stitches them, so a bug in the
// pieces' own handling of the overlay shows up here.
func (v *linkAfterView) paintedSegments(t *testing.T) (segs []segment, links []spanRange) {
	t.Helper()
	// The selection frame's spans: the tints dyed them, and the carve
	// reads the dyed ranges off the backgrounds.
	hit := v.st.hitTexts[v.leaf]
	v.text, v.spans = hit.text, hit.spans
	if len(v.pieces) == 0 {
		t.Fatal("the build recorded no pieces")
	}
	spans, segs := stitchedPieces(v.pieces)
	segs = cutLinkSpans(spans, segs)
	for _, p := range v.st.linkParas {
		if p.block != v.leaf {
			continue
		}
		for _, s := range p.segs {
			links = append(links, spanRange{s.from, s.to})
		}
	}
	if len(links) != 2 {
		t.Fatalf("want two link ranges, got %v", links)
	}
	return segs, links
}

// stitchedPieces joins a leaf's pieces the way linkText does: the spans
// in run order, each piece's segments shifted by the piece's place.
func stitchedPieces(pieces []piece) ([]ui.Span, []segment) {
	var spans []ui.Span
	var segs []segment
	at := 0
	for _, p := range pieces {
		spans = append(spans, p.spans...)
		for _, s := range p.segments {
			segs = append(segs, segment{at + s.from, at + s.to, s.kind})
		}
		at += runeLen(joinSpans(p.spans))
	}
	return spans, segs
}

// coveredBy merges the segments into disjoint ascending runs: the runes
// the paragraph's rectangles paint.
func coveredBy(segs []segment) []spanRange {
	var out []spanRange
	for _, s := range segs {
		if n := len(out); n > 0 && s.from <= out[n-1].to {
			if s.to > out[n-1].to {
				out[n-1].to = s.to
			}
			continue
		}
		out = append(out, spanRange{s.from, s.to})
	}
	return out
}

// changedShare samples the pixels the selection's rectangles cover and
// returns the fraction the redraw changed: on this ground a change is
// the highlight. total is 0 when the rectangles are empty.
func changedShare(base, after *image.RGBA, box ui.Rect, rects []ui.Rect) (share float64, total int) {
	n := 0
	for _, r := range rects {
		for y := int(box.Y+r.Y) + 2; y < int(box.Y+r.Y+r.H)-2; y++ {
			for x := int(box.X+r.X) + 1; x < int(box.X+r.X+r.W)-1; x++ {
				total++
				i := y*after.Stride + x*4
				j := y*base.Stride + x*4
				for c := 0; c < 3; c++ {
					if absDiff(base.Pix[j+c], after.Pix[i+c]) > 12 {
						n++
						break
					}
				}
			}
		}
	}
	if total == 0 {
		return 0, 0
	}
	return float64(n) / float64(total), total
}

// TestSelectionCoversRunesAroundLinks selects the whole line and asserts
// the full rune matrix from the real build path: the paragraph's
// rectangles paint the prose alone, the links' own runes ride their
// children's tinted spans, and no rune of the drag goes bare. The old
// carve dropped the prose after the first link, and the second shift of
// the overlay emptied every piece past the first.
func TestSelectionCoversRunesAroundLinks(t *testing.T) {
	v := newLinkAfterView(t)
	segs, links := v.paintedSegments(t)
	// The drag still selects the prose past the link, text as well as
	// ground: the copied markdown keeps it.
	if got := v.st.SelectionText(v.m); !strings.Contains(got, "and this project adheres") {
		t.Fatalf("SelectionText lost the prose after the link: %q", got)
	}
	// The paragraph's rectangles stay clear of the links: the carve hands
	// each link's share to its inline child, whose tinted spans paint the
	// ground over them.
	for _, s := range segs {
		for _, l := range links {
			if s.from < l.to && s.to > l.from {
				t.Fatalf("the paragraph paints link runes [%d, %d) in segment [%d, %d)", l.from, l.to, s.from, s.to)
			}
		}
	}
	// What remains painted is the prose alone, the complement of the two
	// carved links: the bare patch the user saw was this ground stopping
	// at the first link.
	want := []spanRange{{0, links[0].from}, {links[0].to, links[1].from}, {links[1].to, runeLen(v.text)}}
	if got := coveredBy(segs); !reflect.DeepEqual(got, want) {
		t.Fatalf("the prose highlight paints %v, want %v", got, want)
	}
	// The links' ground rides the hit spans themselves: tintLinkSpans
	// dyed exactly the children's share, in colors that paint.
	var tinted []spanRange
	at := 0
	for _, sp := range v.spans {
		if sp.Background != (ui.Color{}) {
			tinted = append(tinted, spanRange{at, at + runeLen(sp.Text)})
			if sp.Background.A == 0 {
				t.Fatalf("the spans tint [%d, %d) with a transparent color", at, at+runeLen(sp.Text))
			}
		}
		at += runeLen(sp.Text)
	}
	if !reflect.DeepEqual(tinted, links) {
		t.Fatalf("the spans tint %v, want the links' own runes %v", tinted, links)
	}
}

// TestSelectionGroundPerPieceRun selects the whole line and samples the
// pixels of every piece's run in the frame the document painted: a run
// whose segments the build lost shows no ground at all. The double
// shift left the runs past the first piece at 0.000.
func TestSelectionGroundPerPieceRun(t *testing.T) {
	v := newLinkAfterView(t)
	if len(v.pieces) == 0 {
		t.Fatal("the build recorded no pieces")
	}
	after := v.tt.Image()
	layout := ui.ShapeRichTextWith(v.spans, v.font, ui.TextShape{Width: v.box.W, Align: v.align})
	if layout == nil {
		t.Fatal("no layout")
	}
	at := 0
	for k, p := range v.pieces {
		n := runeLen(joinSpans(p.spans))
		from := utf16Units(v.text, at)
		to := utf16Units(v.text, at+n)
		at += n
		rects := layout.SelectionRects(ui.TextInputRange{Start: from, End: to})
		share, total := changedShare(v.base, after, v.box, rects)
		if total == 0 {
			// A bare line break paints no rectangles; nothing to sample.
			t.Logf("piece %d runes [%d, %d): no rects", k, at-n, at)
			continue
		}
		t.Logf("piece %d runes [%d, %d): ground share %.3f", k, at-n, at, share)
		if share < 0.3 {
			t.Fatalf("piece %d runes [%d, %d) shows little selection ground: %.3f", k, at-n, at, share)
		}
	}
}

// TestSelectionHighlightAfterLinkShot writes the selected line for the
// human eye and samples the prose between the two links for pixels the
// selection changed; the user's shot showed that prose bare. Skipped
// unless PEEKDOWN_SHOT is set, the observation shots' gating.
func TestSelectionHighlightAfterLinkShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the selection screenshots")
	}
	v := newLinkAfterView(t)
	after := v.tt.Image()
	writeShot(t, after, "C:/tmp/selection-full-line.png")
	segs, _ := v.paintedSegments(t)
	// The prose between the two links, where the user's shot went bare.
	const from, to = 39, 69
	found := false
	for _, s := range segs {
		if s.from <= from && s.to >= to {
			found = true
		}
	}
	if !found {
		t.Fatalf("no segment covers runes [%d, %d) in %v", from, to, coveredBy(segs))
	}
	layout := ui.ShapeRichTextWith(v.spans, v.font, ui.TextShape{Width: v.box.W, Align: v.align})
	if layout == nil {
		t.Fatal("no layout")
	}
	rects := layout.SelectionRects(ui.TextInputRange{
		Start: utf16Units(v.text, from),
		End:   utf16Units(v.text, to),
	})
	share, total := changedShare(v.base, after, v.box, rects)
	t.Logf("selection ground share after the first link: %.3f of %d px", share, total)
	if total == 0 {
		t.Fatalf("no rects for runes [%d, %d)", from, to)
	}
	if share < 0.3 {
		t.Fatalf("the prose after the first link shows little selection ground: %.3f", share)
	}
}
