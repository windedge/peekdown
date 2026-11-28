package view

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/windedge/peekdown/internal/testshot"
)

const handleCacheSrc = "Read [the guide](https://example.com/guide) and [the notes](notes.md) now.\n"

func snapshotLinkHandles(st *State) (map[int]*ui.Handle, map[int][]*ui.Handle) {
	paras := make(map[int]*ui.Handle, len(st.linkParaHandles))
	for block, h := range st.linkParaHandles {
		paras[block] = h
	}
	segs := make(map[int][]*ui.Handle, len(st.linkSegHandles))
	for block, hs := range st.linkSegHandles {
		segs[block] = append([]*ui.Handle(nil), hs...)
	}
	return paras, segs
}

func assertSameLinkHandles(t *testing.T, st *State, paras map[int]*ui.Handle, segs map[int][]*ui.Handle) {
	t.Helper()
	if len(st.linkParaHandles) != len(paras) || len(st.linkSegHandles) != len(segs) {
		t.Fatalf("cache sizes %d/%d, want %d/%d",
			len(st.linkParaHandles), len(st.linkSegHandles), len(paras), len(segs))
	}
	for block, h := range paras {
		if st.linkParaHandles[block] != h {
			t.Fatalf("block %d: paragraph handle %p, want %p", block, st.linkParaHandles[block], h)
		}
	}
	for block, hs := range segs {
		got := st.linkSegHandles[block]
		if len(got) != len(hs) {
			t.Fatalf("block %d: %d link handles, want %d", block, len(got), len(hs))
		}
		for i, h := range hs {
			if got[i] != h {
				t.Fatalf("block %d link %d: handle %p, want %p", block, i, got[i], h)
			}
		}
	}
}

// TestLinkHandlesReusedAcrossFrames is the leak's regression: twenty
// rebuilt frames must keep binding the same handles, never growing mygo's
// refs slice by a paragraph and two links per frame.
func TestLinkHandlesReusedAcrossFrames(t *testing.T) {
	_, tt, st, opened, local := localLinkDoc(t, handleCacheSrc, 420, 300)
	paras, segs := snapshotLinkHandles(st)
	if len(paras) != 1 || len(segs) != 1 || lensOf(segs)[0] != 2 {
		t.Fatalf("first frame caches: %d paragraphs, %v links, want 1 paragraph and 2 links",
			len(paras), lensOf(segs))
	}
	for range 20 {
		tt.Frame()
		assertSameLinkHandles(t, st, paras, segs)
	}

	r := firstRect(t, st, "https://example.com/guide")
	*opened, *local = nil, nil
	tt.ClickAt(r.Rect.X+r.Rect.W/2, r.Rect.Y+r.Rect.H/2)
	if got := lastDest(*opened, *local); got != "https://example.com/guide" {
		t.Fatalf("click after 20 rebuilds opened %q, want the guide", got)
	}
}

func lensOf(segs map[int][]*ui.Handle) []int {
	out := make([]int, 0, len(segs))
	for _, hs := range segs {
		out = append(out, len(hs))
	}
	return out
}

func firstSegHandle(segs map[int][]*ui.Handle) *ui.Handle {
	for _, hs := range segs {
		if len(hs) > 0 {
			return hs[0]
		}
	}
	return nil
}

// TestLinkHandlesDroppedOnNewDocument checks that a version change drops
// the block-keyed caches: another tab's block 0 is different text, so its
// row must bind fresh handles instead of the previous document's.
func TestLinkHandlesDroppedOnNewDocument(t *testing.T) {
	m, tt, st, opened, local := localLinkDoc(t, handleCacheSrc, 420, 300)
	oldParas, oldSegs := snapshotLinkHandles(st)
	if err := m.Set("Now read [the second doc](docs/two.md) instead.\n"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	// The press is the real invalidation path: it drops stale caches
	// before it hits the rows of the new document.
	st.Handler(m)(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	if len(st.linkParaHandles) != 0 || len(st.linkSegHandles) != 0 {
		t.Fatalf("caches after the new document: %d paragraphs, %d link slices, want 0",
			len(st.linkParaHandles), len(st.linkSegHandles))
	}
	if len(st.copyHandles) != 0 {
		t.Fatalf("copy handles after the new document: %d, want 0", len(st.copyHandles))
	}

	tt.Frame()
	paras, segs := snapshotLinkHandles(st)
	if len(paras) != 1 || len(segs) != 1 || lensOf(segs)[0] != 1 {
		t.Fatalf("new document caches: %d paragraphs, %v links, want 1 paragraph and 1 link",
			len(paras), lensOf(segs))
	}
	var oldPara *ui.Handle
	for _, h := range oldParas {
		oldPara = h
	}
	var para *ui.Handle
	for _, h := range paras {
		para = h
	}
	if para == oldPara || firstSegHandle(segs) == firstSegHandle(oldSegs) {
		t.Fatal("a new document reused a handle bound to the old one's block")
	}
	*opened, *local = nil, nil
	r := firstRect(t, st, "docs/two.md")
	tt.ClickAt(r.Rect.X+r.Rect.W/2, r.Rect.Y+r.Rect.H/2)
	if got := lastDest(*opened, *local); got != "docs/two.md" {
		t.Fatalf("click after the document changed opened %q, want docs/two.md", got)
	}
}

// TestLinkAfterHandleCacheShot writes a linked document after many rebuilds,
// skipped unless PEEKDOWN_SHOT is set.
func TestLinkAfterHandleCacheShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the link handle cache screenshot")
	}
	src := "# Links after twenty frames\n\nRead [the guide](https://example.com/guide) and [the notes](notes.md) now.\n\nMore prose after the links.\n"
	_, tt, _, _, _ := localLinkDoc(t, src, 640, 400)
	for range 20 {
		tt.Frame()
	}
	testshot.WritePng(t, tt.Image(), "C:/tmp/link-after-handle-cache.png")
}
