package view

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
)

// TestChipSelectionHit shapes the drawn spans to find the caret, then asks
// the hit path for that same point: a plain-text shaping drifts past the
// chip and answers a later rune.
func TestChipSelectionHit(t *testing.T) {
	const src = "Call `proxy(` first then signal({ done.\n"
	for _, scale := range []float32{1, 1.25} {
		t.Run(strings.ReplaceAll(fmt.Sprint(scale), ".", "_"), func(t *testing.T) {
			m := doc.New(src)
			st := &State{AnchorOf: anchorsOf(m)}
			block := m.Blocks()[0].Index
			var ctx *ui.Context
			var spans []ui.Span
			var font ui.Font
			tt := ui.NewTester(func(c *ui.Context) {
				c.DisableAnimations()
				ctx = c
				ScrollView(c, m, st)
				tk := st.tokens(c)
				spans = st.spans(c, m, block, style{size: tk.body, weight: 400, color: tk.text})
				font = ui.Font{Family: tk.sans, Features: "tnum"}
			}, 1600, 1000)
			tt.SetScale(scale)
			tt.Frame()

			text := joinSpans(spans)
			if text != runText(m, block) {
				t.Fatalf("spans text %q, run text %q", text, runText(m, block))
			}
			r, ok := tt.Find(text)
			if !ok {
				t.Fatalf("texts %v: %q not found", tt.Texts(), text)
			}
			layout := ui.ShapeRichText(spans, font, r.W)
			x := r.X + layout.Caret(11).X
			endX := r.X + layout.Caret(17).X
			y := r.Y + r.H/2
			list := st.List.Handle.Bounds(ctx)
			p, ok := st.pointAt(m, ui.InputEvent{X: x - list.X, Y: y - list.Y}, true)
			if !ok || p.Block != block || p.Offset != 11 {
				t.Fatalf("scale %v: point at caret 11 = (%d,%d), ok=%t, want (%d,11)", scale, p.Block, p.Offset, ok, block)
			}
			dragFromTo(tt, x, y, endX, y)
			if got := st.SelectionText(m); !strings.HasPrefix(got, " first") {
				t.Fatalf("scale %v: selection %q, want a prefix of \" first\"", scale, got)
			}
		})
	}
}

// TestChipSelectionShot draws a selection that starts just after a chip,
// so the highlight's left edge can be compared with the click point.
func TestChipSelectionShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the chip selection screenshot")
	}
	src := "Call `proxy({})` / `signal({})` 和 signal.ref() 再 `signal.ref()` 收尾.\n"
	m := doc.New(src)
	st := &State{AnchorOf: anchorsOf(m)}
	block := m.Blocks()[0].Index
	var spans []ui.Span
	var font ui.Font
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, st)
		tk := st.tokens(c)
		spans = st.spans(c, m, block, style{size: tk.body, weight: 400, color: tk.text})
		font = ui.Font{Family: tk.sans, Features: "tnum"}
	}, 1600, 400)
	tt.Frame()
	text := joinSpans(spans)
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("texts %v: %q not found", tt.Texts(), text)
	}
	layout := ui.ShapeRichText(spans, font, r.W)
	from := runeLen("Call proxy({}) / ")
	to := from + runeLen("signal({}) 和 ")
	x, endX := r.X+layout.Caret(from).X, r.X+layout.Caret(to).X
	y := r.Y + r.H/2
	dragFromTo(tt, x, y, endX, y)
	tt.Frame()
	writeShot(t, tt.Image(), "C:/tmp/selection-chip-fixed.png")
}
