package view

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
)

// containerView keeps the committed frame's context with the tester, so a
// test can read the drawn leaf boxes and turn them into pointer positions.
type containerView struct {
	m   *doc.Model
	st  *State
	tt  *ui.Tester
	ctx *ui.Context
}

func newContainerView(t *testing.T, src string, w, h int, scale float32) *containerView {
	t.Helper()
	v := &containerView{m: doc.New(src)}
	v.st = &State{AnchorOf: anchorsOf(v.m)}
	v.tt = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		v.ctx = c
		ScrollView(c, v.m, v.st)
	}, w, h)
	v.tt.SetScale(scale)
	v.tt.Frame()
	return v
}

func scaleNames() []float32 { return []float32{1, 1.25} }

func scaleName(scale float32) string { return strings.ReplaceAll(fmt.Sprint(scale), ".", "_") }

// leafPoint shapes the leaf's own spans at the box the frame drew them in:
// the marker, the quote bar, the cell padding and the alignment are all in
// that box, so the caret is where the reader sees it.
func (v *containerView) leafPoint(t *testing.T, leaf, caret int, align ui.Align) ui.Point {
	t.Helper()
	hit, ok := v.st.hitTexts[leaf]
	if !ok {
		t.Fatalf("no hit text for leaf %d in %v", leaf, v.st.hitTexts)
	}
	box, ok := v.tt.Find(hit.text)
	if !ok {
		t.Fatalf("texts %v: leaf %d's %q not found", v.tt.Texts(), leaf, hit.text)
	}
	layout := ui.ShapeRichTextWith(hit.spans, hit.font, ui.TextShape{Width: box.W, Align: align})
	if layout == nil {
		t.Fatalf("leaf %d shaped to nothing", leaf)
	}
	r := layout.Caret(caret)
	// Half a DIP past the caret's edge: exactly on it can snap to the
	// previous grapheme, as a right-aligned line's first caret does.
	x := min(box.X+r.X+0.5, box.X+box.W-0.5)
	return ui.Point{X: x, Y: box.Y + r.Y + r.H/2}
}

func (v *containerView) hitAt(x, y float32) (selection.Point, bool) {
	list := v.st.List.Handle.Bounds(v.ctx)
	return v.st.pointAt(v.m, ui.InputEvent{X: x - list.X, Y: y - list.Y}, true)
}

// assertLeafHit asks for the caret the frame drew and checks both the
// block and the rune offset the selection will address.
func (v *containerView) assertLeafHit(t *testing.T, top, leaf, caret int, align ui.Align) {
	t.Helper()
	p := v.leafPoint(t, leaf, caret, align)
	want := caret
	if run, base := v.m.RunAt(leaf); run != nil {
		want += base
	} else {
		t.Fatalf("leaf %d has no run", leaf)
	}
	got, ok := v.hitAt(p.X, p.Y)
	if !ok || got.Block != top || got.Offset != want {
		t.Fatalf("point %v: hit (%d,%d) ok=%t, want (%d,%d)", p, got.Block, got.Offset, ok, top, want)
	}
}

func listLeaves(m *doc.Model, top int) []int {
	var out []int
	for _, item := range m.ListItems(top) {
		for j := range m.Children(item.Index) {
			switch m.Block(j).Kind {
			case parser.List:
				out = append(out, listLeaves(m, j)...)
			default:
				out = append(out, j)
			}
		}
	}
	return out
}

func TestSelectionHitListLeaves(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"bullet", "- item `code` tail\n"},
		{"ordered", "1. item `code` tail\n"},
		{"ordered wide marker", "100. item `code` tail\n"},
		{"task", "- [ ] item `code` tail\n"},
		{"nested", "- outer `code` one\n  - inner `code` two\n"},
	}
	for _, scale := range scaleNames() {
		for _, tc := range cases {
			t.Run(tc.name+"/"+scaleName(scale), func(t *testing.T) {
				v := newContainerView(t, tc.src, 800, 600, scale)
				top := v.m.Blocks()[0].Index
				leaves := listLeaves(v.m, top)
				if len(leaves) == 0 {
					t.Fatal("the list has no text leaves")
				}
				for _, leaf := range leaves {
					text := joinSpans(v.st.hitTexts[leaf].spans)
					for _, at := range []int{0, 3, runeLen(text) / 2, runeLen(text)} {
						v.assertLeafHit(t, top, leaf, at, ui.Start)
					}
				}
			})
		}
	}
}

