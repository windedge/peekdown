package view

import (
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/selection"
)

const sample = `# Title

Alpha beta gamma delta.

` + "```go" + `
x := 1
y := 22
` + "```" + `

- one
- two

| a | b |
|---|---|
| 1 | 2 |

> quoted

![img](picture.png)
`

func render(t *testing.T, src string) (*doc.Model, *ui.Tester, *State) {
	t.Helper()
	m := doc.New(src)
	state := &State{AnchorOf: anchorsOf(m)}
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ui.List(c, &state.List, m.Len(), func(r int) {
			Render(c, m, state, m.RowBlock(r).Index)
		})
	}, 640, 400)
	return m, tt, state
}

func texts(tt *ui.Tester) []string { return tt.Texts() }

func has(tt *ui.Tester, want string) bool {
	for _, s := range tt.Texts() {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

func TestViewShowsEveryBlockKind(t *testing.T) {
	m, tt, _ := render(t, sample)
	for _, want := range []string{
		"Title",
		"Alpha beta gamma delta.",
		"x := 1",
		"y := 22",
		"one",
		"two",
	} {
		if !has(tt, want) {
			t.Fatalf("texts %v: want %q", texts(tt), want)
		}
	}
	if m.Len() != 7 {
		t.Fatalf("%d blocks, want 7 (title, text, code, one list, table, quote, image)", m.Len())
	}
	// The rest is below the window: the list builds it as it scrolls there.
	_, tt2, state2 := render(t, sample)
	state2.List.ScrollToEnd()
	tt2.Frame()
	for _, want := range []string{"a", "b", "quoted", "img"} {
		if !has(tt2, want) {
			t.Fatalf("texts %v after the end: want %q", texts(tt2), want)
		}
	}
	_ = m
}

func TestImageParagraphShowsAlt(t *testing.T) {
	_, tt, state := render(t, sample)
	state.List.ScrollToEnd()
	tt.Frame()
	if !has(tt, "img") {
		t.Fatalf("texts %v: want the image description", texts(tt))
	}
}

func TestHeadingRoleAndLevel(t *testing.T) {
	m := doc.New("# H1\n\n## H2\n\n### H3\n")
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ui.List(c, &state.List, m.Len(), func(r int) {
			Render(c, m, &state, m.RowBlock(r).Index)
		})
	}, 400, 300)
	if !tt.HasText("H1") || !tt.HasText("H2") {
		t.Fatalf("texts %v", tt.Texts())
	}
	state.List.ScrollToEnd()
	tt.Frame()
	if !tt.HasText("H3") {
		t.Fatalf("texts %v after the end", tt.Texts())
	}
}

func TestCodeTokensGetColors(t *testing.T) {
	m := doc.New("```go\n// hello\nx := 1\n```\n")
	b := m.Blocks()[0]
	if m.Language(b.Index) != "go" {
		t.Fatalf("language %q", m.Language(b.Index))
	}
	lang := editor.LanguageNamed("go")
	if lang == nil || lang.Tokenizer == nil {
		t.Skip("no go tokenizer")
	}
	toks, _ := lang.Tokenizer.Tokenize("// hello", 0, nil)
	if len(toks) == 0 {
		t.Fatal("no tokens")
	}
	ct := editor.DefaultTheme(ui.LightTheme())
	if ct.TokenColor(toks[0].Kind) == (ui.Color{}) {
		t.Fatalf("token color of %v", toks[0].Kind)
	}
	_ = parser.Default
}

func TestScrollViewScrolls(t *testing.T) {
	long := "# Long\n\n" + strings.Repeat("A paragraph of filler text.\n\n", 60)
	m := doc.New(long)
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 400, 300)
	tt.Frame()
	// The list's row numbers do not depend on the fonts' metrics, the
	// heights the rows measure do, so the test reads the place, not the
	// texts: the first frame shows the top, scrolling to the end shows
	// the last row there.
	first, _ := state.List.Visible()
	if first != 0 {
		t.Fatalf("first row %d of a fresh view, want 0", first)
	}
	last := m.Len() - 1
	state.List.ScrollToEnd()
	tt.Frame()
	if got, end := state.List.Visible(); got <= first && end <= last {
		t.Fatalf("visible rows %d..%d after the end: the view did not scroll down", got, end)
	}
	if !state.List.AtEnd() {
		t.Fatalf("the end is out of view after ScrollToEnd")
	}
}

