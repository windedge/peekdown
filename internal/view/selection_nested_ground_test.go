package view

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/htmlx"
	"github.com/windedge/peekdown/internal/selection"
)

// nestedSelView selects the whole document and keeps the frames before
// and after the selection plus the leaves' hit texts: the same frames the
// user sees, so a run the build lost shows as no ground in the pixels.
type nestedSelView struct {
	m     *doc.Model
	st    *State
	tt    *ui.Tester
	ctx   *ui.Context
	base  *image.RGBA
	after *image.RGBA
}

func newNestedSelView(t *testing.T, src string, prepare func(c *ui.Context, st *State)) *nestedSelView {
	t.Helper()
	v := &nestedSelView{m: doc.New(src)}
	v.st = &State{AnchorOf: anchorsOf(v.m)}
	v.tt = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		v.ctx = c
		ScrollView(c, v.m, v.st)
		if prepare != nil {
			prepare(c, v.st)
		}
	}, 700, 400)
	v.tt.Frame()
	v.base = v.tt.Image()
	sel := selection.All(v.m)
	v.st.SetSelection(sel.Anchor, sel.Caret)
	v.tt.Frame()
	v.after = v.tt.Image()
	return v
}

// leafWithText finds the drawn leaf whose plain text contains want.
func (v *nestedSelView) leafWithText(t *testing.T, want string) int {
	t.Helper()
	for leaf, hit := range v.st.hitTexts {
		if strings.Contains(hit.text, want) {
			return leaf
		}
	}
	var all []string
	for _, hit := range v.st.hitTexts {
		all = append(all, hit.text)
	}
	t.Fatalf("no leaf matching %q in %v", want, all)
	return 0
}

// wantGround asserts a painted ground of at least a third of the sampled
// pixels: the antialiased edges and the caret row stay flat.
func wantGround(t *testing.T, share float64, total int, name string) {
	t.Helper()
	if total == 0 {
		t.Fatalf("%s: no pixels to sample", name)
	}
	if share < 0.3 {
		t.Fatalf("%s shows little selection ground: %.3f of %d", name, share, total)
	}
}

// tintedRanges returns the runs the spans dye themselves: the link
// pieces, whose ground the inline children paint over the draw.
func tintedRanges(spans []ui.Span) []spanRange {
	var out []spanRange
	at := 0
	open := -1
	for _, sp := range spans {
		if sp.Background != (ui.Color{}) {
			if open < 0 {
				open = at
			}
		} else if open >= 0 {
			out = append(out, spanRange{open, at})
			open = -1
		}
		at += runeLen(sp.Text)
	}
	if open >= 0 {
		out = append(out, spanRange{open, at})
	}
	return out
}

// leafGroundShare samples a nested prose leaf's pixels. The draw carves
// the links off its rectangles and hands their ground to the children's
// tinted spans, so the prose runs between the links prove the leaf's own
// rectangles and the tinted runs prove the children's.
func (v *nestedSelView) leafGroundShare(t *testing.T, name string, leaf int) {
	t.Helper()
	hit, ok := v.st.hitTexts[leaf]
	if !ok {
		t.Fatalf("no hit text for leaf %d", leaf)
	}
	box, ok := v.tt.Find(hit.text)
	if !ok {
		t.Fatalf("leaf %d's text %q not found among %v", leaf, hit.text, v.tt.Texts())
	}
	layout := ui.ShapeRichTextWith(hit.spans, hit.font, ui.TextShape{Width: box.W, Align: hit.align})
	if layout == nil {
		t.Fatalf("leaf %d: no layout", leaf)
	}
	sample := func(from, to int, what string) {
		t.Helper()
		r := layout.SelectionRects(ui.TextInputRange{
			Start: utf16Units(hit.text, from),
			End:   utf16Units(hit.text, to),
		})
		share, total := changedShare(v.base, v.after, box, r)
		t.Logf("%s %s [%d, %d): ground share %.3f of %d px", name, what, from, to, share, total)
		wantGround(t, share, total, what+" of the "+name)
	}
	from := 0
	for _, l := range tintedRanges(hit.spans) {
		if l.from > from {
			sample(from, l.from, "prose")
		}
		sample(l.from, l.to, "link ground")
		from = l.to
	}
	if n := runeLen(hit.text); n > from {
		sample(from, n, "prose")
	}
}

