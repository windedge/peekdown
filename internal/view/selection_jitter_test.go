package view

import (
	"image"
	"image/draw"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
	"github.com/windedge/peekdown/internal/testshot"
)

// chipView builds the chip line and returns the drawn spans and font of
// its one leaf. The reference caret boxes come from the unselected spans,
// so a moving glyph is always measured against a fixed ruler.
type chipView struct {
	m     *doc.Model
	st    *State
	tt    *ui.Tester
	theme *ui.Theme
	block int
	spans []ui.Span
	font  ui.Font
	text  string
	box   ui.Rect
}

func newChipView(t *testing.T) *chipView {
	t.Helper()
	v := &chipView{m: doc.New("before `code` 中文 after tail\n")}
	v.st = &State{AnchorOf: anchorsOf(v.m)}
	v.block = v.m.Blocks()[0].Index
	v.tt = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		v.theme = c.Theme()
		ScrollView(c, v.m, v.st)
		tk := v.st.tokens(c)
		v.spans = v.st.spans(c, v.m, v.block, style{size: tk.body, weight: 400, color: tk.text})
		v.font = ui.Font{Family: tk.sans, Features: "tnum"}
	}, 900, 300)
	v.tt.Frame()
	v.text = joinSpans(v.spans)
	var ok bool
	v.box, ok = v.tt.Find(v.text)
	if !ok {
		t.Fatalf("texts %v: %q not found", v.tt.Texts(), v.text)
	}
	return v
}

func (v *chipView) layout(spans []ui.Span) *ui.TextLayout {
	return ui.ShapeRichTextWith(spans, v.font, ui.TextShape{Width: v.box.W})
}

func (v *chipView) caretX(layout *ui.TextLayout, at int) float32 {
	return v.box.X + layout.Caret(at).X
}

// dragChipXs presses at the line's start and drags through the chip,
// sampling the rendered x of the line's last rune after every move.
func dragChipXs(t *testing.T) ([]float32, *chipView) {
	t.Helper()
	v := newChipView(t)
	reference := v.layout(v.spans)
	tail := runeLen(v.text) - 1
	y := v.box.Y + v.box.H/2
	v.tt.Press(v.caretX(reference, 0), y)
	var xs []float32
	for _, at := range []int{0, 7, 9, 11, 14, runeLen(v.text)} {
		v.tt.Move(v.caretX(reference, at), y)
		current := v.layout(v.spans)
		t.Logf("step to rune %d: selection %d..%d, tail x %.2f", at,
			v.st.Selection.start.Offset, v.st.Selection.end.Offset, v.caretX(current, tail))
		xs = append(xs, v.caretX(current, tail))
	}
	v.tt.Release(v.caretX(reference, runeLen(v.text)), y)
	return xs, v
}

func TestSelectionDragDoesNotShiftChipLine(t *testing.T) {
	xs, _ := dragChipXs(t)
	for i, x := range xs {
		if i == 0 {
			continue
		}
		if diff := x - xs[0]; diff > 0.01 || diff < -0.01 {
			t.Fatalf("tail rune x after drag step %d = %.2f, step 0 = %.2f; selection shifted the line by %.2f DIPs (all %v)",
				i, x, xs[0], diff, xs)
		}
	}
}

func cloneImage(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	return out
}

// diffBounds finds the pixels a redraw changed inside region. With the
// spans unchanged, those pixels can only be a highlight rectangle.
func diffBounds(base, changed image.Image, region ui.Rect) (ui.Rect, int) {
	minX, minY, maxX, maxY := math.MaxInt, math.MaxInt, -1, -1
	n := 0
	for y := int(region.Y); y < int(region.Y+region.H); y++ {
		for x := int(region.X); x < int(region.X+region.W); x++ {
			r0, g0, b0, a0 := base.At(x, y).RGBA()
			r1, g1, b1, a1 := changed.At(x, y).RGBA()
			if r0 == r1 && g0 == g1 && b0 == b1 && a0 == a1 {
				continue
			}
			n++
			minX, maxX = min(minX, x), max(maxX, x)
			minY, maxY = min(minY, y), max(maxY, y)
		}
	}
	if n == 0 {
		return ui.Rect{}, 0
	}
	return ui.Rect{X: float32(minX), Y: float32(minY), W: float32(maxX - minX + 1), H: float32(maxY - minY + 1)}, n
}

func unionRects(rects []ui.Rect) ui.Rect {
	if len(rects) == 0 {
		return ui.Rect{}
	}
	out := rects[0]
	for _, r := range rects[1:] {
		x1, y1 := max(out.X+out.W, r.X+r.W), max(out.Y+out.H, r.Y+r.H)
		out.X, out.Y = min(out.X, r.X), min(out.Y, r.Y)
		out.W, out.H = x1-out.X, y1-out.Y
	}
	return out
}

func withinRect(got, want ui.Rect, slack float32) bool {
	return got.X >= want.X-slack && got.Y >= want.Y-slack &&
		got.X+got.W <= want.X+want.W+slack && got.Y+got.H <= want.Y+want.H+slack
}