func TestScrollViewAnchor(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Top\n\n")
	for i := range 40 {
		b.WriteString("Filler paragraph number ")
		b.WriteString(strings.Repeat("x", i%7))
		b.WriteString(".\n\n")
	}
	b.WriteString("# Target\n\nEnd text.\n")
	m := doc.New(b.String())
	state := &State{}
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, state)
	}, 400, 300)
	state.Anchor = "target"
	tt.Frame()
	if !has(tt, "Target") {
		t.Fatalf("texts %v: the target is not in view", texts(tt))
	}
	// The same anchor again without a version bump does not ask the list
	// again: the anchor was consumed the first time.
	state.Anchor = "target"
	tt.Frame()
	if !has(tt, "Target") {
		t.Fatalf("texts %v: the target left the view", texts(tt))
	}
	state.AnchorVersion++
	tt.Frame()
	if !has(tt, "Target") {
		t.Fatalf("texts %v: a new version did not scroll back", texts(tt))
	}
}

// TestScrollTargetBlockScrolls walks the search's scroll target: a new
// block scrolls into view and is consumed, a repeated one does not
// scroll again, a new value does.
func TestScrollTargetBlockScrolls(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Top\n\n")
	for i := range 40 {
		b.WriteString("Paragraph number ")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(" of filler.\n\n")
	}
	b.WriteString("Target paragraph at the end.\n")
	m := doc.New(b.String())
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 400, 300)
	tt.Frame()
	if first, _ := state.List.Visible(); first != 0 {
		t.Fatalf("first row %d of a fresh view, want 0", first)
	}
	last := m.Blocks()[m.Len()-1].Index
	state.ScrollTargetBlock = last
	tt.Frame()
	if state.scrollTargetDone != last {
		t.Fatalf("scrollTargetDone = %d, want the consumed %d", state.scrollTargetDone, last)
	}
	if !has(tt, "Target paragraph") {
		t.Fatalf("texts %v: the target is not in view", texts(tt))
	}

	// The same value again leaves the view where the user scrolled it.
	state.List.ScrollTo(0, ui.Start)
	tt.Frame()
	state.ScrollTargetBlock = last
	tt.Frame()
	if first, _ := state.List.Visible(); first != 0 {
		t.Fatalf("a repeated target scrolled again: first row %d", first)
	}

	// A new value scrolls once more.
	state.ScrollTargetBlock = 0
	tt.Frame()
	if state.scrollTargetDone != 0 {
		t.Fatalf("scrollTargetDone = %d, want 0", state.scrollTargetDone)
	}
	if first, _ := state.List.Visible(); first != 0 {
		t.Fatalf("first row %d after scrolling to the top, want 0", first)
	}
}

func TestAnchorOfModel(t *testing.T) {
	m := doc.New("# One\n\n## One\n")
	var state State
	ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 300, 200)
	if state.AnchorOf == nil {
		t.Fatal("AnchorOf was not set")
	}
	blocks := m.Blocks()
	if got := state.AnchorOf(blocks[0].Index); got != "one" {
		t.Fatalf("AnchorOf(first) = %q", got)
	}
	if got := state.AnchorOf(blocks[1].Index); got != "one-1" {
		t.Fatalf("AnchorOf(second) = %q", got)
	}
}

// TestSelectionLeavesSpansWhole pins the fix: a selection crossing a
// chip must not duplicate the chip's padding by splitting its span.
func TestSelectionLeavesSpansWhole(t *testing.T) {
	m := doc.New("before `code` after\n")
	block := m.Blocks()[0].Index
	var st State
	var plain, selected []ui.Span
	var segs []segment
	var theme *ui.Theme
	_ = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		theme = c.Theme()
		tk := st.tokens(c)
		s := style{size: tk.body, weight: 400, color: tk.text}
		plain = st.spans(c, m, block, s)
		st.SetSelection(selection.Point{Block: block, Offset: 7}, selection.Point{Block: block, Offset: 9})
		selected = st.spans(c, m, block, s)
		segs = st.overlaySegments(c, m, block, selected)
	}, 600, 300)
	if len(selected) != len(plain) {
		t.Fatalf("selected spans %v, want the untouched %v", selected, plain)
	}
	for i := range plain {
		want, got := plain[i], selected[i]
		want.Background, got.Background = ui.Color{}, ui.Color{}
		if got != want {
			t.Fatalf("span %d changed: %v, want %v", i, got, want)
		}
	}
	if len(segs) != 1 || segs[0] != (segment{7, 9, cutSelection}) {
		t.Fatalf("selection segments %v, want 7..9", segs)
	}
	if plain[1].Background != codePanelBackground(theme) {
		t.Fatalf("unselected chip ground %v, want %v", plain[1].Background, codePanelBackground(theme))
	}
	if selected[1].Background != theme.Selection {
		t.Fatalf("selected chip ground %v, want the selection %v", selected[1].Background, theme.Selection)
	}
}

