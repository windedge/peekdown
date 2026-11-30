package view

import (
	"image"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
)

func pixelRGB(img image.Image, x, y int) [3]int {
	r, g, b, _ := img.At(x, y).RGBA()
	return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
}

func nearColor(a, b [3]int, slack int) bool {
	for i := range a {
		if a[i] < b[i]-slack || a[i] > b[i]+slack {
			return false
		}
	}
	return true
}

func runeIndex(text, part string) int {
	return runeLen(text[:strings.Index(text, part)])
}

// TestSelectedChipUsesSelectionColor checks both the span a chip is drawn
// with and the page pixel it leaves behind: the selected chip must read as
// the same selection as the plain text beside it.
func TestSelectedChipUsesSelectionColor(t *testing.T) {
	v := newChipView(t)
	layout := v.layout(v.spans)
	chipRange := ui.TextInputRange{Start: utf16Units(v.text, 7), End: utf16Units(v.text, 11)}
	q := layout.SelectionRects(chipRange)[0]
	// The left padding of the chip is ground, never a glyph.
	x, y := int(v.box.X+q.X-2), int(v.box.Y+q.Y+q.H/2)
	base := pixelRGB(v.tt.Image(), x, y)
	panel := codePanelBackground(v.theme)
	if want := [3]int{int(panel.R), int(panel.G), int(panel.B)}; !nearColor(base, want, 2) {
		t.Fatalf("unselected chip pixel %v, want the chip ground %v", base, want)
	}
	if got := v.spans[1].Background; got != panel {
		t.Fatalf("unselected chip span ground %v, want %v", got, panel)
	}

	v.st.SetSelection(selection.Point{Block: v.block, Offset: 7}, selection.Point{Block: v.block, Offset: 11})
	v.tt.Frame()
	got := pixelRGB(v.tt.Image(), x, y)
	if v.spans[1].Background != v.theme.Selection {
		t.Fatalf("selected chip span ground %v, want %v", v.spans[1].Background, v.theme.Selection)
	}

	from := runeIndex(v.text, "after")
	v.st.SetSelection(selection.Point{Block: v.block, Offset: from}, selection.Point{Block: v.block, Offset: from + 5})
	v.tt.Frame()
	plain := layout.SelectionRects(ui.TextInputRange{Start: utf16Units(v.text, from), End: utf16Units(v.text, from+5)})[0]
	want := pixelRGB(v.tt.Image(), int(v.box.X+plain.X+2), int(v.box.Y+plain.Y+plain.H-2))
	if !nearColor(got, want, 2) {
		t.Fatalf("selected chip pixel %v, want the plain text selection %v", got, want)
	}
}

// TestSearchTintOnChip checks that a chip covered by a search match uses
// the match's ground, with the current match and the selection outranking
// it as they do on plain text.
func TestSearchTintOnChip(t *testing.T) {
	v := newChipView(t)
	v.m.SetSearch("code", doc.SearchOptions{})
	v.m.Current = 0
	v.tt.Frame()
	if len(v.st.Matches) == 0 {
		t.Fatal("search found no chip")
	}
	if got := v.spans[1].Background; got != v.theme.Accent {
		t.Fatalf("current match chip ground %v, want %v", got, v.theme.Accent)
	}
	v.m.Current = -1
	v.tt.Frame()
	if got := v.spans[1].Background; got != v.theme.Focus {
		t.Fatalf("match chip ground %v, want %v", got, v.theme.Focus)
	}
	v.st.SetSelection(selection.Point{Block: v.block, Offset: 7}, selection.Point{Block: v.block, Offset: 11})
	v.tt.Frame()
	if got := v.spans[1].Background; got != v.theme.Selection {
		t.Fatalf("chip under both selection and match %v, want %v", got, v.theme.Selection)
	}
}

// TestChipSelectionColorShot draws three chips with a drag over two of
// them and plain prose, for a human comparison of their selection colors.
func TestChipSelectionColorShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the chip selection color screenshot")
	}
	src := "Call `omni_print` and `omni_report` with `token` plus plain prose.\n"
	m := doc.New(src)
	st := &State{AnchorOf: anchorsOf(m)}
	block := m.Blocks()[0].Index
	var spans []ui.Span
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, st)
		tk := st.tokens(c)
		spans = st.spans(c, m, block, style{size: tk.body, weight: 400, color: tk.text})
	}, 900, 300)
	tt.Frame()
	text := joinSpans(spans)
	from, to := runeIndex(text, "omni_print"), runeIndex(text, "token")
	st.SetSelection(selection.Point{Block: block, Offset: from}, selection.Point{Block: block, Offset: to})
	tt.Frame()
	if got := spans[1].Background; got != ui.LightTheme().Selection {
		t.Fatalf("first chip ground %v, want %v", got, ui.LightTheme().Selection)
	}
	if got := spans[5].Background; got != codePanelBackground(ui.LightTheme()) {
		t.Fatalf("third chip ground %v, want %v", got, codePanelBackground(ui.LightTheme()))
	}
	writeShot(t, tt.Image(), "C:/tmp/chip-selection-color.png")
}