// monoGroundShare samples a code block's pixels over its text element's
// box: the selection covers the whole block, so the ground's rectangles
// must paint somewhere in it.
func (v *nestedSelView) monoGroundShare(t *testing.T, text string) (share float64, total int) {
	t.Helper()
	box, ok := v.tt.Find(text)
	if !ok {
		t.Fatalf("text %q not found among %v", text, v.tt.Texts())
	}
	share, total = changedShare(v.base, v.after, box,
		[]ui.Rect{{X: 0, Y: 0, W: box.W, H: box.H}})
	t.Logf("mono %q: ground share %.3f of %d px", text, share, total)
	return share, total
}

// bodySize is the body size the view renders paragraphs at.
func (v *nestedSelView) bodySize() float32 {
	if v.st.FontSize > 0 {
		return v.st.FontSize
	}
	return defaultBodySize
}

// TestSelectionGroundInNestedBlocks selects the whole document and
// samples the pixels of a quote's and a list's second paragraphs and of
// a code block: the paragraphs are the second pieces of their runs, and
// the code block sits in the document's one selection run past its first
// piece. The overlay's double shift emptied every piece but the first,
// so these painted no ground.
func TestSelectionGroundInNestedBlocks(t *testing.T) {
	src := "> a first quoted line\n>\n> quoted [link text](https://e.x) and prose after\n\n- first item plain\n- bullet [second link](https://e.y) tail prose\n\n```go\nx := 1\ny := 2\n```\n"
	v := newNestedSelView(t, src, nil)
	quote := v.leafWithText(t, "quoted link text")
	list := v.leafWithText(t, "bullet second link")
	// The shift only bites at off != 0: the paragraphs must sit past the
	// first piece of their runs.
	for name, leaf := range map[string]int{"quote": quote, "list": list} {
		if _, base := runBase(v.m, leaf); base == 0 {
			t.Fatalf("the %s leaf %d starts its run, want a nested offset", name, leaf)
		}
	}
	v.leafGroundShare(t, "quote paragraph", quote)
	v.leafGroundShare(t, "list paragraph", list)
	share, total := v.monoGroundShare(t, "x := 1\ny := 2")
	wantGround(t, share, total, "the code block")
}

// TestSelectionGroundInHTMLBlock selects the document and samples a
// quoted HTML paragraph's pixels: htmlNode overlays the block's piece of
// the quote's run at the block's base, the same shift the overlay lost
// once. The HTML paragraph records no hit text, so the test shapes the
// spans the way htmlNode does and names the frame element by its text.
func TestSelectionGroundInHTMLBlock(t *testing.T) {
	src := "> a first quoted line\n>\n> <div>\n> <p>HTML prose after a long run member</p>\n> </div>\n"
	// Blocks() only lists top-level blocks: find the quote, then its
	// leaves hold the HTML block.
	m := doc.New(src)
	var quote, html int
	for _, b := range m.Blocks() {
		if b.Kind == parser.Quote {
			quote = b.Index
			leaves := m.QuoteBlocks(quote)
			html = leaves[len(leaves)-1]
		}
	}
	if m.Block(html).Kind != parser.HTMLBlock {
		t.Fatalf("quote %d's last leaf %d is no HTML block", quote, html)
	}
	leaf, base := runBase(m, html)
	if leaf != quote || base <= 0 {
		t.Fatalf("runBase(%d) = %d, %d, want a nested offset in the quote's run", html, leaf, base)
	}
	const text = "HTML prose after a long run member"
	// htmlSeg reads the theme off the context: shape the spans inside the
	// frame, the way htmlNode does, then name the element by its text.
	var spans []ui.Span
	v := newNestedSelView(t, src, func(c *ui.Context, st *State) {
		if len(spans) > 0 {
			return
		}
		for _, n := range htmlx.Parse(m.Lines(html)) {
			if n.Kind == htmlx.Para {
				for _, seg := range n.Segs {
					spans = append(spans, st.htmlSeg(c, seg, n.Level))
				}
			}
		}
	})
	box, ok := v.tt.Find(text)
	if !ok {
		t.Fatalf("text %q not found among %v", text, v.tt.Texts())
	}
	if len(spans) == 0 || joinSpans(spans) != text {
		t.Fatalf("paragraph spans %v, want %q", spans, text)
	}
	layout := ui.ShapeRichTextWith(spans, ui.Font{Size: v.bodySize()}, ui.TextShape{Width: box.W, Align: ui.Start})
	if layout == nil {
		t.Fatal("no layout")
	}
	rects := layout.SelectionRects(ui.TextInputRange{Start: 0, End: utf16Units(text, runeLen(text))})
	share, total := changedShare(v.base, v.after, box, rects)
	t.Logf("html %q: ground share %.3f of %d px", text, share, total)
	wantGround(t, share, total, "the HTML paragraph")
}