func TestCodeBlockTokenColors(t *testing.T) {
	lang := editor.LanguageNamed("go")
	if lang == nil || lang.Tokenizer == nil {
		t.Skip("no go tokenizer")
	}
	toks, _ := lang.Tokenizer.Tokenize("// hello", 0, nil)
	if len(toks) == 0 {
		t.Fatal("no tokens")
	}
	ct := editor.DefaultTheme(ui.LightTheme())
	base := ui.LightTheme().Text
	spans := codeSpans("// hello", toks, ct, base)
	if len(spans) == 0 {
		t.Fatal("no spans")
	}
	want := ct.TokenColor(editor.TokenComment)
	var found bool
	for _, sp := range spans {
		if sp.Text == "" {
			t.Fatalf("empty span among %v", spans)
		}
		if sp.Text == "// hello" && sp.Color == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("no span %q in %v with the comment color %v", "// hello", spans, want)
	}
}

// TestLayoutCacheInvalidatedBySet renders doc A, fills the layout cache
// through a pointer hit, then Sets doc B: the handler's press sees the
// version and drops the cache and the selection, which named blocks of
// the older document.
func TestLayoutCacheInvalidatedBySet(t *testing.T) {
	m := doc.New("Alpha beta gamma.")
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 400, 300)
	tt.Frame()
	x, y := findText(t, tt, "Alpha", false)
	tt.Press(x, y)
	tt.Release(x, y)
	if len(state.layouts) == 0 || !state.Selection.set {
		t.Fatalf("layouts %v, selection %v: the hit filled neither", state.layouts, state.Selection.set)
	}
	old := state.layouts[layoutKey{block: m.Blocks()[0].Index, width: 400, size: 15}]
	m.Set("Completely different text here.")
	// The next press drops the stale cache and the old selection, then
	// refills the cache from the new document in the same event.
	state.Handler(m)(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	for key, e := range state.layouts {
		if e == old {
			t.Fatalf("stale entry %v survived the new document", key)
		}
	}
	if p := state.Selection.start; state.Selection.set && p.Block != m.Blocks()[0].Index {
		t.Fatalf("selection %+v points outside the new document", state.Selection)
	}
	// The refilled entry shapes the new text: a layout carries no text,
	// so compare the width it reports against a fresh shaping.
	var entry *textLayout
	for key, e := range state.layouts {
		if key.block == m.Blocks()[0].Index {
			entry = e
		}
	}
	if entry == nil {
		t.Fatalf("no entry for block %d in %v", m.Blocks()[0].Index, state.layouts)
	}
	w, _ := ui.ShapeText(m.Plain(m.Blocks()[0].Index), ui.Font{Size: 15}, 10000).Size()
	if cw, _ := entry.layout.Size(); cw != w {
		t.Fatalf("cached layout width %v, want %v for the new text", cw, w)
	}
}

// TestLayoutUsesHeadingSize checks the cache keys by font size: a
// heading's shaped layout takes its level's size, a paragraph's the
// body's 15, so hit testing reshapes at what the row draws.
func TestLayoutUsesHeadingSize(t *testing.T) {
	m := doc.New("# Title\n\nBody text here.\n")
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 400, 300)
	tt.Frame()
	x, y := findText(t, tt, "Title", false)
	tt.Press(x, y)
	tt.Release(x, y)
	x2, y2 := findText(t, tt, "Body", false)
	tt.Press(x2, y2)
	tt.Release(x2, y2)
	b1, b2 := m.Blocks()[0].Index, m.Blocks()[1].Index
	var heading, body *textLayout
	for key, e := range state.layouts {
		switch {
		case key.block == b1 && key.size == 28:
			heading = e
		case key.block == b2 && key.size == 15:
			body = e
		}
	}
	if heading == nil || body == nil {
		t.Fatalf("layouts %v: want a heading entry at 28 and a body entry at 15", state.layouts)
	}
}