// TestSelectionRectsCoverChipWord checks that a selection over the chip
// paints no farther than the word's rectangles plus the chip's padding:
// no glyph moves, and the chip's own ground may change inside its box.
func TestSelectionRectsCoverChipWord(t *testing.T) {
	v := newChipView(t)
	base := cloneImage(v.tt.Image())
	from, to := 7, runeLen("before code")
	v.st.SetSelection(selection.Point{Block: v.block, Offset: from}, selection.Point{Block: v.block, Offset: to})
	v.tt.Frame()
	changed := cloneImage(v.tt.Image())
	layout := v.layout(v.spans)
	rangeRunes := ui.TextInputRange{Start: utf16Units(v.text, from), End: utf16Units(v.text, to)}
	rects := layout.SelectionRects(rangeRunes)
	if len(rects) == 0 {
		t.Fatalf("no selection rects for %d..%d in %q", from, to, v.text)
	}
	want := unionRects(rects)
	want.X, want.Y = v.box.X+want.X-inlineCodePadding, v.box.Y+want.Y
	want.W += 2 * inlineCodePadding
	got, n := diffBounds(base, changed, v.box)
	if n == 0 {
		t.Fatalf("selection over %q changed no pixels", v.text[from:to])
	}
	if !withinRect(got, want, 2) {
		t.Fatalf("changed pixels %v, want inside the selection rects %v (rects %v)", got, want, rects)
	}
}

// TestCrossLeafSelectionRects drags from a list item into the next
// paragraph and checks that each leaf paints only its own share of the
// selection, at the rectangles its own text layout reports.
func TestCrossLeafSelectionRects(t *testing.T) {
	m := doc.New("- alpha `code` beta\n\nOutside tail.\n")
	st := &State{AnchorOf: anchorsOf(m)}
	var ctx *ui.Context
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ctx = c
		ScrollView(c, m, st)
	}, 900, 300)
	tt.Frame()
	listBlock, paraBlock := m.Blocks()[0].Index, m.Blocks()[1].Index
	leaf := listLeaves(m, listBlock)[0]
	base := 0
	if run, at := m.RunAt(leaf); run != nil {
		base = at
	}
	baseImage := cloneImage(tt.Image())
	st.SetSelection(selection.Point{Block: listBlock, Offset: base + 2}, selection.Point{Block: paraBlock, Offset: 5})
	tt.Frame()
	changed := cloneImage(tt.Image())
	for _, l := range []int{leaf, paraBlock} {
		hit, ok := st.hitTexts[l]
		if !ok {
			t.Fatalf("no hit text for leaf %d", l)
		}
		box, ok := tt.Find(hit.text)
		if !ok {
			t.Fatalf("texts %v: leaf %d's %q not found", tt.Texts(), l, hit.text)
		}
		layout := ui.ShapeRichTextWith(hit.spans, hit.font, ui.TextShape{Width: box.W, Align: hit.align})
		segs := st.overlaySegments(ctx, m, l, hit.spans)
		if len(segs) == 0 {
			t.Fatalf("leaf %d has no highlight segments", l)
		}
		var rects []ui.Rect
		for _, s := range segs {
			rangeRunes := ui.TextInputRange{Start: utf16Units(hit.text, s.from), End: utf16Units(hit.text, s.to)}
			for _, r := range layout.SelectionRects(rangeRunes) {
				r.X, r.Y = box.X+r.X, box.Y+r.Y
				rects = append(rects, r)
			}
		}
		if len(rects) == 0 {
			t.Fatalf("leaf %d: segments %v gave no rects", l, segs)
		}
		want := unionRects(rects)
		got, n := diffBounds(baseImage, changed, box)
		if n == 0 || !withinRect(got, want, 2) {
			t.Fatalf("leaf %d: changed pixels %v (%d), want inside %v (segments %v)", l, got, n, want, segs)
		}
	}
}

func TestSearchHighlightDoesNotShiftChipLine(t *testing.T) {
	v := newChipView(t)
	before := v.caretX(v.layout(v.spans), runeLen(v.text)-1)
	v.m.SetSearch("code", doc.SearchOptions{})
	v.tt.Frame()
	after := v.caretX(v.layout(v.spans), runeLen(v.text)-1)
	if len(v.st.Matches) == 0 {
		t.Fatal("search found no chip")
	}
	if diff := after - before; diff > 0.01 || diff < -0.01 {
		t.Fatalf("tail rune x %.2f with search, %.2f without: match shifted the line by %.2f DIPs", after, before, diff)
	}
}

func TestDragChipEndpointCopiesVisualWords(t *testing.T) {
	_, v := dragChipXs(t)
	if got, want := v.st.SelectionText(v.m), strings.TrimSpace(v.m.Lines(v.block)); got != want {
		t.Fatalf("after dragging to the end: copied %q, want %q", got, want)
	}
}

// TestSelectionNoJitterShot writes a chip line with the word selected so
// the highlight and the chip's glyph position can be checked by eye.
func TestSelectionNoJitterShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the selection screenshot")
	}
	v := newChipView(t)
	from, to := 7, runeLen("before code")
	v.st.SetSelection(selection.Point{Block: v.block, Offset: from}, selection.Point{Block: v.block, Offset: to})
	v.tt.Frame()
	writeShot(t, v.tt.Image(), "C:/tmp/selection-no-jitter.png")
	crop := testshot.Crop(v.tt.Image(), int(v.box.X)-8, int(v.box.Y)-8, int(v.box.W)+24, int(v.box.H)+24)
	writeShot(t, testshot.Scale3x(crop), "C:/tmp/selection-no-jitter-crop.png")
}