func TestSelectionHitWrappedListItem(t *testing.T) {
	src := "- " + strings.Repeat("alpha beta gamma delta ", 10) + "`chip` end\n"
	for _, scale := range scaleNames() {
		t.Run(scaleName(scale), func(t *testing.T) {
			v := newContainerView(t, src, 420, 600, scale)
			top := v.m.Blocks()[0].Index
			leaf := listLeaves(v.m, top)[0]
			hit := v.st.hitTexts[leaf]
			box, ok := v.tt.Find(hit.text)
			if !ok {
				t.Fatalf("leaf text not found: %q", hit.text)
			}
			layout := ui.ShapeRichTextWith(hit.spans, hit.font, ui.TextShape{Width: box.W})
			lines := layout.Lines()
			if len(lines) < 2 {
				t.Fatalf("the item did not wrap: %d lines", len(lines))
			}
			for _, line := range lines[1:] {
				for _, u16 := range []int{line.Start, (line.Start + line.End) / 2} {
					v.assertLeafHit(t, top, leaf, runeOffset(hit.text, u16), ui.Start)
				}
			}
		})
	}
}

func TestSelectionHitQuoteAndFootnote(t *testing.T) {
	src := "> quoted `code` line\n\nCiting[^n].\n\n[^n]: note `code` line\n"
	for _, scale := range scaleNames() {
		t.Run(scaleName(scale), func(t *testing.T) {
			v := newContainerView(t, src, 800, 600, scale)
			for _, b := range v.m.Blocks() {
				var leaves []int
				switch b.Kind {
				case parser.Quote:
					leaves = v.m.QuoteBlocks(b.Index)
				case parser.FootnoteDefinition:
					for j := range v.m.Children(b.Index) {
						leaves = append(leaves, j)
					}
				}
				for _, leaf := range leaves {
					text := joinSpans(v.st.hitTexts[leaf].spans)
					for _, at := range []int{0, 4, runeLen(text)} {
						v.assertLeafHit(t, b.Index, leaf, at, ui.Start)
					}
				}
			}
		})
	}
}

func TestSelectionHitTableCells(t *testing.T) {
	src := "| Left | Center | Right |\n|:-----|:------:|------:|\n| aaa `c1` zz | bbb `c2` zz | ccc `c3` zz |\n"
	for _, scale := range scaleNames() {
		t.Run(scaleName(scale), func(t *testing.T) {
			v := newContainerView(t, src, 900, 600, scale)
			top := v.m.Blocks()[0].Index
			row := v.m.TableRows(top)[1]
			cells := v.m.TableCells(row)
			for k, cell := range cells {
				text := joinSpans(v.st.hitTexts[cell].spans)
				for _, at := range []int{0, 2, runeLen(text) / 2, runeLen(text)} {
					v.assertLeafHit(t, top, cell, at, columnAlign(v.m.Block(top).Align, k))
				}
			}
		})
	}
}

func TestSelectionHitCellGapFallsBack(t *testing.T) {
	src := "| Left | Right |\n|---|---|\n| first cell | second cell |\n"
	for _, scale := range scaleNames() {
		t.Run(scaleName(scale), func(t *testing.T) {
			v := newContainerView(t, src, 900, 600, scale)
			top := v.m.Blocks()[0].Index
			cells := v.m.TableCells(v.m.TableRows(top)[1])
			a, ok := v.tt.Find(v.st.hitTexts[cells[0]].text)
			if !ok {
				t.Fatal("the first cell's text was not drawn")
			}
			b, ok := v.tt.Find(v.st.hitTexts[cells[1]].text)
			if !ok {
				t.Fatal("the second cell's text was not drawn")
			}
			x := (a.X + a.W + b.X) / 2
			y := a.Y + a.H/2
			got, ok := v.hitAt(x, y)
			want := runeLen(v.st.hitTexts[cells[0]].text)
			if run, base := v.m.RunAt(cells[0]); run != nil {
				want += base
			}
			if !ok || got.Block != top || got.Offset != want {
				t.Fatalf("gap point %v: hit (%d,%d) ok=%t, want (%d,%d)", ui.Point{X: x, Y: y}, got.Block, got.Offset, ok, top, want)
			}
		})
	}
}