// TestTableColumnsConsistent sizes a table whose second column is much
// longer: per-column widths, each capped at 300, so every row reads the
// same widths.
func TestTableColumnsConsistent(t *testing.T) {
	m := doc.New("| a | bbbb... |\n|---|---|\n| 1 | 2 |\n")
	var st State
	widths := tableColumnWidths(&st, m, m.Blocks()[0].Index)
	if len(widths) != 2 {
		t.Fatalf("%d widths, want 2", len(widths))
	}
	if widths[1] <= widths[0] {
		t.Fatalf("widths %v: the long column is not wider", widths)
	}
	for k, w := range widths {
		if w > 300 {
			t.Fatalf("width %d = %v, over the cap", k, w)
		}
	}
}

// TestTableHeaderWidthFitsBold checks the header width leaves room for
// the bold weight its cells render at, so "Name" does not wrap.
func TestTableHeaderWidthFitsBold(t *testing.T) {
	m := doc.New("| Name | Value |\n|---|---|\n| a | b |\n")
	var st State
	widths := tableColumnWidths(&st, m, m.Blocks()[0].Index)
	bold, _ := ui.ShapeText("Name", ui.Font{Size: st.bodySize() * 14 / 15, Weight: 600}, 10000).Size()
	regular, _ := ui.ShapeText("Name", ui.Font{Size: st.bodySize() * 14 / 15, Weight: 400}, 10000).Size()
	if bold > regular && widths[0] <= regular+20 {
		t.Fatalf("width %v: header measured regular (bold %v, regular %v)", widths[0], bold, regular)
	}
	if widths[0] < bold+20 {
		t.Fatalf("width %v does not fit the bold header %v", widths[0], bold+20)
	}
}

func TestAnchorScrollRequestBeforeLayout(t *testing.T) {
	m := doc.New("# Top\n\nMiddle.\n\n# Bottom\n\nEnd.\n")
	var state State
	state.Anchor = "bottom"
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 300, 200)
	_ = tt
	if state.Anchor != "bottom" {
		t.Fatal("anchor consumed")
	}
}

// TestLayoutCacheChecksSpans keeps the hit cache honest when two leaves
// land on the same key with different spans: the hit must read the text
// the frame drew, not the first layout that happened to use that key.
func TestLayoutCacheChecksSpans(t *testing.T) {
	var st State
	first := []ui.Span{{Text: "one", Size: 16}, {Text: "two", Size: 16}}
	second := []ui.Span{{Text: "one two", Size: 16}}
	l1 := st.layoutWith(3, "one two", first, ui.Font{Size: 16}, 200, 16, ui.Start)
	key := layoutKey{block: 3, width: 200, size: 16, align: ui.Start}
	if entry := st.layouts[key]; entry == nil || entry.stamp != stampOf(first) {
		t.Fatalf("cache entry after first shape: %+v", st.layouts[key])
	}
	l2 := st.layoutWith(3, "one two", second, ui.Font{Size: 16}, 200, 16, ui.Start)
	if l1 == l2 {
		t.Fatal("a different span set reused the old layout")
	}
	if entry := st.layouts[key]; entry == nil || entry.stamp != stampOf(second) {
		t.Fatalf("cache entry after second shape: %+v", st.layouts[key])
	}
	if l3 := st.layoutWith(3, "one two", second, ui.Font{Size: 16}, 200, 16, ui.Start); l3 != l2 {
		t.Fatal("an unchanged span set reshaped instead of reusing its layout")
	}
}

// TestMergeCutsPriority checks the overlap rule: the current match wins
// over the selection, the selection over a plain match, and the loser
// keeps the runes the winner does not cover instead of vanishing.
func TestMergeCutsPriority(t *testing.T) {
	theme := ui.LightTheme()
	out := mergeCuts([]cut{{0, 10, cutMatch}, {2, 4, cutCurrent}}, 10)
	want := []segment{{0, 2, cutMatch}, {2, 4, cutCurrent}, {4, 10, cutMatch}}
	if len(out) != len(want) {
		t.Fatalf("segments %v, want %v", out, want)
	}
	for k, s := range out {
		if s != want[k] {
			t.Fatalf("segment %d = %v, want %v", k, s, want[k])
		}
	}
	out = mergeCuts([]cut{{0, 10, cutSelection}, {0, 5, cutCurrent}}, 10)
	want = []segment{{0, 5, cutCurrent}, {5, 10, cutSelection}}
	if len(out) != len(want) {
		t.Fatalf("segments %v, want %v", out, want)
	}
	for k, s := range out {
		if s != want[k] {
			t.Fatalf("segment %d = %v, want %v", k, s, want[k])
		}
	}
	_ = theme
}

