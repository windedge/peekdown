package view

import (
	"fmt"
	"image"
	"os"
	"reflect"
	"sort"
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
// overlay segments the paragraph's highlight draw paints.
type linkAfterView struct {
	m     *doc.Model
	st    *State
	tt    *ui.Tester
	ctx   *ui.Context
	leaf  int
	text  string
	spans []ui.Span
	font  ui.Font
	align ui.Align
	box   ui.Rect
	base  *image.RGBA
}

func newLinkAfterView(t *testing.T) *linkAfterView {
	t.Helper()
	v := &linkAfterView{m: doc.New(linkSelDoc)}
	v.st = &State{AnchorOf: anchorsOf(v.m)}
	v.tt = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		v.ctx = c
		ScrollView(c, v.m, v.st)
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
// onto their own spans. The carve reads the backgrounds the tints dyed
// the hit spans with, so it runs on the same spans the draw receives.
func (v *linkAfterView) paintedSegments(t *testing.T) (segs []segment, links []spanRange) {
	t.Helper()
	hit := v.st.hitTexts[v.leaf]
	v.text, v.spans = hit.text, hit.spans
	segs = cutLinkSpans(v.spans, v.st.overlaySegments(v.ctx, v.m, v.leaf, v.spans))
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

// runeRuns merges the painted segments and the links' own ranges into
// disjoint ascending runs, and reports the gaps: a gap is a rune the drag
// covers with no ground at all.
func runeRuns(segs []segment, links []spanRange, from, to int) ([]spanRange, []string) {
	var runs []spanRange
	for _, s := range segs {
		a, b := max(s.from, from), min(s.to, to)
		if a < b {
			runs = append(runs, spanRange{a, b})
		}
	}
	runs = append(runs, links...)
	sort.Slice(runs, func(i, j int) bool { return runs[i].from < runs[j].from })
	var merged []spanRange
	var holes []string
	at := from
	for _, r := range runs {
		if r.to <= at {
			continue
		}
		if r.from > at {
			holes = append(holes, fmt.Sprintf("runes [%d, %d)", at, r.from))
		}
		if len(merged) > 0 && r.from < merged[len(merged)-1].to {
			last := &merged[len(merged)-1]
			last.to = max(last.to, r.to)
		} else {
			merged = append(merged, r)
		}
		at = max(at, r.to)
	}
	if at < to {
		holes = append(holes, fmt.Sprintf("runes [%d, %d)", at, to))
	}
	return merged, holes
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

// TestSelectionCoversRunesAroundLinks selects the whole line and asserts
// the full rune matrix: the paragraph's rectangles paint the prose alone,
// the links' own runes ride their children's tinted spans, and no rune of
// the drag goes bare. The old carve dropped the prose after the first
// link, and every piece's segments after the first were shifted twice, so
// only the first piece's runes survived.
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
	writeShot(t, after, "C:/tmp/selection-after-link.png")
	segs, links := v.paintedSegments(t)
	runs, holes := runeRuns(segs, links, 0, runeLen(v.text))
	if len(holes) > 0 {
		t.Fatalf("the selection ground misses %v", holes)
	}
	if len(runs) == 0 {
		t.Fatal("no painted prose run")
	}
	layout := ui.ShapeRichTextWith(v.spans, v.font, ui.TextShape{Width: v.box.W, Align: v.align})
	if layout == nil {
		t.Fatal("no layout")
	}
	// The first painted run: the prose right after the first link, where
	// the user's shot went bare.
	from, to := runs[0].from, runs[0].to
	sample := ui.TextInputRange{Start: utf16Units(v.text, from), End: utf16Units(v.text, to)}
	rects := layout.SelectionRects(sample)
	if len(rects) == 0 {
		t.Fatalf("no rects for runes [%d, %d)", from, to)
	}
	ground, total := 0, 0
	for _, r := range rects {
		for y := int(v.box.Y+r.Y) + 2; y < int(v.box.Y+r.Y+r.H)-2; y++ {
			for x := int(v.box.X+r.X) + 1; x < int(v.box.X+r.X+r.W)-1; x++ {
				total++
				i := y*after.Stride + x*4
				j := y*v.base.Stride + x*4
				for c := 0; c < 3; c++ {
					if absDiff(v.base.Pix[j+c], after.Pix[i+c]) > 12 {
						ground++
						break
					}
				}
			}
		}
	}
	share := float64(ground) / float64(total)
	t.Logf("selection ground share after the first link: %.3f", share)
	if share < 0.3 {
		t.Fatalf("the prose after the first link shows little selection ground: %.3f", share)
	}
}