func TestSelectionDragAcrossLeaves(t *testing.T) {
	src := "- alpha `code` beta\n\nOutside tail.\n"
	for _, scale := range scaleNames() {
		t.Run(scaleName(scale), func(t *testing.T) {
			v := newContainerView(t, src, 800, 600, scale)
			listBlock, paraBlock := v.m.Blocks()[0].Index, v.m.Blocks()[1].Index
			leaf := listLeaves(v.m, listBlock)[0]
			from := v.leafPoint(t, leaf, 2, ui.Start)
			to := v.leafPoint(t, paraBlock, 5, ui.Start)
			dragFromTo(v.tt, from.X, from.Y, to.X, to.Y)
			anchor, caret := v.st.Selection.start, v.st.Selection.end
			wantAnchor := 2
			if run, base := v.m.RunAt(leaf); run != nil {
				wantAnchor += base
			}
			if anchor.Block != listBlock || anchor.Offset != wantAnchor || caret.Block != paraBlock || caret.Offset != 5 {
				t.Fatalf("drag: anchor (%d,%d), caret (%d,%d); want (%d,%d), (%d,%d)",
					anchor.Block, anchor.Offset, caret.Block, caret.Offset, listBlock, wantAnchor, paraBlock, 5)
			}
		})
	}
}

func TestSelectionPartialCopyOfContainerLeaves(t *testing.T) {
	src := "- before `code` after\n- middle `chip` text\n- last line\n"
	m := doc.New(src)
	st := &State{}
	top := m.Blocks()[0].Index
	run := m.RunOf(top)
	if run == nil {
		t.Fatal("the list has no run")
	}
	st.SetSelection(selection.Point{Block: top, Offset: 6}, selection.Point{Block: top, Offset: runeLen(run.Text)})
	got := st.SelectionText(m)
	if strings.Contains(got, "`") {
		t.Fatalf("partial copy kept source backticks: %q", got)
	}
	if !strings.Contains(got, "chip") {
		t.Fatalf("partial copy lost the middle leaf: %q", got)
	}
}

func TestContainerLeafHandlesReused(t *testing.T) {
	v := newContainerView(t, "- one `code`\n- two\n\nAfter.\n", 800, 600, 1)
	before := len(v.st.linkParaHandles)
	if before == 0 {
		t.Fatal("no leaf handles were bound")
	}
	snapshot := make(map[leafKey]*ui.Handle, before)
	for leaf, h := range v.st.linkParaHandles {
		snapshot[leaf] = h
	}
	for range 10 {
		v.tt.Frame()
		if len(v.st.linkParaHandles) != before {
			t.Fatalf("leaf handles grew to %d, want %d", len(v.st.linkParaHandles), before)
		}
		for leaf, h := range snapshot {
			if v.st.linkParaHandles[leaf] != h {
				t.Fatalf("leaf %d got a new handle after a rebuild", leaf)
			}
		}
	}
	if err := v.m.Set("- replaced\n\nAfter.\n"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	v.st.Handler(v.m)(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	if len(v.st.linkParaHandles) != before {
		t.Fatalf("reload cleared or grew leaf handles: %d, want %d", len(v.st.linkParaHandles), before)
	}
	v.tt.Frame()
	newLeaves := 0
	for leaf, hit := range v.st.hitTexts {
		if _, ok := snapshot[leafKey{top: hit.top, leaf: leaf}]; !ok {
			newLeaves++
		}
	}
	if cap := before + newLeaves; len(v.st.linkParaHandles) > cap {
		t.Fatalf("reload grew leaf handles to %d, cap %d", len(v.st.linkParaHandles), cap)
	}
	for leaf, h := range snapshot {
		if v.st.linkParaHandles[leaf] != h {
			t.Fatalf("leaf %d got a new handle after reload", leaf)
		}
	}
}

// TestContainerSelectionShot draws a list selection that starts after a
// chip, so the highlight's left edge can be checked against the click.
func TestContainerSelectionShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the container selection screenshot")
	}
	v := newContainerView(t, "- Call `proxy({})` then `signal({})` and finish.\n- Second item after the first.\n", 900, 400, 1)
	top := v.m.Blocks()[0].Index
	leaf := listLeaves(v.m, top)[0]
	from := v.leafPoint(t, leaf, runeLen("Call proxy({}) "), ui.Start)
	to := v.leafPoint(t, leaf, runeLen("Call proxy({}) then signal({}) "), ui.Start)
	dragFromTo(v.tt, from.X, from.Y, to.X, to.Y)
	v.tt.Frame()
	writeShot(t, v.tt.Image(), "C:/tmp/selection-container-fixed.png")
}
