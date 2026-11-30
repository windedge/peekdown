package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
)

// selectAllState renders src with selection.All's selection and returns
// the highlight segments of the block whose text holds want. The lookup
// follows the view's two draw paths: a nested leaf's index hits RunAt
// (a quote's paragraph, a table cell) and its run holds the host block's
// text; a top-level paragraph's leaf is the block itself and RunAt
// misses, so the block's own text decides.
func selectAllState(t *testing.T, src, want string) ([]segment, ui.Color) {
	t.Helper()
	m := doc.New(src)
	st := &State{AnchorOf: anchorsOf(m)}
	sel := selection.All(m)
	st.SetSelection(sel.Anchor, sel.Caret)
	if !st.HasSelection() {
		t.Fatalf("selection.All on %q left nothing selected", src)
	}
	var segs []segment
	var theme ui.Color
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		theme = c.Theme().Selection
		// Nested leaves push the block indices past Len, so scan past it
		// and let misses fall through to the block's own text.
		for b := 0; b < m.Len()+64; b++ {
			if run, _ := m.RunAt(b); run != nil && strings.Contains(run.Text, want) {
				segs = st.overlaySegments(c, m, b, st.spans(c, m, b, style{}))
				return
			}
			if strings.Contains(blockText(m, b), want) {
				segs = st.overlaySegments(c, m, b, st.spans(c, m, b, style{}))
				return
			}
		}
	}, 640, 400)
	tt.Frame()
	if len(segs) == 0 {
		t.Fatalf("%q: no block holds %q", src, want)
	}
	return segs, theme
}

// blockText returns the text the view typesets for block b: a
// paragraph's or heading's plain text, or a source-like block's lines.
func blockText(m *doc.Model, b int) string {
	if run := m.Plain(b); strings.TrimSpace(run) != "" {
		return run
	}
	return strings.Trim(m.Lines(b), "\n")
}

func coveredRunes(segs []segment) int {
	n := 0
	for _, s := range segs {
		n += s.to - s.from
	}
	return n
}

// Select All must light every run between the endpoints, not only the one
// block that holds both: the highlight is per block's run, and a doc-wide
// selection spans many.
func TestSelectAllHighlightsEveryBlock(t *testing.T) {
	segs, _ := selectAllState(t, "# Head\n\nFirst para alpha\n\nSecond para beta\n\n```\ncode line\n```\n", "Second para beta")
	if got, want := coveredRunes(segs), runeLen("Second para beta"); got != want {
		t.Fatalf("second paragraph highlighted %d runes, want %d", got, want)
	}
}

// An endpoint inside a nested block (a quote's paragraph) still colors
// the middle blocks' runs whole.
func TestSelectAllHighlightsQuoteRuns(t *testing.T) {
	segs, _ := selectAllState(t, "# Head\n\n> quoted alpha\n\nSecond para beta\n", "quoted alpha")
	if got, want := coveredRunes(segs), runeLen("quoted alpha"); got != want {
		t.Fatalf("quote run highlighted %d runes, want %d", got, want)
	}
}

// A middle block sits wholly in the selection: every rune of its text
// is highlighted, not only the first stretch the endpoints once covered.
func TestSelectAllCoversMiddleBlocksWholly(t *testing.T) {
	src := "# Head\n\nFirst para alpha\n\nSecond para beta\n\n```\ncode line\n```\n"
	segs, theme := selectAllState(t, src, "Second para beta")
	if got, want := coveredRunes(segs), runeLen("Second para beta"); got != want {
		t.Fatalf("middle block highlighted %d of %d runes", got, want)
	}
	for _, s := range segs {
		if _, bg := s.color(ui.LightTheme()); bg != theme {
			t.Fatalf("segment %v draws with %v, want the selection's %v", s, bg, theme)
		}
	}
}
