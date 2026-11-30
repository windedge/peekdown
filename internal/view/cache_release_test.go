package view

import (
	"image/color"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/doc"
)

const cacheReleaseSrc = "# Caches\n\n![pic](pic.png)\n\n```mermaid\ngraph TD; A-->B\n```\n\nAfter the diagram.\n"

// cacheReleaseState renders one document with a loaded image and a mermaid
// bitmap, so the reload path has every cache to drop.
func cacheReleaseState(t *testing.T, src string) (*doc.Model, *ui.Tester, *State) {
	t.Helper()
	m := doc.New(src)
	st := &State{AnchorOf: anchorsOf(m)}
	st.LoadImage = func(url string) (ui.ImageSource, error) {
		return ui.DecodeImage(pngSource(200, 80, color.RGBA{R: 255, A: 255}))
	}
	ms := &mermaidState{img: gradientShot(220, 80)}
	st.LoadMermaid = ms.load
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, st)
	}, 640, 520)
	tt.Frame()
	return m, tt, st
}

// TestInvalidateStaleReleasesCaches checks the document-change path: the
// press drops the two image caches and the block-keyed handles, lending the
// committed rows to that one event only so it can still refill layouts.
func TestInvalidateStaleReleasesCaches(t *testing.T) {
	m, tt, st := cacheReleaseState(t, cacheReleaseSrc)
	if len(st.imageCache) != 1 || len(st.bitmapCache) != 1 {
		t.Fatalf("caches before reload: %d images, %d bitmaps, want 1 and 1",
			len(st.imageCache), len(st.bitmapCache))
	}
	if len(st.linkParaHandles) == 0 || len(st.rowHandles) == 0 {
		t.Fatalf("handles before reload: %d leaves, %d rows, want some of each",
			len(st.linkParaHandles), len(st.rowHandles))
	}
	oldRows := len(st.rowHandles)
	oldLeaves := make(map[leafKey]*ui.Handle, len(st.linkParaHandles))
	for leaf, h := range st.linkParaHandles {
		oldLeaves[leaf] = h
	}
	if err := m.Set("# Another document\n\nNo pictures here.\n"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	st.Handler(m)(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	if len(st.imageCache) != 0 || len(st.bitmapCache) != 0 {
		t.Fatalf("caches after reload: %d images, %d bitmaps, want 0",
			len(st.imageCache), len(st.bitmapCache))
	}
	// Leaf handles stay registered in mygo's refs: dropping the map would
	// add a fresh handle on every reload. Rebinding them by leaf index is
	// what keeps the count bounded.
	if len(st.linkParaHandles) > len(oldLeaves) {
		t.Fatalf("leaf handles after reload: %d, want at most %d",
			len(st.linkParaHandles), len(oldLeaves))
	}
	for key, h := range oldLeaves {
		if st.linkParaHandles[key] != h {
			t.Fatalf("leaf %+v: handle %p after reload, want %p", key, st.linkParaHandles[key], h)
		}
	}
	if len(st.linkSegHandles) != 0 {
		t.Fatalf("link slices after reload: %d, want 0", len(st.linkSegHandles))
	}
	if st.rowHandles != nil {
		t.Fatalf("rowHandles after reload: %d entries, want nil", len(st.rowHandles))
	}
	if len(st.staleRows) != oldRows {
		t.Fatalf("staleRows after reload: %d, want the committed frame's %d", len(st.staleRows), oldRows)
	}
	tt.Frame()
	if len(st.staleRows) != 0 {
		t.Fatalf("staleRows after the next frame: %d, want 0", len(st.staleRows))
	}
	if len(st.rowHandles) == 0 {
		t.Fatal("the new document built no row handles")
	}
}

// TestLayoutsRebuiltOnColumnChange checks that the shaped-text cache follows
// the reading column, the body size and the font family, so a settings save
// cannot leave old shaping behind.
func TestLayoutsRebuiltOnColumnChange(t *testing.T) {
	m := doc.New("A long line of prose to shape in the reading column.\n")
	var st State
	tt := ui.NewTester(func(c *ui.Context) {
		c.DisableAnimations()
		ScrollView(c, m, &st)
	}, 600, 400)
	tt.Frame()
	pressText := func(text string) {
		t.Helper()
		x, y := findText(t, tt, text, false)
		tt.Press(x, y)
		tt.Release(x, y)
	}
	pressText("long")
	if len(st.layouts) == 0 {
		t.Fatal("the press filled no layouts")
	}
	oldKey, oldEntry := st.layoutsKey, st.layouts[layoutKey{block: m.Blocks()[0].Index, width: 600 - rowClearance, size: 15}]
	if oldEntry == nil {
		t.Fatalf("no body layout in %v", st.layouts)
	}
	st.ContentWidth = 320
	tt.Frame()
	pressText("long")
	if st.layoutsKey == oldKey {
		t.Fatalf("layoutsKey %q survived a narrower column", st.layoutsKey)
	}
	if len(st.layouts) == 0 {
		t.Fatal("the narrower column left no layouts")
	}
	for _, entry := range st.layouts {
		if entry == oldEntry {
			t.Fatal("a layout shaped at the old width survived")
		}
	}
	key := st.layoutsKey
	st.FontSize = 18
	tt.Frame()
	pressText("long")
	if st.layoutsKey == key {
		t.Fatalf("layoutsKey %q survived a font size change", st.layoutsKey)
	}
	key = st.layoutsKey
	st.FontFamily = "a different family"
	tt.Frame()
	pressText("long")
	if st.layoutsKey == key {
		t.Fatalf("layoutsKey %q survived a font family change", st.layoutsKey)
	}
}

// TestCacheReleaseShot writes a document with an image and a mermaid diagram
// after a reload, so a human can check both caches still render. Skipped
// unless PEEKDOWN_SHOT is set.
func TestCacheReleaseShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the cache release screenshot")
	}
	_, tt, st := cacheReleaseState(t, cacheReleaseSrc)
	if len(st.imageCache) != 1 || len(st.bitmapCache) != 1 {
		t.Fatalf("shot setup: %d images, %d bitmaps, want 1 and 1", len(st.imageCache), len(st.bitmapCache))
	}
	for range 5 {
		tt.Frame()
	}
	writeShot(t, tt.Image(), "C:/tmp/after-leak-fix.png")
}