// TestQuoteTextMuted checks the quote's paragraphs draw in the muted
// color: spans used to overwrite the style's color with the plain text
// color, swallowing what the quote passed in.
func TestQuoteTextMuted(t *testing.T) {
	m := doc.New("> quoted wisdom\n")
	quote := m.Blocks()[0]
	leaf := m.QuoteBlocks(quote.Index)[0]
	var got []ui.Span
	_ = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		t := c.Theme()
		var st State
		got = st.spans(c, m, leaf, style{color: t.TextMuted})
	}, 400, 300)
	if len(got) == 0 {
		t.Fatal("no spans")
	}
	theme := ui.LightTheme()
	for _, sp := range got {
		if sp.Color == theme.Text {
			t.Fatalf("span %q draws in Text, want TextMuted", sp.Text)
		}
		if sp.Color != theme.TextMuted {
			t.Fatalf("span %q color %v, want %v", sp.Text, sp.Color, theme.TextMuted)
		}
	}
}

// TestLinkSpanStyled checks the link's text draws as a link does: the
// accent color, underlined.
func TestLinkSpanStyled(t *testing.T) {
	m := doc.New("a [link](x) here\n")
	b := m.Blocks()[0]
	var got []ui.Span
	_ = ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		var st State
		got = st.spans(c, m, b.Index, style{})
	}, 400, 300)
	theme := ui.LightTheme()
	for _, sp := range got {
		if sp.Text == "link" {
			if !sp.Underline || sp.Color != theme.Accent {
				t.Fatalf("link span %v: want Underline and Accent %v", sp, theme.Accent)
			}
			return
		}
	}
	t.Fatalf("no span %q in %v", "link", got)
}

// rectOf finds the box the tester draws the whole text in. The tester
// matches a whole label, and bullets share one text, so this takes the
// first hit and the caller counts on its order.
func rectOf(t *testing.T, tt *ui.Tester, want string) ui.Rect {
	t.Helper()
	for _, label := range tt.Texts() {
		if strings.Contains(label, want) {
			if r, ok := tt.Find(label); ok {
				return r
			}
		}
	}
	t.Fatalf("texts %v: %q not found", tt.Texts(), want)
	return ui.Rect{}
}

// TestNestedListBulletStaysOnFirstLine checks the bullet of a wrapped
// list item keeps its place on the item's first line: the row centers
// across itself by default, which stood a wrapped item's bullet beside
// the item's middle lines, not beside its first.
func TestNestedListBulletStaysOnFirstLine(t *testing.T) {
	src := "- a first bullet long enough to wrap when the window is narrow\n- short one\n  - nested item\n"
	m := doc.New(src)
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 320, 300)
	tt.Frame()
	wrapped := rectOf(t, tt, "a first bullet")
	bullet := rectOf(t, tt, "▪")
	if bullet.Y != wrapped.Y {
		t.Fatalf("bullet at y %v, the wrapped item's first line at %v: the bullet fell off the first line", bullet.Y, wrapped.Y)
	}
	// The bullet box overlaps the item's first line, not below it.
	if bullet.Y+bullet.H > wrapped.Y+wrapped.H {
		t.Fatalf("bullet %v reaches past the item's first line %v", bullet, wrapped)
	}
	// A short item keeps its bullet beside it as one line.
	_, tt2, state2 := render(t, "- short one\n")
	_ = state2
	short := rectOf(t, tt2, "short one")
	shortBullet := rectOf(t, tt2, "▪")
	if shortBullet.Y != short.Y {
		t.Fatalf("short item's bullet at y %v, its text at %v", shortBullet.Y, short.Y)
	}
}

// TestOrderedListItemsCompact checks wrapped and plain items of an
// ordered list keep one spacing: a wrapped item grows its row, the rows
// below still sit one line height plus the list's gap away from the
// line their text ends on.
func TestOrderedListItemsCompact(t *testing.T) {
	src := "1. an ordered item long enough to wrap when the window is narrow\n2. second one\n"
	m := doc.New(src)
	var state State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &state)
	}, 320, 300)
	tt.Frame()
	first := rectOf(t, tt, "an ordered item")
	firstNumber := rectOf(t, tt, "1.")
	second := rectOf(t, tt, "second one")
	if firstNumber.Y != first.Y {
		t.Fatalf("number 1. at y %v, the wrapped item's first line at %v", firstNumber.Y, first.Y)
	}
	// A line is about 19 DIPs, the list's gap 2: the second item starts
	// right under the first's last line, not a blank line lower.
	line := first.H / 2
	if gap := second.Y - (first.Y + first.H); gap > line {
		t.Fatalf("second item starts %v under the first (first %v, second %v): too far", gap, first, second)
	}
}
