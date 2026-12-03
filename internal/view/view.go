// Package view renders a parsed document as virtual list rows: one row per
// top-level block, styled spans for the text, highlight for the selection
// and the search, and an anchor that scrolls a heading into view.
package view

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/windedge/peekdown/internal/doc"
	"github.com/windedge/peekdown/internal/htmlx"
	"github.com/windedge/peekdown/internal/mermaid"
	"github.com/windedge/peekdown/internal/selection"
	"github.com/windedge/peekdown/locales"
)

// State is the state of one document view: its list, the selection, the
// search's matches and the anchor to scroll to. Keep one per open tab.
type State struct {
	// List is the virtual list of the document's blocks.
	List ui.ListState

	// The debug switches are set by the host for the opt-in frame trace.
	// OnDebugBuild hands the layout time back to the frame's summary.
	DebugFrame   bool
	DebugSpans   bool
	DebugLinks   bool
	DebugRows    bool
	OnDebugBuild func(time.Duration)
	debugDetail  int

	// ContentWidth caps the text column and centers it while the list,
	// and its overlay scrollbar, keep spanning the window: the bar stays
	// at the window's edge and only the lines that would grow too long
	// for reading pull in. 0 leaves the column at the list's width.
	ContentWidth float32

	// Selection is the text selection over the document's blocks.
	Selection selectionRange
	// Caret blinks at the selection's caret while the view has the focus.
	Focused bool

	// dragging marks a press that selects text: the element that took the
	// press gets the pointer's moves and its release wherever they go.
	dragging bool
	// press is where the drag began.
	press selection.Point
	// pressXY is the press's window position and moved reports whether a
	// drag moved past the click's threshold: a release inside it is a
	// click, which opens a link the press landed on.
	pressXY      ui.Point
	clickedALink bool

	// rowHandles bind each block's row as it builds, so the handler's
	// hit reads the committed frame's rectangles out of band, after the
	// frame and across scrolls; ctx is the frame's context they take.
	rowHandles map[int]*ui.Handle
	// staleRows lends the press that invalidated a document the rows of
	// the committed frame, so it can refill the hit cache before the next
	// frame binds the new document's rows. It is dropped at frame start.
	staleRows map[int]*ui.Handle
	ctx       *ui.Context

	// Matches are the search's matches, in document order; Current is the
	// one the user is on, -1 for none. The view's overlays consume them;
	// ScrollView syncs them from the model each frame, and a caller that
	// renders rows without ScrollView may fill them itself. A match
	// addresses a run of a block's text, in runes.
	Matches []doc.Match
	Current int

	// FrontCollapsed folds the frontmatter card to its header row. It
	// lives per tab, so each file keeps its own fold; session only, never
	// saved to settings.
	FrontCollapsed bool

	// Anchor scrolls the heading of this slug into view; AnchorVersion
	// asks for the same anchor again.
	Anchor        string
	AnchorVersion uint64
	anchorDone    string

	// PendingAnchor holds a cross-document anchor a file link asked for
	// before its document was known to hold the heading: each frame
	// retries, a hit promotes the slug to Anchor, a miss counts against
	// pendingAnchorTries and then drops, so a dead anchor cannot jump on
	// a later edit that happens to add the heading.
	PendingAnchor       string
	pendingAnchorMisses int

	// ScrollTargetBlock is the block the current match or the outline found,
	// which the view scrolls to; -1 for none. The search bar sets it as the
	// current match moves, the outline and a heading link through JumpToBlock,
	// and ScrollView consumes it: a value survives one scroll, so the next
	// sets it again.
	ScrollTargetBlock int
	// ScrollTargetTop aligns the jump at the view's top, as a heading link
	// lands, instead of revealing the block as little as shows it whole.
	// JumpToBlock sets it; a search hit leaves it clear, being in view enough.
	ScrollTargetTop  bool
	scrollTargetDone int

	// Scroll tracks the list's offset: ScrollView wires the list to it,
	// and the container writes Y and MaxY back as it lays out and
	// scrolls. Progress, AtTop and AtBottom read it; a caller that builds
	// its own list may wire it the same way. The shell draws the reading
	// progress bar and the jump buttons from these, the window-level
	// views of one scroll.
	Scroll ui.ScrollState

	// ScrollSpeed multiplies the wheel's travel, the scroll_speed
	// setting; 0 draws as 1. The handler applies it to its own wheel
	// notches (touchpad drags ride mygo's engine unmultiplied), so it
	// only reaches the view when the shell injects it each frame. 1
	// passes notches to the engine's own glide.
	ScrollSpeed float32
	// NoInertia is the inertia_scroll setting, unset: the handler takes
	// wheel notches and scrolls them at once, mygo's glide being without
	// a per-container switch to turn it off.
	NoInertia bool
	// Inertia is the wheel glide ScrollView advances each frame while the
	// handler turns notches into velocity.
	Inertia InertiaScroll

	// Progress, AtTop and AtBottom are the last frame's scroll place,
	// refreshed by ScrollView: the fraction 0..1 the list is scrolled
	// through, and whether it stands at either end, where the Rust
	// version hides its jump buttons. 0 progress with MaxY 0 is a list
	// with no room to scroll, so short documents draw an empty bar.
	Progress float32
	AtTop    bool
	AtBottom bool

	// OpenURL opens a link's destination in the browser; nil makes the
	// links inert. The view calls it with http/https/mailto only; an
	// anchor (#slug) scrolls the heading into view instead.
	OpenURL func(string)
	// LinksWired reports that OpenURL is in place: the shell sets it
	// when it injects OpenURL each frame. The outline reads it to skip
	// the scroll-follow work before the first frame wired a tab, where
	// OpenURL alone was a guess: a caller may leave OpenURL nil on
	// purpose, which is "inert", not "not yet wired".
	LinksWired bool

	// OpenLocalLink runs when a release lands on a link that is no
	// anchor and no web scheme: a file path, whose "#fragment" tail
	// rides along raw. The view knows no document directory, so the
	// shell resolves the destination against the open file and shows it
	// as a tab; nil leaves such links inert.
	OpenLocalLink func(string)

	// AnchorOf returns the anchor of top-level block i, as the model
	// makes them, so the view can find the row to scroll to.
	AnchorOf func(i int) string
	// anchorModel is the model AnchorOf came from, when the shell wired
	// it: a linked image's "#anchor" resolves through it. A bare State
	// without it leaves the anchor inert.
	anchorModel anchorIndex

	// LoadImage loads the image at url; nil shows its description.
	LoadImage func(url string) (ui.ImageSource, error)

	// CopyFrontmatter runs when the frontmatter card's copy button is
	// clicked, with the block's Raw text; nil hides the button. The shell
	// writes the clipboard and toasts; the view keeps out of the host.
	CopyFrontmatter func(string)

	// CopyText runs when a code block's copy button is clicked, with the
	// block's source text; nil hides the buttons. The shell writes the
	// clipboard and toasts, as it does for the frontmatter.
	CopyText func(string)

	// Menu holds the document area's context menu commands; nil leaves the
	// area without a menu. The shell injects them, so the view keeps out of
	// the clipboard, the search bar and the file manager.
	Menu *MenuActions
	// copiedBlock and copiedAt hold the block whose copy button shows that
	// it copied, and when; a zero copiedAt is none.
	copiedBlock int
	copiedAt    time.Time
	// copyHandles are the copy buttons' rectangles, which the handler
	// reads out of band to leave their presses to the buttons.
	copyHandles map[int]*ui.Handle

	// linkParaHandles and linkSegHandles keep the handles linkText binds,
	// keyed by the rendered leaf and its row: mygo registers every fresh
	// handle in a refs slice it clears only on close, and walking that
	// slice on each pass slows long sessions down.
	linkParaHandles map[leafKey]*ui.Handle
	linkSegHandles  map[leafKey][]*ui.Handle

	// linkParas are the text elements the last built frame drew links in,
	// one per visible block that holds one, and linkRects the boxes those
	// links' words took, read from the committed frame between builds.
	// The render records the spans it laid out, so the hit shapes the same
	// text at the same font and width the element did: no second shaping
	// from the run text, which drifted a rune from the drawn glyphs.
	linkParas []linkPara
	linkRects []linkRect
	// pressedLink is the destination the press landed on, which the
	// release dispatches: the click acts on what it pressed, though a
	// hover rebuilt the frame between the two.
	pressedLink string

	// FontSize is the body's size, from the font_size setting; 0 draws
	// at defaultBodySize. The shell injects it every frame, so a save
	// re-renders without further wiring.
	FontSize float32
	// MonoFontSize is the size of the code's monospaced text, the code
	// blocks, the inline code and the frontmatter's; 0 draws at
	// defaultMonoSize. The shell injects it every frame too.
	MonoFontSize float32
	// FontFamily is the prose family, from the font_family setting; ""
	// keeps the theme's default. Empty is the common case: mygo resolves
	// an element's family, a span's, against the system's list and falls
	// back to its sans.
	FontFamily string
	// MonoFontFamily is the code's family, from mono_font_family; ""
	// keeps "monospace".
	MonoFontFamily string
	// Zoom is the shell's runtime text zoom as a multiplier, 1 at 100
	// percent; 0 draws as 1. The sizes above are already scaled by it, so
	// only the mermaid diagrams, rendered rather than shaped, read it:
	// they follow the text into a sharper raster. It is not a window zoom
	// (ticket #25).
	Zoom float64

	// LoadMermaid renders a mermaid diagram to a picture; nil shows
	// mermaid blocks as plain source code. The shell wires the shared
	// LRU cache here; the view stays out of when and where it renders.
	LoadMermaid func(src string, theme mermaid.Theme, scale float64) (image.Image, error)
	// imageCache caches the sources the loader returned, by URL.
	imageCache map[string]ui.ImageSource
	// bitmapCache caches the mermaid bitmaps the loader made, by the
	// mermaid.Key of source, theme and scale, so a bitmap is built once
	// per key instead of once a frame.
	bitmapCache map[string]*ui.Bitmap

	// layouts cache the shaped text of the blocks the pointer has hit.
	// mygo's text budget cannot evict layouts a caller holds, so the map
	// is rebuilt as one when the column or the shaping font changes.
	layouts    map[layoutKey]*textLayout
	layoutsKey string
	// hitTexts are the spans and font the last frame actually drew for a
	// leaf block. The pointer runs outside the build, where there is no
	// theme to rebuild them from, so the render records them for the hit.
	hitTexts map[int]hitText
	// rowLeaves lists the leaves a row drew, in reading order: a list,
	// quote or table spans many leaves, whose boxes the hit has to walk.
	// rowBlock is the outermost block being built, which linkText records
	// on each leaf; renderDepth says whether Render is inside one.
	rowLeaves   map[int][]int
	rowBlock    int
	renderDepth int
	// layoutRoom is the last build's reading-column width: a pointer hit
	// runs outside the build, where the context has no size to measure.
	layoutRoom float32

	// docVersion is the model's Version when the caches were built: a
	// new document leaves them stale, so the handler drops them and the
	// selection, as the Rust version does.
	docVersion uint64

	// tableWidths caches each table's measured column widths by block
	// index, so scrolling does not re-shape every cell each frame: the
	// doc's Version and the measuring font key the cache, and a miss
	// measures and stores. Widths are read-only once cached.
	tableWidths      map[int][]float32
	tableWidthsKey   string
	tableWidthsModel *doc.Model

	// Theme of the view's code: the window's by default.
	CodeTheme *editor.Theme
}

// InertiaScroll is the wheel's velocity, in DIPs per second, decaying as the
// Rust viewer's does: a flick keeps the page moving after the wheel stops,
// which mygo's per-notch ease does not.
type InertiaScroll struct {
	Velocity  float32
	last      time.Time // zero until the first step
	wroteY    float32   // the Y the inertia last wrote, to spot foreign moves
	wroteMaxY float32   // the MaxY of that write, to tell a re-anchor from a move
}

// The constants of the Rust version's InertiaScrollState (src/text/state.rs),
// kept at its values and named after it, so a flick rides the same curve.
const (
	inertiaMinVelocity     float32 = 10   // MIN_VELOCITY, below which it stops
	inertiaFriction        float64 = 0.94 // 1 - FRICTION, per 1/60s
	inertiaMaxVelocity     float32 = 8000 // MAX_VELOCITY, the clamp
	inertiaVelocityScale   float32 = 8    // VELOCITY_MULTIPLIER
	inertiaSmoothThreshold float32 = 8000 // SMOOTH_THRESHOLD, times the speed
	inertiaLinearDecel     float32 = 8000 // LINEAR_DECEL, DIPs per second
	// A step longer than this is a stall (a hidden window, a slow frame),
	// not a flick: capped so the page does not leap in one frame.
	inertiaMaxStep = 100 * time.Millisecond
	// A first step has no previous frame to measure from: one frame, the
	// Rust version's 1/60s, rather than a zero-time gap.
	inertiaFirstStep = time.Second / 60
	// A re-anchor moves the offset and the content's end by the same
	// amount, so the two diffs come out mathematically equal and float
	// rounding may still put one a hair over the other; the slack
	// forgives that, nothing wider.
	inertiaDriftSlack float32 = 1
)

// active reports whether the velocity still moves the view.
func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (in *InertiaScroll) active() bool {
	return in.Velocity >= inertiaMinVelocity || in.Velocity <= -inertiaMinVelocity
}

// stop ends the glide: the next one starts its own clock. The offset the
// last step wrote stays, for the next impulse to re-sync; the MaxY of
// that write is dropped, so a stale MaxY cannot pass a foreign move off
// as re-anchoring once the glide is over.
func (in *InertiaScroll) stop() {
	in.Velocity, in.last, in.wroteMaxY = 0, time.Time{}, 0
}

// impulse adds a wheel notch's dy, as the Rust add_impulse does, the speed
// multiplier riding it in here and nowhere else: the same direction
// accumulates, the opposite one keeps 30% of the old velocity. y is the
// offset the glide starts from, which the frame loop compares to spot moves
// it did not make; only a start from rest takes it, so a notch that keeps a
// glide running does not reset the clock another frame already advanced.
func (in *InertiaScroll) impulse(dy, speed, y float32) {
	if !in.active() {
		in.wroteY, in.last = y, time.Time{}
	}
	if speed <= 0 {
		speed = 1
	}
	impulse := dy * inertiaVelocityScale * speed
	if in.Velocity == 0 || (in.Velocity > 0) == (impulse > 0) {
		in.Velocity += impulse
	} else {
		in.Velocity = in.Velocity*0.3 + impulse
	}
	in.Velocity = max(-inertiaMaxVelocity, min(in.Velocity, inertiaMaxVelocity))
}

// step advances the glide by dt and returns the distance to scroll: the
// pre-decay velocity's, as the Rust update multiplies it before decaying.
// Two decays meet the Rust curve: exponential above the smooth threshold,
// which scales with the speed setting as its does, and linear below it for
// a crisp stop.
func (in *InertiaScroll) step(dt time.Duration, speed float32) float32 {
	if speed <= 0 {
		speed = 1
	}
	secs := float32(dt.Seconds())
	distance := in.Velocity * secs
	abs := max(in.Velocity, -in.Velocity)
	if abs > inertiaSmoothThreshold*speed {
		in.Velocity *= float32(math.Pow(inertiaFriction, float64(secs*60)))
	} else if decel := inertiaLinearDecel * secs; abs <= decel {
		in.Velocity = 0
	} else if in.Velocity > 0 {
		in.Velocity -= decel
	} else {
		in.Velocity += decel
	}
	// A velocity below the floor lands nothing more: the Rust version stops
	// there and drops the step's distance, so the page does not creep.
	if in.Velocity < inertiaMinVelocity && in.Velocity > -inertiaMinVelocity {
		in.stop()
		return 0
	}
	return distance
}

// MenuActions are the document area's context menu commands, bound by the
// shell to the active tab. A nil func does nothing; HasSelection greys Copy
// out when there is nothing to copy.
type MenuActions struct {
	HasSelection      func() bool
	Copy              func()
	SelectAll         func()
	Find              func()
	Refresh           func()
	Reveal            func()
	OpenInFileManager func()
	CopyPath          func()
}

// selectionRange is the selection as the view sees it: a half-open run of
// each block's text, in runes.
type selectionRange struct {
	start, end selection.Point
	set        bool
}

// Point is a block and a rune offset in its text.
type Point = selection.Point

// Match is one search match: block i's text, runes from Start to End.
// The view's and the doc's search agree on the shape, so the model's
// state can feed the view's overlays directly.
type Match = doc.Match

// SetSelection stores the selection the view draws.
func (st *State) SetSelection(anchor, caret selection.Point) {
	st.Selection = selectionRange{start: anchor, end: caret, set: true}
	if caret.Before(anchor) {
		st.Selection.start, st.Selection.end = st.Selection.end, st.Selection.start
	}
}

// ClearSelection collapses the selection.
func (st *State) ClearSelection() { st.Selection.set = false }

// Handler returns the input handler for the document area. ScrollView
// wires it to its list already; a caller that builds its own list may
// attach it there. It returns false for events it does not
// take, scrolling among them. The events' position is relative to the
// element wired, which is to wrap the list without padding of its own.
func (st *State) Handler(m *doc.Model) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			// The wheel dies on a vertical-only list unless a handler
			// turns it (the engine only takes a notch for the axes the
			// container scrolls), so the handler turns it here: into the
			// view's own glide while inertia is on, into an offset write
			// while it is off. Shift swaps the axis sideways like the
			// engine does, and a sideways wheel keeps its route.
			//
			// A notch that moves nothing keeps its route too: the strip
			// handlers and the list see a zero notch as they always did.
			if ev.DY == 0 {
				return false
			}
			// The body's own shifts keep their routes: the code block and
			// the wide table scroll sideways on DX, and Shift turns the
			// wheel sideways.
			if ev.DX != 0 || ev.Mods&ui.Shift != 0 {
				return false
			}
			// A touchpad's drags, and the momentum the platform adds after
			// them, follow the fingers: the engine glides those itself, and
			// a glide of ours would fight it. A drag arriving mid-flick
			// hands the ride over, so the flick ends.
			if ev.Precise || ev.Momentum {
				st.Inertia.stop()
				return false
			}
			// Inertia on: the notch becomes velocity, and the view's own
			// loop rides it out, decaying as the Rust viewer does. The
			// multiplier rides the impulse, once, so a speed past 1 glides
			// further rather than landing at once.
			if !st.NoInertia {
				st.Inertia.impulse(ev.DY, st.ScrollSpeed, st.Scroll.Y)
				return true
			}
			// The inertia setting off turns the engine's wheel glide off:
			// mygo glides every notch and has no per-container switch, so
			// the handler scrolls the notch at once instead, the instant
			// ride the setting asks for. Windows never reports momentum,
			// so this branch covers the whole wheel there.
			speed := st.ScrollSpeed
			if speed <= 0 {
				speed = 1
			}
			// A direct offset write: TrackScroll lands it next layout, and
			// the wheelless list takes it from there. Scrolling at once
			// rather than gliding keeps the multiplier predictable under
			// repeated notches; a touchpad drag never reaches this branch.
			st.Scroll.Y = max(0, min(st.Scroll.Y+ev.DY*speed, st.Scroll.MaxY))
			return true
		case ui.InputPointerDown:
			if debugClickEnabled() {
				r := debugListRect(st)
				debugClick("kind=down x=%g y=%g button=%d clicks=%d rows=%d list=%g,%g,%g,%g",
					ev.X, ev.Y, ev.Button, ev.Clicks, len(st.rowHandles), r.X, r.Y, r.W, r.H)
			}
			if ev.Button != 0 {
				return false
			}
			onCopyButton := st.copyButtonAt(ev)
			debugClick("copybtn=%t", onCopyButton)
			if onCopyButton {
				// The press belongs to the copy button, not to a selection
				// drag: leaving it undelivered lets the button take it.
				return false
			}
			st.invalidateStale(m)
			// A press above the window's top comes clamped below zero
			// (the engine keeps the element hit), as the first row.
			p, ok := st.pointAt(m, ev, true)
			if !ok {
				return false
			}
			st.press = p
			st.pressXY = st.listXY(ev)
			// The frame's own boxes answer first: they cannot drift from
			// the glyphs the user sees, which a second shaping of the run
			// text did. The rune offset's answer stays as the fallback, for
			// a press the boxes leave uncovered.
			dest, how := st.linkHitAt(st.pressXY)
			if dest != "" {
				debugClick("recthit=true how=%s dest=%q", how, dest)
			} else if dest = st.linkAt(m, ev); dest != "" {
				debugClick("recthit=false how=offset dest=%q", dest)
			} else {
				debugClick("recthit=false how=none dest=\"\"")
			}
			st.pressedLink = dest
			st.clickedALink = dest != ""
			st.dragging = true
			switch {
			case ev.Clicks == 2:
				s := selection.SelectWord(p, runText(m, p.Block))
				st.SetSelection(s.Anchor, s.Caret)
			case ev.Clicks >= 3:
				s := selection.SelectLine(p, runText(m, p.Block))
				st.SetSelection(s.Anchor, s.Caret)
			default:
				st.SetSelection(p, p)
			}
			return true
		case ui.InputPointerMove:
			if !st.dragging {
				return false
			}
			p, ok := st.pointAt(m, ev, false)
			if !ok {
				return false
			}
			// Past the click's threshold this is a drag: the release then
			// selects and opens nothing.
			d := st.listXY(ev)
			if dx, dy := d.X-st.pressXY.X, d.Y-st.pressXY.Y; dx*dx+dy*dy > clickThreshold*clickThreshold {
				st.clickedALink = false
				st.pressedLink = ""
			}
			st.SetSelection(st.press, p)
			return true
		case ui.InputPointerUp:
			debugClick("kind=up x=%g y=%g button=%d clicks=%d dragging=%t clickedALink=%t canceled=%t",
				ev.X, ev.Y, ev.Button, ev.Clicks, st.dragging, st.clickedALink, ev.Canceled)
			if !st.dragging || ev.Button != 0 {
				return false
			}
			st.dragging = false
			if st.clickedALink {
				dest := st.pressedLink
				if dest == "" {
					dest = st.linkAt(m, ev)
				}
				st.dispatchLink(dest)
			}
			st.pressedLink = ""
			st.staleRows = nil
			return true
		}
		return false
	}
}

// invalidateStale drops the caches and the selection when the model was
// scanned again: block indices keep their meaning but name other text, so
// the old selection points nowhere and the shaped text lies about the new
// one. The version covers every Set and every fresh parse. The row handles
// go to staleRows for the press that saw the change; leaf handles stay,
// since mygo never drops a registered handle and rebinding one by its
// leaf index is cheaper than adding a fresh one on every reload.
func (st *State) invalidateStale(m *doc.Model) {
	if v := m.Version(); v != st.docVersion {
		st.layouts = nil
		st.hitTexts = nil
		st.imageCache = nil
		st.bitmapCache = nil
		st.staleRows, st.rowHandles = st.rowHandles, nil
		st.Selection.set = false
		st.Matches = nil
		st.Current = -1
		st.copyHandles = nil
		st.linkSegHandles = nil
		st.linkParas = st.linkParas[:0]
		st.docVersion = v
	}
}

// copyButtonAt reports whether the pointer event lands on a code block's
// copy button. The view's handler takes every press over the list, so it
// has to let the buttons have their own.
func (st *State) copyButtonAt(ev ui.InputEvent) bool {
	if st.ctx == nil || len(st.copyHandles) == 0 {
		return false
	}
	p := st.listXY(ev)
	for _, h := range st.copyHandles {
		r := h.Bounds(st.ctx)
		if p.X >= r.X && p.X <= r.X+r.W && p.Y >= r.Y && p.Y <= r.Y+r.H {
			return true
		}
	}
	return false
}

// clickThreshold is the drag distance in DIPs under which a press and
// release still count as a click, one that opens a link.
const clickThreshold = float32(4)

// listXY returns the event's position in window coordinates: the
// handler's events are the list's, and the list's rectangle turns the
// local point into a window one.
func (st *State) listXY(ev ui.InputEvent) ui.Point {
	if st.ctx == nil {
		return ui.Point{X: ev.X, Y: ev.Y}
	}
	listRect := st.List.Handle.Bounds(st.ctx)
	return ui.Point{X: listRect.X + ev.X, Y: listRect.Y + ev.Y}
}

// linkAt returns the link destination the pointer event lands on, or "":
// the point's block and rune offset read out of band like the selection's,
// and the block's inlines name the link that run position sits in. Images
// wrapped in one link answer the outer link's destination, which the walk
// never marks.
func (st *State) linkAt(m *doc.Model, ev ui.InputEvent) string {
	p, ok := st.pointAt(m, ev, false)
	if !ok {
		return debugLink("")
	}
	if dest := m.LinkTargetOf(p.Block); dest != "" {
		return debugLink(dest)
	}
	return debugLink(linkDestAt(m, p.Block, p.Offset))
}

// linkRect is the box one line of a link's words took in the committed
// frame, in window DIPs.
type linkRect struct {
	block  int
	dest   string
	x0, x1 float32
	y0, y1 float32
}

// leafKey identifies one drawn leaf in one row: a table slice repeats
// the header's cells in another row, so the leaf alone is not enough.
type leafKey struct {
	top, leaf int
}

// linkPara is one text element the frame built over a block that holds
// links: the spans the element laid out, the font and the element's own
// handle, whose box the shaped boxes sit at, and each link's rune range in
// that text with the inline element the engine laid its words in.
type linkPara struct {
	block int
	spans []ui.Span
	text  string
	font  ui.Font
	align ui.Align
	h     *ui.Handle
	segs  []linkSeg
}

// linkSeg is one link of a text element: the rune range of its words in
// the element's text, and the inline element the engine laid them out in.
type linkSeg struct {
	dest     string
	from, to int
	h        *ui.Handle
}

// LinkRect is one line of a link's words as the committed frame drew it,
// in window DIPs, with the destination a click on it dispatches. It is the
// hook the tests click through: a point taken from here is the point the
// user sees.
type LinkRect struct {
	Dest  string
	Block int
	Rect  ui.Rect
}

// LinkRects returns the boxes the committed frame drew links in, one per
// line of their words, in window DIPs. Valid between builds, like the
// Bounds of any handle.
func (st *State) LinkRects() []LinkRect {
	rects := st.linkRectsOf()
	out := make([]LinkRect, 0, len(rects))
	for _, r := range rects {
		out = append(out, LinkRect{Dest: r.dest, Block: r.block, Rect: ui.Rect{X: r.x0, Y: r.y0, W: r.x1 - r.x0, H: r.y1 - r.y0}})
	}
	return out
}

// linkRectsOf rebuilds the links' boxes from the last built frame: the
// spans the element laid out, shaped at the width and the font it laid
// them at, so a box is the one the drawn glyphs took, one per line the
// link wraps onto. The hit calls it on a press, which is why it may shape
// then; a frame draws its boxes' text from the same spans.
func (st *State) linkRectsOf() []linkRect {
	if st.ctx == nil {
		return nil
	}
	out := st.linkRects[:0]
	for _, p := range st.linkParas {
		if len(p.segs) == 0 {
			continue
		}
		box := p.h.Bounds(st.ctx)
		if box.W <= 0 || box.H <= 0 {
			continue
		}
		text := p.text
		layout := ui.ShapeRichTextWith(p.spans, p.font, ui.TextShape{Width: box.W, Align: p.align})
		if layout == nil {
			continue
		}
		for _, seg := range p.segs {
			rangeRunes := ui.TextInputRange{Start: utf16Units(text, seg.from), End: utf16Units(text, seg.to)}
			for _, r := range layout.SelectionRects(rangeRunes) {
				if r.W <= 0 || r.H <= 0 {
					continue
				}
				out = append(out, linkRect{block: p.block, dest: seg.dest,
					x0: box.X + r.X, x1: box.X + r.X + r.W, y0: box.Y + r.Y, y1: box.Y + r.Y + r.H})
			}
		}
	}
	st.linkRects = out
	return out
}

// linkHitAt returns the destination of the link at window point p, and how
// the frame's geometry answered: "rect" for a line a link's words took,
// "box" for the whole element, which covers the ragged side of a wrapped
// link too, so a press beside one still opens it. A miss lets the rune
// offset's answer stand as the fallback.
func (st *State) linkHitAt(p ui.Point) (string, string) {
	for _, r := range st.linkRectsOf() {
		if p.X >= r.x0 && p.X <= r.x1 && p.Y >= r.y0 && p.Y <= r.y1 {
			return r.dest, "rect"
		}
	}
	if st.ctx == nil {
		return "", ""
	}
	for _, para := range st.linkParas {
		for _, seg := range para.segs {
			b := seg.h.Bounds(st.ctx)
			if b.W <= 0 || b.H <= 0 {
				continue
			}
			if p.X >= b.X && p.X <= b.X+b.W && p.Y >= b.Y && p.Y <= b.Y+b.H {
				return seg.dest, "box"
			}
		}
	}
	return "", ""
}

// utf16Units returns how many UTF-16 code units the first n runes of text
// take, the offsets a TextLayout's ranges count in.
func utf16Units(text string, n int) int {
	units, i := 0, 0
	for _, r := range text {
		if i == n {
			break
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		i++
	}
	return units
}

// dispatchLink acts on dest: an anchor scrolls its heading into view, a
// safe URL the view hands to OpenURL, the shell then opens it in the
// browser, and anything else is a file link the shell resolves against
// the document's directory. Unsafe schemes and unknown anchors do
// nothing.
func (st *State) dispatchLink(dest string) {
	if dest == "" {
		debugClick("dispatch dest=%q route=none", dest)
		return
	}
	if anchor, ok := strings.CutPrefix(dest, "#"); ok {
		if anchor == "" {
			debugClick("dispatch dest=%q route=none", dest)
			return
		}
		debugClick("dispatch dest=%q route=anchor", dest)
		if block, ok := st.anchorLookup(anchor); ok {
			st.JumpToBlock(block)
		}
		return
	}
	if urlSafe(dest) {
		debugClick("dispatch dest=%q route=url", dest)
		if st.OpenURL != nil {
			st.OpenURL(dest)
		}
		return
	}
	if looksLikeScheme(dest) {
		debugClick("dispatch dest=%q route=none", dest)
		return
	}
	debugClick("dispatch dest=%q route=local", dest)
	// Neither anchor nor scheme: a local path, markdown or not. Whether
	// the target exists is the shell's call, which knows the document's
	// directory and what it can open.
	if st.OpenLocalLink != nil {
		st.OpenLocalLink(dest)
	}
}

// urlSafe reports whether the view may hand url to OpenURL: http, https
// and mailto, the set the HTML whitelist keeps; javascript:, file:, data:
// and friends open nothing.
func urlSafe(url string) bool {
	l := strings.ToLower(url)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") ||
		strings.HasPrefix(l, "mailto:")
}

// looksLikeScheme keeps the schemes the view refused to open from being
// mistaken for local files by the shell. A single letter before the colon
// is a Windows drive, as in C:/docs/readme.md, not a URI scheme.
func looksLikeScheme(dest string) bool {
	i := strings.IndexByte(dest, ':')
	if i < 0 {
		return false
	}
	if i == 1 {
		c := dest[0] | 0x20
		return c < 'a' || c > 'z'
	}
	return true
}

// linkDestOf returns the destination of the link whose text covers rune
// offset off of block i's run, or "" when the offset sits outside any
// link. The walk flattens the inlines to the run text the offsets
// address, so it is the one authority for which runes a link owns.
func linkDestOf(m *doc.Model, i, off int) string {
	var dest string
	walk(m.Inlines(i), style{}, func(text string, rs runStyle, kind runKind, link bool, d string) {
		if link && d != "" && off >= 0 && off < runeLen(text) {
			dest = d
		}
		// Every run advances the offset, link or not: the run text the
		// offsets address is all the runs joined.
		off -= runeLen(text)
	})
	return dest
}

// linkDestAt answers for a hit on a top-level block's run. Containers
// keep their text in leaf blocks, so a miss on the block's own inlines
// looks up the leaf holding that rune and reads its inlines instead.
func linkDestAt(m *doc.Model, block, off int) string {
	if dest := linkDestOf(m, block, off); dest != "" {
		return dest
	}
	leaf, leafOff := m.LeafAt(block, off)
	if leaf == block {
		return ""
	}
	return linkDestOf(m, leaf, leafOff)
}

// pointAt returns the document point under the handler's event and
// whether the view has rows to hit: the rows' handles give each block's
// rectangle of the committed frame, in window coordinates, the block's
// shaped text the rune. The event's position is the handler element's,
// the list's; the list's own rectangle turns it into a window point.
// Above or below the rows the point clamps to the nearest visible row's
// ends; a press clamps from above the window too, whose point the engine
// passes on below zero.
func (st *State) pointAt(m *doc.Model, ev ui.InputEvent, press bool) (selection.Point, bool) {
	if st.ctx == nil {
		return debugPoint(selection.Point{}, false)
	}
	rowsByBlock := st.rowHandles
	if len(rowsByBlock) == 0 {
		rowsByBlock = st.staleRows
	}
	if len(rowsByBlock) == 0 {
		return debugPoint(selection.Point{}, false)
	}
	listRect := st.List.Handle.Bounds(st.ctx)
	type hit struct {
		block int
		rect  ui.Rect
	}
	rows := make([]hit, 0, len(rowsByBlock))
	for block, handle := range rowsByBlock {
		rect := handle.Bounds(st.ctx)
		if rect.W <= 0 && rect.H <= 0 {
			continue
		}
		rows = append(rows, hit{block, rect})
	}
	if len(rows) == 0 {
		return debugPoint(selection.Point{}, false)
	}
	slices.SortFunc(rows, func(a, b hit) int { return cmp.Compare(a.rect.Y, b.rect.Y) })
	x, y := listRect.X+ev.X, listRect.Y+ev.Y
	first, last := rows[0], rows[len(rows)-1]
	if y < first.rect.Y || press && y < 0 {
		return debugPoint(selection.Point{Block: first.block}, true)
	}
	if y >= last.rect.Y+last.rect.H {
		return debugPoint(selection.Point{Block: last.block, Offset: runeLen(runText(m, last.block))}, true)
	}
	for _, row := range rows {
		if y < row.rect.Y+row.rect.H {
			return debugPoint(selection.Point{Block: row.block, Offset: st.offsetAt(m, row.block, row.rect, x, y)}, true)
		}
	}
	return debugPoint(selection.Point{Block: last.block, Offset: runeLen(runText(m, last.block))}, true)
}

// offsetAt returns the rune offset of a window point in a row. A row may
// draw several leaves, each in its own box past a marker, a quote bar or
// a cell's padding: pick the leaf whose box is nearest in y, so a point
// in a gap still lands on the line the reader aimed at, and shape that
// leaf at the width and alignment the frame drew it with.
func (st *State) offsetAt(m *doc.Model, block int, rect ui.Rect, x, y float32) int {
	var leaf int
	var hit hitText
	var box ui.Rect
	best := float32(0)
	found, inside := false, false
	for _, candidate := range st.rowLeaves[block] {
		h, ok := st.hitTexts[candidate]
		if !ok || h.h == nil {
			continue
		}
		b := h.h.Bounds(st.ctx)
		if b.W <= 0 || b.H <= 0 {
			continue
		}
		d := max(b.Y-y, y-(b.Y+b.H), 0)
		// Cells of one table row share their y: x decides which cell,
		// with the nearest line only answering points between cells.
		isInside := x >= b.X && x <= b.X+b.W
		if !found || (isInside && !inside) || (isInside == inside && d < best) {
			leaf, hit, box, best, found = candidate, h, b, d, true
			inside = isInside
		}
	}
	// The press that sees a new document drops the old spans before the
	// new frame is built. The old row's box still answers, so shape the
	// new text plainly to refill the cache for that one event.
	if !found {
		width := rect.W - rowClearance
		if width <= 0 {
			width = 10000
		}
		size := st.bodySize()
		if m.Block(block).Kind == parser.Heading {
			size = headingSize(size, m.Block(block).Level)
		}
		text := runText(m, block)
		layout := st.layout(block, text, width, size, ui.Start)
		if layout == nil {
			return 0
		}
		u16 := layout.IndexAt(ui.Point{X: x - rect.X, Y: y - rect.Y})
		base := 0
		if run, at := m.RunAt(block); run != nil {
			base = at
		}
		return base + runeOffset(text, u16)
	}
	// A heading shapes at its level's size, the body at its setting;
	// rows move between the two as the document edits, so the size rides
	// the key.
	size := st.bodySize()
	if m.Block(leaf).Kind == parser.Heading {
		size = headingSize(st.bodySize(), m.Block(leaf).Level)
	}
	layout := st.layout(leaf, hit.text, box.W, size, hit.align)
	if layout == nil {
		return 0
	}
	// A point exactly on a caret's edge can snap to the glyph before it;
	// half a DIP into the glyph picks the boundary the reader pointed at.
	px := min(max(x+0.5, box.X), box.X+box.W)
	py := min(max(y, box.Y), box.Y+box.H)
	u16 := layout.IndexAt(ui.Point{X: px - box.X, Y: py - box.Y})
	base := 0
	if run, at := m.RunAt(leaf); run != nil {
		base = at
	} else if m.RunOf(leaf) == nil {
		// A top-level paragraph owns a run but has no leafRun entry;
		// its text starts the run, so the offset needs no base.
		return 0
	}
	return base + runeOffset(hit.text, u16)
}

// runeOffset converts a UTF-16 offset in text to a rune offset, which is
// what the selection addresses.
func runeOffset(text string, u16 int) int {
	return utf8.RuneCountInString(text[:ui.UTF16ByteOffset(text, u16)])
}

func runeLen(text string) int { return len([]rune(text)) }

// ScrollView builds the whole document: a virtual list of the blocks. The
// list keeps its own scroll place; use State.List to scroll it, and the
// Handler is wired to the list here, so dragging over the view selects
// text while the wheel and the keys still scroll. Each row binds its
// block's handle, which the handler's hit reads. The model's search
// state is the authority here: it syncs the view's copy each frame, so
// SetSearch and ClearSearch on the model show up without further wiring.
func ScrollView(c *ui.Context, m *doc.Model, st *State) {
	var began time.Time
	if st.DebugFrame {
		began = time.Now()
	}
	st.debugDetail = 0
	defer func() {
		if !st.DebugFrame {
			return
		}
		elapsed := time.Since(began)
		if st.OnDebugBuild != nil {
			st.OnDebugBuild(elapsed)
		} else {
			debugView("build=%.1fms", viewMilliseconds(elapsed))
		}
	}()
	st.Matches = m.Matches
	st.Current = m.Current
	st.anchorModel = m
	st.layoutRoom = st.tableRoom(c)
	// The first frame records the model's version: the handler's staleness
	// check has nothing to drop before one was built.
	if st.docVersion == 0 {
		st.docVersion = m.Version()
	}
	// The links the frame draws are recorded as its visible rows build, so
	// the last frame's are dropped here. A press that invalidated a document
	// has finished reading the previous frame's rows by now.
	st.linkParas = st.linkParas[:0]
	st.hitTexts = nil
	st.rowLeaves = nil
	st.rowBlock = -1
	st.staleRows = nil
	// The glide writes the offset before the list is built, so its
	// TrackScroll takes the new place in this frame: a write after the list
	// exists reaches the container only after the list laid its rows out,
	// which writes the old place back.
	st.glide(c)
	list := ui.List(c, &st.List, m.Len(), func(r int) {
		st.Row(c, m, r)
	}).Grow(1).TrackScroll(&st.Scroll).Cursor(ui.CursorText)
	st.updateScrollPlace(c, list)
	// The handler takes the pointer for the drag selection and the wheel
	// for its glide, and returns false for the rest, so the list keeps
	// scrolling what the handler leaves it: touchpad drags, sideways
	// wheels, and every notch the inertia setting is off for.
	list.HandleInput(st.Handler(m))
	if st.Menu != nil {
		list.ContextMenu(func(menu *ui.Menu) { st.documentMenu(menu) })
	}
	if st.AnchorOf == nil {
		st.AnchorOf = anchorsOf(m)
	}
	st.scrollPendingAnchor(m)
	st.scrollPendingMatch(m)
}

// glide advances the wheel's inertia by this frame's step and writes the
// distance to the offset, then asks for the frame that steps again. A move
// of the offset it did not write wins: anything else that scrolled the view
// since its last write (a jump, a List command, the keys, a thumb drag, a
// reload) ends the glide before the two fight.
func (st *State) glide(c *ui.Context) {
	if !st.Inertia.active() {
		return
	}
	if st.Scroll.MaxY > 0 && st.Inertia.wroteMaxY == 0 {
		st.Inertia.wroteMaxY = st.Scroll.MaxY
	}
	if st.Scroll.Y != st.Inertia.wroteY {
		// A layout that measured rows it had only estimated moves the
		// content's end and, with it, the offset the list re-anchors to
		// (a flick up into unmeasured tall rows): a drift no larger than
		// the MaxY that moved with it is that reconciliation, not a move
		// the glide must yield to, so the glide re-syncs to it.
		dy, dm := st.Scroll.Y-st.Inertia.wroteY, st.Scroll.MaxY-st.Inertia.wroteMaxY
		if st.Inertia.wroteMaxY > 0 && (dy > 0) == (dm > 0) && absF(dy) <= absF(dm)+inertiaDriftSlack {
			st.Inertia.wroteY, st.Inertia.wroteMaxY = st.Scroll.Y, st.Scroll.MaxY
		} else {
			st.Inertia.stop()
			return
		}
	}
	now := c.Now()
	dt := now.Sub(st.Inertia.last)
	if st.Inertia.last.IsZero() {
		dt = inertiaFirstStep
	} else if dt <= 0 {
		// The clock did not move since the last step, as a second build of
		// one frame: no time passed, so nothing moves.
		c.AnimationFrame()
		return
	}
	dt = min(dt, inertiaMaxStep)
	st.Inertia.last = now
	distance := st.Inertia.step(dt, st.ScrollSpeed)
	if distance != 0 {
		next := st.Scroll.Y + distance
		// Below a zero MaxY the container has not laid the content out yet,
		// and MaxY is still 0: clamping there would pin the offset at the
		// top and stop a glide that is only starting.
		if st.Scroll.MaxY > 0 {
			next = max(0, min(next, st.Scroll.MaxY))
		}
		if next == st.Scroll.Y {
			// The edge holds the view: nothing more of this glide lands.
			st.Inertia.stop()
		} else {
			st.Scroll.Y, st.Inertia.wroteY, st.Inertia.wroteMaxY = next, next, st.Scroll.MaxY
		}
	}
	// The engine stops asking for frames once the event that started the
	// glide is handled: the glide asks for its own.
	c.AnimationFrame()
}

// updateScrollPlace reads the scroll place the last laid-out frame left
// in st.Scroll into the fractions the shell draws from: the bar's fill
// and the jump buttons' hiding. The values lag one frame behind the list
// they read, as the Rust version's read of scroll_offset does its own
// list; a frame's worth of lag at a wheel notch is invisible.
func (st *State) updateScrollPlace(c *ui.Context, list ui.Element) {
	if st.Scroll.MaxY <= 0 {
		st.Progress, st.AtTop, st.AtBottom = 0, true, true
		return
	}
	st.Progress = max(0, min(st.Scroll.Y/st.Scroll.MaxY, 1))
	st.AtTop = st.Scroll.Y <= 0.5
	st.AtBottom = st.Scroll.MaxY-st.Scroll.Y <= 0.5
}

// documentMenu fills the document area's context menu, in the Rust
// version's order: the editing commands, then the search and the reload,
// then the commands that act on the open file. The whole document is the
// menu's subject, wherever the click landed. The items stay the same with
// a nil action, which is what keeps the choice's place among them stable.
func (st *State) documentMenu(menu *ui.Menu) {
	a := st.Menu
	copyOn := a.HasSelection != nil && a.HasSelection()
	if menu.Item(locales.DocCopy()).Disabled(!copyOn).Chosen() {
		callAction(a.Copy)
	}
	if menu.Item(locales.DocSelectAll()).Chosen() {
		callAction(a.SelectAll)
	}
	menu.Separator()
	if menu.Item(locales.DocFind()).Chosen() {
		callAction(a.Find)
	}
	if menu.Item(locales.DocRefresh()).Chosen() {
		callAction(a.Refresh)
	}
	menu.Separator()
	if menu.Item(locales.DocRevealInSidebar()).Chosen() {
		callAction(a.Reveal)
	}
	if menu.Item(locales.DocOpenInFileManager()).Chosen() {
		callAction(a.OpenInFileManager)
	}
	if menu.Item(locales.DocCopyPath()).Chosen() {
		callAction(a.CopyPath)
	}
}

// callAction runs a menu action unless the shell left it nil.
func callAction(fn func()) {
	if fn != nil {
		fn()
	}
}

// JumpToBlock scrolls block to the view's top: the outline and a heading
// link both land on the heading itself, not merely somewhere in view.
func (st *State) JumpToBlock(block int) {
	st.ScrollTargetBlock = block
	st.ScrollTargetTop = true
}

// scrollPendingMatch scrolls to the block the current match or the outline
// picked, once per value it is set to: it finds the row that shows the
// block and hands it to the list. A search hit only needs to be in view;
// a heading jump aligns its top, which ScrollIntoView's least-scroll would
// park at the bottom whenever the heading sat below the viewport. It runs
// after the list built, so the row is measured when the frame lays out.
func (st *State) scrollPendingMatch(m *doc.Model) {
	if st.ScrollTargetBlock < 0 || st.ScrollTargetBlock == st.scrollTargetDone {
		st.ScrollTargetTop = false
		return
	}
	st.scrollTargetDone = st.ScrollTargetBlock
	top := st.ScrollTargetTop
	st.ScrollTargetTop = false
	for r := range m.Len() {
		if m.RowBlock(r).Index == st.ScrollTargetBlock {
			if top {
				st.List.ScrollTo(r, ui.Start)
			} else {
				st.List.ScrollIntoView(r)
			}
			return
		}
	}
}

// Row builds the row of the r-th top-level block, binding the block's
// handle to it for the pointer's hit, then renders the block. ScrollView
// calls it; a caller that builds its own list calls it from its row
// callback the same way, so Handler's hit sees the rows. The handle is
// the block's across frames, so its Bounds answers between them. The
// column wrapper keeps the row semantics the list's row box gave the
// block: children stretch across.
func (st *State) Row(c *ui.Context, m *doc.Model, r int) {
	block := m.RowBlock(r).Index
	st.ctx = c
	var began time.Time
	if st.DebugRows {
		began = time.Now()
	}
	defer func() {
		if st.DebugRows {
			st.debugDetailLog("row=%d build=%.1fms", block, viewMilliseconds(time.Since(began)))
		}
	}()
	if st.rowHandles == nil {
		st.rowHandles = map[int]*ui.Handle{}
	}
	handle := st.rowHandles[block]
	if handle == nil {
		handle = &ui.Handle{}
		st.rowHandles[block] = handle
	}
	// The right padding keeps the row's text clear of the scrollbar: the
	// shell pads the content's right edge 0 so the scrollbar hugs the
	// window's edge, and the clearance happens here instead. The bottom
	// padding is the gap every block-level row shares, the Rust version's
	// paragraph_gap: 1rem of air under each block. The handle binds the
	// padded column, whose width the hit shapes the text at.
	newColumn := func() ui.Element {
		col := ui.Column(c).Padding(0, rowClearance, blockGap, 0)
		col.Bind(handle)
		return col
	}
	if st.ContentWidth > 0 {
		// The row still spans the window, so the bar keeps to its edge;
		// only the column inside pulls in and centers. Grow with the cap,
		// not the cap alone: a column without a width shrinks to its
		// content, which would center each block by its own length. The
		// row is built before the column, which then attaches inside it.
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			newColumn().Grow(1).MaxWidth(st.ContentWidth).Children(func() {
				Render(c, m, st, block)
			})
		})
		return
	}
	newColumn().Children(func() {
		Render(c, m, st, block)
	})
}

// anchorsOf maps each heading block to its anchor, from the model's.
func anchorsOf(m *doc.Model) func(int) string {
	slugByBlock := map[int]string{}
	for _, h := range m.Headings() {
		slugByBlock[h.BlockIndex] = m.Anchor(h.BlockIndex)
	}
	return func(i int) string { return slugByBlock[i] }
}

// anchorIndex is the anchor lookups a linked image's "#anchor" needs:
// the model already answers it.
type anchorIndex interface {
	AnchorBySlug(slug string) (int, bool)
}

// Render builds the row of top-level block i.
func Render(c *ui.Context, m *doc.Model, st *State, i int) {
	// A caller that builds its own list renders top-level blocks here
	// without going through Row, and a split table repeats its header
	// cells in several slices. The outermost block names the row for
	// every leaf it draws; nested Render calls keep that name.
	if st.renderDepth == 0 {
		st.rowBlock = i
	}
	st.renderDepth++
	defer func() {
		st.renderDepth--
		if st.renderDepth == 0 {
			st.rowBlock = -1
		}
	}()
	b := m.Block(i)
	switch b.Kind {
	case parser.Heading:
		st.heading(c, m, i, b.Level)
	case parser.Paragraph:
		st.paragraph(c, m, i, style{})
	case parser.CodeBlock:
		st.codeBlock(c, m, i)
	case parser.Table:
		st.table(c, m, i)
	case parser.Quote:
		st.quote(c, m, i)
	case parser.List:
		st.list(c, m, i, b, 0)
	case parser.ThematicBreak:
		ui.Box(c).Height(2).Background(st.tokens(c).border).AlignSelf(ui.Stretch)
	case parser.HTMLBlock:
		st.htmlBlock(c, m, i)
	case parser.FootnoteDefinition:
		// The note's text renders here, its children in muted text; the
		// reference in the citing text is only the [^label] mark.
		st.mutedChildren(c, m, i)
	default:
		// A math block (no TeX typesetting, ticket #17), an unmapped or
		// unknown kind degrades to its source lines, so content never
		// vanishes into a blank row.
		st.sourceBlock(c, m, i)
	}
}

const (
	fontMono = "monospace"

	// defaultBodySize is the body's size without a setting: the Rust
	// reader's base, the font_size setting rides over it.
	defaultBodySize = float32(15)

	// blockGap is the air under every block-level row: the Rust version's
	// paragraph_gap, 1rem. A container spaces its own children, so only a
	// block-level element takes it.
	blockGap = float32(16)

	// rowClearance is the room a row keeps clear on the right for the
	// list's overlay scrollbar: the shell gives the content no right
	// padding so the bar hugs the window's edge, and the row carries the
	// clearance itself. The frontmatter card, which sits above the list
	// rather than in it, takes the same room as its right margin.
	rowClearance = float32(16)

	// codeBlockPadding is the room inside a code block's panel: the Rust
	// version's p_3.
	codeBlockPadding = float32(12)

	// inlineCodeScale shrinks inline code a little, a monospaced run
	// reading wider than the text around it at the same size;
	// inlineCodePadding and inlineCodeRadius are the chip's inline box.
	inlineCodeScale   = 0.95
	inlineCodePadding = float32(3)
	inlineCodeRadius  = float32(3)
	// quoteBarTint is how far the accent tints the quote's bar off the
	// border's gray: the Rust version's secondary_active, low in
	// saturation.
	quoteBarTint = 0.55

	// maxImageHeight is the height cap an image draws under, the Rust
	// version's max_h(px(2000)): a tall screenshot shows near whole
	// instead of pressing the page into a letterbox (the old 400 did).
	maxImageHeight = float32(2000)

	// tableBaseSize is the table text's size at the default body: both
	// docTokens.tableSize and tableColumnWidths measure scale from it.
	tableBaseSize = float32(14)

	// defaultMonoSize and defaultRadius stand in for a theme or a state
	// that names neither.
	defaultMonoSize = float32(13)
	defaultRadius   = float32(6)
)

// docTokens is the document's slice of the theme: the tokens the blocks
// draw with, mapped once instead of scattered over the builders. The
// Rust version reads the same roles out of gpui-component's Theme, whose
// token names differ from mygo's:
//
//	body text   theme.Text            (Rust foreground)
//	muted text  theme.TextMuted       (Rust muted_foreground)
//	panels      theme.Surface         (Rust muted: code blocks, table heads)
//	inline code the code block's panel (Rust accent)
//	quote bar   accent faded into the border (Rust secondary_active)
//	links       theme.Accent         (Rust link)
//	grid, rules theme.Border         (Rust border)
type docTokens struct {
	text     ui.Color
	muted    ui.Color
	panel    ui.Color
	inline   ui.Color
	quote    ui.Color
	link     ui.Color
	border   ui.Color
	radius   float32
	body     float32
	monoSize float32
	sans     string
	mono     string
}

// tokens maps the window's theme and the document's settings onto the
// document's roles.
func (st *State) tokens(c *ui.Context) docTokens {
	t := c.Theme()
	radius := t.Radius
	if radius <= 0 {
		radius = defaultRadius
	}
	monoSize := st.MonoFontSize
	if monoSize <= 0 {
		monoSize = defaultMonoSize
	}
	body := st.FontSize
	if body <= 0 {
		body = defaultBodySize
	}
	panel := codePanelBackground(t)
	return docTokens{
		text:     t.Text,
		muted:    t.TextMuted,
		panel:    panel,
		inline:   panel,
		quote:    t.Border.Mix(t.Accent, quoteBarTint),
		link:     t.Accent,
		border:   t.Border,
		radius:   radius,
		body:     body,
		monoSize: monoSize,
		sans:     st.FontFamily,
		mono:     st.MonoFontFamily,
	}
}

// bodySize is the body's size without a context, for hit testing: the
// setting's, over the default.
func (st *State) bodySize() float32 {
	if st.FontSize > 0 {
		return st.FontSize
	}
	return defaultBodySize
}

// inlineCode dresses a span as inline code: a monospaced run in a rounded
// chip on the code block's panel fill, with no border beyond the chip's own.
func (tk docTokens) inlineCode(sp ui.Span) ui.Span {
	sp.Font = tk.monoFamily()
	sp.Size *= inlineCodeScale
	sp.Background = tk.inline
	sp.Radius = inlineCodeRadius
	sp.PaddingX = inlineCodePadding
	return sp
}

// codePanelBackground is the fill of the surface box behind source-like
// blocks. Inline code uses it too: both are code, so their ground matches.
func codePanelBackground(t *ui.Theme) ui.Color {
	// The document sits on a card now: a pure Surface panel would disappear
	// into its white face, so it steps toward the hover tint.
	return t.Surface.Mix(t.SurfaceHover, 0.45)
}

// monoFamily is the family the mono text draws with: the setting's, or
// the hardcoded monospace default.
func (tk docTokens) monoFamily() string {
	if tk.mono != "" {
		return tk.mono
	}
	return fontMono
}

// tableSize is the table text's size: 14 at the default body, riding
// the body's scale as the headings do. tableColumnWidths measures at
// the same ratio.
func (tk docTokens) tableSize() float32 { return tableSizeAt(tk.body) }

// tableSizeAt is the table's font size for a body of the given size: the
// base table size scaled the way the headings scale, the one expression
// tableSize and tableColumnWidths share.
func tableSizeAt(body float32) float32 {
	return tableBaseSize * body / defaultBodySize
}

// style is the base style of a run of spans.
type style struct {
	size      float32
	weight    int
	color     ui.Color
	underline bool
	italic    bool
	strike    bool
}

// runStyle is the style one walk run draws with: the block's style with
// the inline emphasis picked up on the way down to it. Splits from style
// because a leaf run cannot restate the block's size and color, only
// carry the emphasis on.
type runStyle struct {
	size      float32
	weight    int
	color     ui.Color
	underline bool
	italic    bool
	strike    bool
}

// inner copies a style for the inlines it wraps: a block's underline
// (a link's, today) marks the whole block, the emphasis bits reset, an
// emphasis node turns its own on as the walk descends into it.
func (s style) inner() runStyle {
	return runStyle{size: s.size, weight: s.weight, color: s.color}
}

func (st *State) heading(c *ui.Context, m *doc.Model, i, level int) {
	s := style{weight: headingWeight(level)}
	s.size, s.color = headingStyle(c, st, level)
	st.richParagraph(c, m, i, s, true)
}

// headingWeight is the level's font weight, the Rust renderer's ladder:
// h1 stands out alone at bold, h2-h5 share semibold and h6 lands at
// medium, just above the body's 400 (src/text/node.rs:1828-1835). A
// non-heading level reads as body.
func headingWeight(level int) int {
	switch {
	case level <= 0:
		return 400
	case level == 1:
		return 700
	case level <= 5:
		return 600
	default:
		return 500
	}
}

func (st *State) paragraph(c *ui.Context, m *doc.Model, i int, s style) {
	st.richParagraph(c, m, i, s, false)
}

// headingSize is the font size of a heading's level, for a body of the
// given size. Ticket #19 keeps ticket #18's absolute 28/22/18/16/15/14
// (a body of 15) and scales them by body/15, so the whole page grows
// with the font_size setting: h1 is 1.87x, h2 1.47x, h3 1.2x, h4 1.07x,
// h5 1x and h6 0.93x of the body. A body of 15 reproduces the old
// numbers; headingStyle colors with the same function.
func headingSize(body float32, level int) float32 {
	if body <= 0 {
		body = defaultBodySize
	}
	scale := body / defaultBodySize
	var size float32
	switch level {
	case 1:
		size = 28
	case 2:
		size = 22
	case 3:
		size = 18
	case 4:
		size = 16
	case 5:
		size = 15
	default:
		size = 14
	}
	return size * scale
}

func headingStyle(c *ui.Context, st *State, level int) (float32, ui.Color) {
	size := headingSize(st.bodySize(), level)
	if level > 5 || level <= 0 {
		return size, c.Theme().TextMuted
	}
	return size, c.Theme().Text
}

// richParagraph builds block i's text as styled spans, heading when it is
// one, so it gets its role.
func (st *State) richParagraph(c *ui.Context, m *doc.Model, i int, s style, heading bool) {
	tk := st.tokens(c)
	if s.size == 0 {
		s.size = tk.body
	}
	if s.weight == 0 {
		s.weight = 400
	}
	if s.color == (ui.Color{}) {
		s.color = tk.text
	}
	if images := m.Images(i); len(images) > 0 {
		st.images(c, i, images)
		return
	}
	pieces := st.pieces(c, m, i, s)
	if st.DebugSpans {
		count := 0
		for _, p := range pieces {
			count += len(p.spans)
		}
		st.debugDetailLog("spans block=%d count=%d", i, count)
	}
	el := st.linkText(c, i, pieces, ui.Font{Family: tk.sans, Features: "tnum"}, ui.Start).
		AlignSelf(ui.Stretch).MinWidth(0)
	if heading {
		el.Role(ui.RoleHeading).Level(m.Block(i).Level)
	}
}

// spans walks block i's inlines into styled spans, drawing the selection
// and the matches over the text.
func (st *State) spans(c *ui.Context, m *doc.Model, i int, s style) []ui.Span {
	pieces := st.pieces(c, m, i, s)
	spans := []ui.Span{}
	for _, p := range pieces {
		spans = append(spans, p.spans...)
	}
	return spans
}

// piece is a run of a block's text that shares a link destination: one
// link's words, or the prose between links. The render builds each link as
// an inline element of its own, so the engine lays its words out and the
// pointer takes the hand over them. The overlays name runes of the whole
// leaf; a piece keeps its share of them for its own text element.
type piece struct {
	dest     string
	spans    []ui.Span
	segments []segment
}

// pieces walks block i's inlines into pieces. The spans of a piece's text
// joined, piece after piece, are the block's run text in doc's run table,
// rune for rune: the offsets the selection, the cuts and the search
// address stay the ones the walk made.
func (st *State) pieces(c *ui.Context, m *doc.Model, i int, s style) []piece {
	tk := st.tokens(c)
	leaf, base := runBase(m, i)
	type run struct {
		span ui.Span
		dest string
		at   int
	}
	var runs []run
	at := 0
	walk(m.Inlines(i), s, func(text string, rs runStyle, kind runKind, link bool, dest string) {
		if text == "" {
			return
		}
		st := rs
		if st.color == (ui.Color{}) {
			st.color = tk.text
		}
		if link {
			// A link reads as ui.Link does, the accent color underlined.
			st.color = tk.link
			st.underline = true
		}
		sp := ui.Span{Text: text, Size: st.size, Weight: st.weight, Color: st.color,
			Italic: st.italic, Underline: st.underline, Strikethrough: st.strike}
		switch kind {
		case runCode:
			// Code is the chip: the Rust version highlights it on the
			// theme's accent.
			sp = tk.inlineCode(sp)
		case runLiteral:
			// Inline HTML, math and a footnote's mark are source, not
			// prose: muted, a touch smaller, no chip.
			sp.Color = tk.muted
			sp.Size *= inlineCodeScale
		}
		d := ""
		if link {
			d = dest
		}
		runs = append(runs, run{span: sp, dest: d, at: at})
		at += runeLen(text)
	})
	out := make([]piece, 0, len(runs))
	for k := 0; k < len(runs); {
		j := k + 1
		for j < len(runs) && runs[j].dest == runs[k].dest {
			j++
		}
		spans := make([]ui.Span, 0, j-k)
		for _, r := range runs[k:j] {
			spans = append(spans, r.span)
		}
		segs := st.overlayRun(c, leaf, base+runs[k].at, spans)
		// The segments go into the piece before the tints dye the spans: a
		// tinted span makes chipRanges carve its whole run out of them, and
		// localSegments would shift them a second time, dropping the
		// overlays past the first piece.
		segments := localSegments(segs, runs[k].at, runeLen(joinSpans(spans)))
		if runs[k].dest != "" {
			tintLinkSpans(c, spans, segs)
		}
		tintChipSpans(c, spans, segs)
		out = append(out, piece{dest: runs[k].dest, spans: spans, segments: segments})
		k = j
	}
	return out
}

// hitText is the shaping input a frame handed to ui.RichText for one
// leaf: top names the row holding it, and h is the leaf text element,
// whose box carries the marker, padding and alignment offsets.
type hitText struct {
	spans []ui.Span
	font  ui.Font
	text  string
	top   int
	align ui.Align
	h     *ui.Handle
}

// spanStamp is the cheap identity of a shaped span set: its length and
// first and last spans. The overlay no longer splits spans, so a stamp
// mismatch means the text or style really changed, not merely that a
// frame rebuilt the slice.
type spanStamp struct {
	n     int
	first ui.Span
	last  ui.Span
}

func stampOf(spans []ui.Span) spanStamp {
	if len(spans) == 0 {
		return spanStamp{}
	}
	return spanStamp{n: len(spans), first: spans[0], last: spans[len(spans)-1]}
}

// highlightDraw paints the selection and search rectangles a text layout
// found for its rune ranges, before the element's glyphs. The text keeps
// its own spans, so a chip's padding is charged only once and the line
// cannot shift while the selection crosses it. Ranges the link children
// carry as their own span ground are carved out: on the GPU path the
// children sit over this element's rectangles, and filling their share
// again would darken it twice.
func (st *State) highlightDraw(leaf int, spans []ui.Span, font ui.Font, align ui.Align, segs []segment, dx, dy float32) func(*ui.Painter, ui.Rect) {
	// The plain spans carve: the spans the draw receives may already ride
	// the chip or link tint, and chipRanges reads Background, so feeding
	// them back would carve every tinted run out of the rectangles.
	segs = cutLinkSpans(spans, segs)
	if len(segs) == 0 {
		return nil
	}
	text := joinSpans(spans)
	return func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		size := font.Size
		if size <= 0 {
			size = st.bodySize()
		}
		layout := st.layoutWith(leaf, text, spans, font, r.W, size, align)
		if layout == nil {
			return
		}
		t := p.Theme()
		chips := chipRanges(spans)
		for _, s := range segs {
			_, bg := s.color(t)
			if bg.A == 0 {
				continue
			}
			paint := func(from, to int) {
				if from >= to {
					return
				}
				rangeRunes := ui.TextInputRange{Start: utf16Units(text, from), End: utf16Units(text, to)}
				for _, q := range layout.SelectionRects(rangeRunes) {
					if q.W <= 0 || q.H <= 0 {
						continue
					}
					p.Fill(ui.Rect{X: r.X + q.X + dx, Y: r.Y + q.Y + dy, W: q.W, H: q.H}, bg, 3)
				}
			}
			// A tinted chip paints its own ground above this callback, so
			// painting under it again would darken it twice.
			at := s.from
			for _, chip := range chips {
				if chip.to <= at || chip.from >= s.to {
					continue
				}
				if chip.from > at {
					paint(at, min(chip.from, s.to))
				}
				at = max(at, chip.to)
			}
			paint(at, s.to)
		}
	}
}

// cutLinkSpans carves the ranges the link children tint out of an
// overlay: linkText paints the children's share of it as span ground,
// which sits over whatever the overlay fills under the glyphs.
func cutLinkSpans(spans []ui.Span, segs []segment) []segment {
	cover := chipRanges(spans)
	if len(cover) == 0 {
		return segs
	}
	out := segs[:0]
	for _, s := range segs {
		at := s.from
		for _, c := range cover {
			if c.to <= at || c.from >= s.to {
				continue
			}
			if c.from > at {
				out = append(out, segment{at, min(c.from, s.to), s.kind})
			}
			at = max(at, c.to)
		}
		if at < s.to {
			out = append(out, segment{at, s.to, s.kind})
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// linkText builds block i's text as one element: its prose as spans, and
// each link as an inline element of its own, which the engine lays into
// the paragraph, hits over the words' own boxes and gives the hand cursor.
// The element records what it laid out, which the hit shapes again the
// same way to read the links' boxes out of the committed frame. A text
// without a link stays the plain spans it always was.
func (st *State) linkText(c *ui.Context, i int, pieces []piece, font ui.Font, align ui.Align) ui.Element {
	spans := make([]ui.Span, 0, len(pieces))
	var segs []segment
	linked := false
	at := 0
	for _, p := range pieces {
		spans = append(spans, p.spans...)
		for _, s := range p.segments {
			segs = append(segs, segment{at + s.from, at + s.to, s.kind})
		}
		at += runeLen(joinSpans(p.spans))
		linked = linked || p.dest != ""
	}
	draw := st.highlightDraw(i, spans, font, align, segs, 0, 0)
	if st.linkParaHandles == nil {
		st.linkParaHandles = map[leafKey]*ui.Handle{}
	}
	// A split table repeats its header cells in several rows: the same
	// leaf needs one handle per row, since mygo forbids binding one to
	// two controls in a build.
	key := leafKey{top: st.rowBlock, leaf: i}
	paraHandle := st.linkParaHandles[key]
	if paraHandle == nil {
		paraHandle = &ui.Handle{}
		st.linkParaHandles[key] = paraHandle
	}
	if st.hitTexts == nil {
		st.hitTexts = map[int]hitText{}
	}
	st.hitTexts[i] = hitText{spans: spans, font: font, text: joinSpans(spans),
		top: st.rowBlock, align: align, h: paraHandle}
	if st.rowLeaves == nil {
		st.rowLeaves = map[int][]int{}
	}
	if st.rowBlock >= 0 {
		st.rowLeaves[st.rowBlock] = append(st.rowLeaves[st.rowBlock], i)
	}
	var title ui.Element
	if !linked {
		title = withFont(ui.RichText(c, spans...), font)
	} else {
		title = withFont(ui.RichText(c), font)
	}
	if draw != nil {
		title.Draw(draw)
	}
	title = title.Bind(paraHandle)
	if !linked {
		return title
	}
	rec := linkPara{block: i, spans: spans, text: joinSpans(spans), font: font, align: align, h: paraHandle}
	at, seg := 0, 0
	title.Children(func() {
		for _, p := range pieces {
			n := 0
			for _, sp := range p.spans {
				n += runeLen(sp.Text)
			}
			if p.dest == "" {
				ui.RichText(c, p.spans...)
				at += n
				continue
			}
			if st.linkSegHandles == nil {
				st.linkSegHandles = map[leafKey][]*ui.Handle{}
			}
			segs := st.linkSegHandles[key]
			for len(segs) <= seg {
				segs = append(segs, &ui.Handle{})
			}
			st.linkSegHandles[key] = segs
			h := segs[seg]
			seg++
			ui.RichText(c, p.spans...).Cursor(ui.CursorPointer).Tooltip(linkTip(p.dest)).Bind(h)
			rec.segs = append(rec.segs, linkSeg{dest: p.dest, from: at, to: at + n, h: h})
			at += n
		}
	})
	st.linkParas = append(st.linkParas, rec)
	if st.DebugLinks && len(rec.segs) > 0 {
		st.debugDetailLog("links block=%d count=%d first=%q", i, len(rec.segs), rec.segs[0].dest)
	}
	return title
}

// linkTip shows the destination as the document wrote it: a relative path
// stays relative, and an anchor stays an anchor. Long ones are cut in the
// middle so the tip keeps its head and tail within a couple of lines.
func linkTip(dest string) string {
	const maxRunes = 120
	r := []rune(dest)
	if len(r) <= maxRunes {
		return dest
	}
	const tail = 24
	return string(r[:maxRunes-tail-3]) + "..." + string(r[len(r)-tail:])
}

// withFont applies a text element's font: a family, its features and a size
// where the font names one, the paragraphs leaving the size to their spans.
func withFont(el ui.Element, f ui.Font) ui.Element {
	if f.Family != "" {
		el = el.Font(f.Family)
	}
	if f.Features != "" {
		el = el.FontFeatures(f.Features)
	}
	if f.Size > 0 {
		el = el.FontSize(f.Size)
	}
	return el
}

// joinSpans returns the text of spans joined, as the run text holds it.
func joinSpans(spans []ui.Span) string {
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// runKind says how a run of inline text reads.
type runKind uint8

const (
	// runPlain is prose, the body text.
	runPlain runKind = iota
	// runCode is inline code: a monospaced run on its chip.
	runCode
	// runLiteral is source the view shows but does not typeset: inline
	// HTML, math, a footnote's mark. It reads muted.
	runLiteral
)

// walk flattens inlines to runs of text, handing each run the inline
// style in force where it sits (weight, italics, strikethrough) and
// marking code, literals and links. The spans' texts joined are the
// block's run text in doc's run table, rune for rune: the offsets of the
// selection, the cuts and the search all address that text. LineBreak and
// FootnoteRef follow parser.PlainText (a break is a space, a note is
// "[^label]"); an image's alt text stays in the text, as PlainText's
// flat walk over the inline array emits it too.
func walk(in []parser.Inline, s style, fn func(text string, rs runStyle, kind runKind, link bool, dest string)) {
	rs := s.inner()
	rs.underline = s.underline
	walkRange(in, 0, len(in), rs, fn)
}

// walkRange walks in[from:to) as one subtree in style s. A node's Next
// names the flat array the parser returned for the whole block, not the
// slice a recursion holds, so the children's range reads the absolute
// Next and clamps it to the subtree's end: a nested image inside a link,
// [![a](b)](c), keeps the flat Next of its parent's end, and slicing a
// slice off it with the raw Next both panics and loses nodes. An end
// past the subtree's own (a malformed table the streaming parser has
// not healed yet) clamps too, so a bad index can never reach out of the
// array the walk was handed.
func walkRange(in []parser.Inline, from, to int, s runStyle, fn func(text string, rs runStyle, kind runKind, link bool, dest string)) {
	for k := from; k < to; k++ {
		n := &in[k]
		end := n.Next
		if end > to {
			end = to
		}
		if end < k {
			end = k
		}
		// An emphasis node turns its own bit on and leaves the rest as it
		// came in, so nesting composes, **bold with *italic* inside** and
		// the like.
		switch n.Kind {
		case parser.Text:
			fn(n.Text, s, runPlain, false, "")
		case parser.SoftBreak:
			fn(" ", s, runPlain, false, "")
		case parser.LineBreak:
			fn(" ", s, runPlain, false, "")
		case parser.Code:
			fn(n.Text, s, runCode, false, "")
		case parser.Emphasis:
			inner := s
			inner.italic = true
			walkRange(in, k+1, end, inner, fn)
		case parser.Strong:
			inner := s
			inner.weight = 700
			walkRange(in, k+1, end, inner, fn)
		case parser.Strikethrough:
			inner := s
			inner.strike = true
			walkRange(in, k+1, end, inner, fn)
		case parser.Link:
			walkRange(in, k+1, end, s, func(text string, rs runStyle, kind runKind, link bool, dest string) {
				fn(text, rs, kind, true, n.Dest)
			})
		case parser.Image:
			// Its description stands for it within the text.
			walkRange(in, k+1, end, s, func(text string, rs runStyle, kind runKind, link bool, dest string) {
				fn(text, rs, kind, false, "")
			})
		case parser.HTML, parser.Math:
			fn(n.Text, s, runLiteral, false, "")
		case parser.FootnoteRef:
			fn("[^"+n.Text+"]", s, runLiteral, false, "")
		}
		if n.Next > k {
			k = n.Next - 1
		}
	}
}

// overlaySegments names the runes the selection and the matches cover
// in block i's run, for tests that check the highlights of a leaf.
func (st *State) overlaySegments(c *ui.Context, m *doc.Model, i int, spans []ui.Span) []segment {
	leaf, off := runBase(m, i)
	return st.overlayRun(c, leaf, off, spans)
}

// overlayRun returns the runes of the run of top-level block leaf, at
// rune offset off for a nested piece, covered by the selection and the
// matches. It leaves the spans alone: the text element paints these
// ranges as rectangles under its glyphs.
func (st *State) overlayRun(c *ui.Context, leaf, off int, spans []ui.Span) []segment {
	var cuts []cut
	if st.Selection.set {
		start, end := st.Selection.start, st.Selection.end
		// A leaf between the endpoints is wholly selected; only the
		// endpoint leaves cut at their endpoint's offset.
		if start.Block <= leaf && leaf <= end.Block && start.Before(end) {
			from, to := 0, math.MaxInt
			if leaf == start.Block {
				from = start.Offset
			}
			if leaf == end.Block {
				to = end.Offset
			}
			cuts = append(cuts, cut{from, to, cutSelection})
		}
	}
	for k, match := range st.Matches {
		if match.Block != leaf {
			continue
		}
		kind := cutMatch
		if k == st.Current {
			kind = cutCurrent
		}
		cuts = append(cuts, cut{match.Start, match.End, kind})
	}
	if len(cuts) == 0 {
		return nil
	}
	// Shift the run coordinates into the leaf's; mergeCuts clips what
	// reaches past either end of the text the element drew.
	shifted := cuts[:0]
	for _, c := range cuts {
		c.from -= off
		c.to -= off
		if c.to > 0 {
			shifted = append(shifted, c)
		}
	}
	if len(shifted) == 0 {
		return nil
	}
	return mergeCuts(shifted, runeLen(joinSpans(spans)))
}

// tintChipSpans gives a covered chip the ground of the overlay above it.
// The chip stays one span: splitting it would charge its padding twice and
// move the line when the selection crosses it.
func tintChipSpans(c *ui.Context, spans []ui.Span, segs []segment) {
	at := 0
	for i := range spans {
		sp := &spans[i]
		if sp.Background != (ui.Color{}) {
			if kind, ok := coveringKind(segs, at, at+runeLen(sp.Text)); ok {
				_, sp.Background = segment{kind: kind}.color(c.Theme())
			}
		}
		at += runeLen(sp.Text)
	}
}

// tintLinkSpans gives a link piece's spans the ground of the overlay
// covering them: the piece becomes the link's inline child, which the
// engine composites over the paragraph on the GPU path, so the
// paragraph's rectangles pass under it unseen; a ground riding the
// child's own spans paints with the glyphs and shows. Only spans without
// their own background take it, so the chip keeps tintChipSpans' work.
func tintLinkSpans(c *ui.Context, spans []ui.Span, segs []segment) {
	at := 0
	for i := range spans {
		sp := &spans[i]
		if sp.Background == (ui.Color{}) {
			if kind, ok := coveringKind(segs, at, at+runeLen(sp.Text)); ok {
				_, sp.Background = segment{kind: kind}.color(c.Theme())
			}
		}
		at += runeLen(sp.Text)
	}
}

// coveringKind picks the overlay with the highest priority that touches a
// range, so the current match wins over the selection, which wins over a
// plain match.
func coveringKind(segs []segment, from, to int) (cutKind, bool) {
	var kind cutKind
	found := false
	for _, s := range segs {
		if s.from < to && s.to > from && (!found || cutPriority(s.kind) > cutPriority(kind)) {
			kind, found = s.kind, true
		}
	}
	return kind, found
}

// spanRange is a run of a text element's runes.
type spanRange struct{ from, to int }

// chipRanges names the runes whose background the spans paint themselves,
// so the highlight callback does not fill the same ground twice.
func chipRanges(spans []ui.Span) []spanRange {
	var out []spanRange
	at := 0
	for _, sp := range spans {
		if sp.Background != (ui.Color{}) && sp.Text != "" {
			out = append(out, spanRange{at, at + runeLen(sp.Text)})
		}
		at += runeLen(sp.Text)
	}
	return out
}

// localSegments shifts a leaf's segments into one piece's runes.
func localSegments(segs []segment, at, total int) []segment {
	if len(segs) == 0 {
		return nil
	}
	out := make([]segment, 0, len(segs))
	for _, s := range segs {
		from, to := max(s.from-at, 0), min(s.to-at, total)
		if from < to {
			out = append(out, segment{from, to, s.kind})
		}
	}
	return out
}

// cut is a run of a block's text to color.
type cut struct {
	from, to int
	kind     cutKind
}

type cutKind uint8

const (
	cutSelection cutKind = iota
	cutMatch
	cutCurrent
)

// segment is a colored run of the block's text.
type segment struct {
	from, to int
	kind     cutKind
}

func (s segment) color(t *ui.Theme) (ui.Color, ui.Color) {
	switch s.kind {
	case cutSelection:
		return t.AccentText, t.Selection
	case cutCurrent:
		return t.AccentText, t.Accent
	default:
		return t.Text, t.Focus
	}
}

// cutPriority ranks the overlays when they overlap: the current match
// over the selection, the selection over the other matches.
func cutPriority(k cutKind) int {
	switch k {
	case cutCurrent:
		return 3
	case cutSelection:
		return 2
	default:
		return 1
	}
}

// mergeCuts sorts the cuts by priority and clips the overlaps: where
// cuts cover the same runes the higher-priority one wins and the lower
// keeps only what the higher leaves, so a selection over the current
// match still shows the match around it.
func mergeCuts(cuts []cut, total int) []segment {
	slices.SortStableFunc(cuts, func(a, b cut) int {
		if p := cutPriority(b.kind) - cutPriority(a.kind); p != 0 {
			return p
		}
		return cmp.Compare(a.from, b.from)
	})
	var out []segment
	for _, c := range cuts {
		c.from = max(c.from, 0)
		c.to = min(c.to, total)
		if c.from >= c.to {
			continue
		}
		// The segments already taken outrank c; carve them out of it.
		at := c.from
		for _, s := range out {
			if s.to <= at || s.from >= c.to {
				continue
			}
			if s.from > at {
				out = append(out, segment{at, s.from, c.kind})
			}
			at = max(at, s.to)
		}
		if at < c.to {
			out = append(out, segment{at, c.to, c.kind})
		}
	}
	slices.SortFunc(out, func(a, b segment) int { return cmp.Compare(a.from, b.from) })
	return out
}

// images builds a row of pictures for the images of block i. An image
// a link wraps opens the link on a click, cursor and tooltip saying so;
// a bare picture does nothing.
func (st *State) images(c *ui.Context, i int, images []doc.Image) {
	ui.Row(c).Gap(8).AlignSelf(ui.Stretch).Children(func() {
		for _, img := range images {
			src := st.source(img.Dest)
			if src != nil {
				image := ui.Image(c, src).MaxWidthPercent(100).MaxHeight(maxImageHeight).Fit(ui.Contain).Radius(4)
				if img.Width > 0 && img.Height > 0 {
					// The HTML img's width/height attributes fix the box;
					// the max caps stay for the attrs' absence.
					image = image.Size(img.Width, img.Height)
				}
				if img.Link != "" {
					tip := img.Link
					image.Cursor(ui.CursorPointer).Tooltip(tip).OnClick(func() {
						st.openImageLink(img.Link)
					})
				}
				continue
			}
			label := img.Alt
			if label == "" {
				label = img.Dest
			}
			text := ui.Text(c, label).FontSize(st.tokens(c).monoSize).TextColor(st.tokens(c).muted)
			if img.Link != "" {
				text.Cursor(ui.CursorPointer).Tooltip(img.Link)
			}
		}
	})
}

// openImageLink opens a linked image's target as a text link does: the
// same dispatch as openLinkAt, minus the hit testing, which the image
// element has done.
func (st *State) openImageLink(dest string) {
	st.dispatchLink(dest)
}

// anchorLookup resolves a slug to a block through the anchor index, when
// one is in place; a bare State misses and the anchor stays dead.
func (st *State) anchorLookup(slug string) (int, bool) {
	if st.AnchorOf == nil || st.anchorModel == nil {
		return 0, false
	}
	return st.anchorModel.AnchorBySlug(slug)
}

// source loads and caches the image at url.
func (st *State) source(url string) ui.ImageSource {
	if st.LoadImage == nil {
		return nil
	}
	if src, ok := st.imageCache[url]; ok {
		return src
	}
	src, err := st.LoadImage(url)
	if st.imageCache == nil {
		st.imageCache = map[string]ui.ImageSource{}
	}
	if err != nil || src == nil {
		st.imageCache[url] = nil
		return nil
	}
	st.imageCache[url] = src
	return src
}

// codeBlock builds a fenced or indented code block, its lines tokenized by
// the language the fence names. The lines are one run in doc's run table,
// the text the search's matches address, so the matches cut the joined
// lines through the same overlay the paragraphs draw with.
func (st *State) codeBlock(c *ui.Context, m *doc.Model, i int) {
	t := c.Theme()
	ct := st.CodeTheme
	if ct == nil {
		ct = editor.DefaultTheme(t)
	}
	lang := editor.LanguageNamed(m.Language(i))
	// A mermaid block with a loader draws its diagram in the loader's
	// place; on failure it stays the source block, an error line above
	// saying why. Search hits in the source highlight only there: a
	// diagram carries no text to cut, so they stay counted but invisible
	// over the picture, a known limit. CJK tofu is fixed on Windows by
	// injecting system Microsoft YaHei (internal/mermaid/font.go); other
	// platforms may still tofu (TODO macOS PingFang, Linux fontconfig).
	if isMermaid(m.Language(i)) && st.LoadMermaid != nil {
		b, err := st.mermaidBitmap(strings.Trim(m.Lines(i), "\n"), mermaidTheme(c), mermaidScale(st))
		if err == nil {
			st.mermaidImage(c, b)
			return
		}
		// A failed diagram shows the three Rust-branch facts, the header,
		// the error and the kept source, then falls through to the block.
		mermaidErrorPanel(c, err)
	}
	lines := splitLines(m.Lines(i))
	spans := make([]ui.Span, 0, len(lines))
	for k, line := range lines {
		if k > 0 {
			spans = append(spans, ui.Span{Text: "\n"})
		}
		var toks []editor.Token
		if lang != nil && lang.Tokenizer != nil {
			toks, _ = lang.Tokenizer.Tokenize(line, 0, nil)
		}
		spans = append(spans, codeSpans(line, toks, ct, t.Text)...)
	}
	st.monoPanel(c, i, strings.TrimRight(m.Lines(i), "\n"), spans)
}

// monoPanel wraps spans in the surface box the source-like blocks share:
// a code block's tokenized lines, a math block's TeX, the source of any
// kind the view does not map. text is what the copy button copies; an
// empty text hides the button, and so does a view without CopyText.
func (st *State) monoPanel(c *ui.Context, i int, text string, spans []ui.Span) {
	tk := st.tokens(c)
	// The bottom padding sits inside the scroller rather than on the panel:
	// the horizontal scroll bar overlays the scroll box's last 9 DIPs, and
	// the block's whole bottom padding puts the last line above it instead
	// of under the thumb. The panel keeps its 12 DIPs either way.
	box := ui.Column(c).Background(tk.panel).Radius(tk.radius).
		Padding(codeBlockPadding, codeBlockPadding, 0, codeBlockPadding).
		AlignSelf(ui.Stretch).MinWidth(0)
	box.Children(func() {
		st.copyButton(c, i, text)
		// The line scrolls sideways rather than wrapping: a wrapped line
		// breaks the code's shape, and the source keeps its own line
		// breaks. A line that fits leaves the scroller idle.
		ui.ScrollHorizontal(c).Label("Code block").AlignSelf(ui.Stretch).Direction(ui.LeftToRight).Children(func() {
			col := ui.Column(c).Shrink(0).Padding(0, 0, codeBlockPadding, 0)
			col.Children(func() { st.monoBox(c, i, 0, spans) })
		})
	})
}

// monoBox lays spans out as one monospaced text in a surface box, cutting
// the overlays into them at off, the leaf's base in its run. NoWrap keeps
// every line whole: the panel around it scrolls the long ones.
func (st *State) monoBox(c *ui.Context, i, off int, spans []ui.Span) {
	if len(spans) == 0 {
		spans = append(spans, ui.Span{Text: " "})
	}
	tk := st.tokens(c)
	segs := localSegments(st.overlayRun(c, i, off, spans), off, runeLen(joinSpans(spans)))
	font := ui.Font{Family: tk.monoFamily(), Size: tk.monoSize}
	el := ui.RichText(c, spans...).Font(tk.monoFamily()).FontSize(tk.monoSize).
		MinWidth(0).NoWrap().Shrink(0)
	if draw := st.highlightDraw(i, spans, font, ui.Start, segs, 0, 0); draw != nil {
		el.Draw(draw)
	}
}

// copyFeedback is how long a code block's copy button shows that it
// copied, as the Rust version's two seconds.
const copyFeedback = 2 * time.Second

// copyButton builds the code block's copy button in the panel's top-right
// corner, off the layout so the code keeps its place under it. It copies
// text through CopyText, shows the accent check for copyFeedback, then
// asks for the frame that puts it back. The label stays for the tester
// and assistive technology; the tooltip names the action, which the icon
// alone no longer says.
func (st *State) copyButton(c *ui.Context, i int, text string) {
	if st.CopyText == nil || text == "" {
		return
	}
	tk := st.tokens(c)
	copied := st.copied(i, c)
	label := "Copy"
	tip := locales.CopyCodeTooltip()
	color := tk.muted
	if copied {
		label, tip, color = locales.Copied(), locales.Copied(), c.Theme().AccentText
	}
	// The card's corner toggle takes the outermost 34 DIPs; keep this
	// button clear of it when a code block is the document's first row.
	b := ui.ButtonBase(c).Label(label).Padding(4).Radius(5).
		AlignItems(ui.Center).Absolute().Right(6).Top(6).Tooltip(tip)
	if st.copyHandles == nil {
		st.copyHandles = map[int]*ui.Handle{}
	}
	if h := st.copyHandles[i]; h != nil {
		b.Bind(h)
	} else {
		h := &ui.Handle{}
		st.copyHandles[i] = h
		b.Bind(h)
	}
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	b.Children(func() {
		icon := copyIcon
		if copied {
			icon = checkIcon
		}
		ui.Icon(c, icon).Size(12, 12).TextColor(color)
	})
	if b.Clicked() {
		st.CopyText(text)
		st.copiedBlock, st.copiedAt = i, c.Now()
		c.After(copyFeedback)
	}
}

// copied reports whether block i's copy button still shows its feedback.
func (st *State) copied(i int, c *ui.Context) bool {
	return !st.copiedAt.IsZero() && st.copiedBlock == i && c.Now().Sub(st.copiedAt) < copyFeedback
}

// codeSpans splits one line of code into spans, one per token, colored
// by the code theme; a run the tokens leave takes the base color.
func codeSpans(line string, toks []editor.Token, ct *editor.Theme, base ui.Color) []ui.Span {
	spans := []ui.Span{}
	at := 0
	for _, tok := range toks {
		start, end := max(at, 0), min(tok.End, len(line))
		if end > start {
			spans = append(spans, ui.Span{Text: line[start:end], Color: ct.TokenColor(tok.Kind)})
		}
		at = end
	}
	if at < len(line) {
		spans = append(spans, ui.Span{Text: line[at:], Color: base})
	}
	return spans
}

func splitLines(s string) []string {
	s = strings.Trim(s, "\n")
	if s == "" {
		return []string{""}
	}
	return strings.Split(s, "\n")
}

// sourceBlock renders block i's raw lines as plain monospaced gray text:
// an unmapped or unstyled block kind falls back to its source.
func (st *State) sourceBlock(c *ui.Context, m *doc.Model, i int) {
	text := strings.TrimRight(m.Lines(i), "\n")
	spans := []ui.Span{{Text: text, Color: st.tokens(c).muted}}
	st.monoPanel(c, i, text, spans)
}

// mutedChildren draws the blocks nested in i in muted text, the note of
// a footnote definition, styled like a quote's text without its bar.
func (st *State) mutedChildren(c *ui.Context, m *doc.Model, i int) {
	tk := st.tokens(c)
	col := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
	col.Children(func() {
		for j := range m.Children(i) {
			if m.Block(j).Kind == parser.Paragraph {
				st.paragraph(c, m, j, style{color: tk.muted})
			} else {
				Render(c, m, st, j)
			}
		}
	})
}

// table builds a Markdown table as a grid of rows: a cell per column,
// ruled along every row and between every column, the header on a surface
// at weight 600. The grid fills the reading column: the Rust version sizes
// it to w_full with an estimated max width, so even short cells spread
// across the page instead of leaving its right side empty.
// A split table's slice renders as a table of its own: the header it
// carries opens bold on a surface, only the first slice carries one, and
// a "rows N-M of T" note closes a slice when the table has more slices.
// Slices measure their columns independently, so the widths can drift a
// little between slices of one table; the header repeats, which keeps the
// drift readable.
func (st *State) table(c *ui.Context, m *doc.Model, i int) {
	tk := st.tokens(c)
	widths := tableColumnWidths(st, m, i)
	ratios, estimated := tableColumnRatios(widths)
	// The Rust max width is an estimate in character units; on a wide
	// reading column it must not undo w_full for short tables.
	maxWidth := max(estimated, st.tableRoom(c))
	// The frame owns the radius and clips its rows to it: the header's
	// surface is one band across the row, so its square corners would
	// otherwise poke out of the frame's rounded ones.
	grid := ui.Column(c).Border(1, tk.border).Radius(tk.radius).Clip().
		FillWidth().MaxWidth(maxWidth).AlignSelf(ui.Start).MinWidth(0)
	aligns := m.Block(i).Align
	grid.Children(func() {
		rows := m.TableRows(i)
		for r, row := range rows {
			head, last := r == 0, r == len(rows)-1
			line := ui.Row(c)
			if head {
				// One background for the whole row, so the header reads as
				// a band: the cells carry no fill of their own.
				line.Background(tk.panel)
			}
			if !last {
				// The row's grid line; the last row's is the grid's own
				// bottom border.
				line.BorderWidth(0, 0, 1, 0).BorderColor(tk.border)
			}
			line.Children(func() {
				cells := m.TableCells(row)
				for k, cell := range cells {
					s := style{}
					if head {
						s.weight = 600
					}
					pieces := st.pieces(c, m, cell, s)
					// A Row centers its children, which would leave a cell as high
					// as its own text and break its rule at every shorter cell:
					// stretched, the cells fill the row's height instead.
					box := ui.Box(c).WidthPercent(ratios[min(k, len(ratios)-1)]*100).
						Padding(6, 10).AlignSelf(ui.Stretch).MinWidth(0)
					if k < len(cells)-1 {
						box.BorderWidth(0, 1, 0, 0).BorderColor(tk.border)
					}
					align := columnAlign(aligns, k)
					box.Children(func() {
						st.linkText(c, cell, pieces, ui.Font{Family: tk.sans, Size: tk.tableSize()}, align).
							MinWidth(0).AlignSelf(ui.Stretch).TextAlign(align)
					})
				}
			})
		}
		if b := m.Block(i); b.TableSlice && b.TableSliceFirst > 0 {
			from, to := b.TableSliceFirst+1, b.TableSliceFirst+len(rows)-1
			ui.Text(c, fmt.Sprintf("rows %d-%d of %d", from, to, b.TableTotalRows)).
				TextColor(tk.muted).FontSize(tk.monoSize).Padding(4, 10).
				BorderWidth(1, 0, 0, 0).BorderColor(tk.border)
		}
	})
}

// tableRoom is the reading column's content width: the row keeps
// rowClearance on the right for the overlay scrollbar, and the centered
// column caps the whole row before that clearance.
func (st *State) tableRoom(c *ui.Context) float32 {
	w, _ := c.Size()
	if st.ContentWidth > 0 {
		w = min(w, st.ContentWidth)
	}
	return max(0, w-rowClearance)
}

// Rust's table columns get weights of clamp(text length, 6, 150) + 3 and
// divide the grid in those proportions; its max width is the weight sum
// times nine pixels. MyGo's measurements are pixels, so undo the cell's
// 21 pixels of padding and rule before using them as character widths.
func tableColumnRatios(widths []float32) ([]float32, float32) {
	const (
		minWeight  = float32(6)
		maxWeight  = float32(150)
		padWeight  = float32(3)
		charPx     = float32(9)
		cellChrome = float32(21)
	)
	ratios := make([]float32, len(widths))
	total := float32(0)
	for k, w := range widths {
		weights := min(max((w-cellChrome)/charPx, minWeight), maxWeight) + padWeight
		ratios[k] = weights
		total += weights
	}
	if total <= 0 {
		for k := range ratios {
			ratios[k] = 1 / float32(len(ratios))
		}
		return ratios, 0
	}
	for k := range ratios {
		ratios[k] /= total
	}
	return ratios, total * charPx
}

// tableColumnWidths measures a table's cells to size each column to its
// widest cell, one shared width per column, so rows line up instead of
// stretching to share the row. A cell measures its plain text at the
// table's 14 with 20 for the padding and 1 for the column's right rule,
// capped at 300; a header cell measures bold, as it renders at weight 600,
// and a table without text takes the default 80.
func tableColumnWidths(st *State, m *doc.Model, table int) []float32 {
	// Measuring shapes every cell's text through DirectWrite with no
	// reuse (ui.ShapeText never caches), a cost of tens of ms on a big
	// acceptance-matrix table each frame it runs. The widths depend only
	// on the doc's Version and the measuring font, so cache them until
	// either moves.
	key := fmt.Sprintf("%d|%s|%g", m.Version(), st.FontFamily, st.bodySize())
	if st.tableWidthsKey != key || st.tableWidthsModel != m {
		st.tableWidths, st.tableWidthsKey, st.tableWidthsModel = map[int][]float32{}, key, m
	}
	if widths, ok := st.tableWidths[table]; ok {
		return widths
	}
	size := tableSizeAt(st.bodySize())
	widths := []float32{}
	for r, row := range m.TableRows(table) {
		weight := 400
		if r == 0 {
			weight = 600
		}
		for k, cell := range m.TableCells(row) {
			w := float32(81)
			if text := m.Plain(cell); text != "" {
				tw, _ := ui.ShapeText(text, ui.Font{Family: st.FontFamily, Size: size, Weight: weight}, 10000).Size()
				w = tw + 21
			}
			w = min(w, 300)
			for len(widths) <= k {
				widths = append(widths, 0)
			}
			widths[k] = max(widths[k], w)
		}
	}
	if st.tableWidths == nil {
		st.tableWidths = map[int][]float32{}
	}
	st.tableWidths[table] = widths
	return widths
}

// columnAlign maps a table column's delimiter row, :---: / ---: / :---,
// onto the alignment its cells draw with; a column past the delimiter row
// and one without colons read left, the markdown default.
func columnAlign(aligns []parser.Align, k int) ui.Align {
	if k >= len(aligns) {
		return ui.Start
	}
	switch aligns[k] {
	case parser.AlignCenter:
		return ui.Center
	case parser.AlignRight:
		return ui.End
	default:
		return ui.Start
	}
}

// quote builds a block quote with its bar.
func (st *State) quote(c *ui.Context, m *doc.Model, i int) {
	tk := st.tokens(c)
	box := ui.Row(c).PaddingStart(16).AlignSelf(ui.Stretch).MinWidth(0)
	box.BorderStartWidth(3).BorderColor(tk.quote)
	box.Children(func() {
		col := ui.Column(c).Gap(4).Grow(1).MinWidth(0)
		col.Children(func() {
			for _, j := range m.QuoteBlocks(i) {
				if m.Block(j).Kind == parser.Paragraph {
					st.paragraph(c, m, j, style{color: tk.muted})
				} else {
					Render(c, m, st, j)
				}
			}
		})
	})
}

// list builds a list, its items with markers or numbers, nested one level
// deeper. The nesting column already shifts each level past its parent,
// the Rust version's ml(rems(1.)) per nested list; depth drives the
// markers, as its list_item_prefix does: bullets step through
// listBullets, an ordered top level keeps numbers and its descendants
// run through letters. Task boxes take the level's marker width so the
// text lines up as it does beside a bullet.
func (st *State) list(c *ui.Context, m *doc.Model, i int, b doc.Block, depth int) {
	tk := st.tokens(c)
	col := ui.Column(c).Gap(2).AlignSelf(ui.Stretch).MinWidth(0)
	col.Children(func() {
		number := b.Number
		for _, item := range m.ListItems(i) {
			marker, _ := listPrefix(b.Ordered, &number, depth)
			row := ui.Row(c).Gap(4).AlignSelf(ui.Stretch).MinWidth(0).AlignItems(ui.Baseline)
			row.Children(func() {
				if item.Task != parser.NoTask {
					// A task item's box stands in for the bullet, as the Rust
					// version's checkbox replaces the marker.
					st.taskBox(c, item.Task, markerWidth(marker))
				} else {
					ui.Text(c, marker).Width(markerWidth(marker)).Font(tk.sans).
						FontSize(tk.body).TextColor(tk.muted).TextAlign(ui.End)
				}
				content := ui.Column(c).Gap(2).Grow(1).MinWidth(0)
				content.Children(func() {
					for j := range m.Children(item.Index) {
						child := m.Block(j)
						switch child.Kind {
						case parser.Paragraph:
							// An item's prose reads as body text: this row
							// inherits only the window's font, so the spans
							// must carry the body's size and family, or the
							// item draws a size down from a paragraph's.
							s := style{size: tk.body, weight: 400, color: tk.text}
							st.linkText(c, j, st.pieces(c, m, j, s), ui.Font{Family: tk.sans}, ui.Start)
						case parser.List:
							st.list(c, m, j, child, depth+1)
						default:
							Render(c, m, st, j)
						}
					}
				})
			})
		}
	})
}

// listBullets is the bullet of each nesting level, the Rust version's
// BULLETS. A level past the last keeps the last one's bullet.
var listBullets = [5]string{"▪", "•", "◦", "‣", "⁃"}

// listUpper and listLower name an ordered list's nested levels, the Rust
// version's NUMBERED_PREFIXES.
const (
	listUpper = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	listLower = "abcdefghijklmnopqrstuvwxyz"
)

// listPrefix is the marker of an item at depth, advancing *number: the
// item's position. Numbers at the top, cycling letters below, bullets
// elsewhere.
func listPrefix(ordered bool, number *int, depth int) (string, int) {
	if ordered {
		var s string
		ix := *number - 1
		switch {
		case depth <= 0:
			s = strconv.Itoa(*number) + "."
		case depth == 1:
			s = string(listUpper[ix%len(listUpper)]) + "."
		default:
			s = string(listLower[ix%len(listLower)]) + "."
		}
		*number++
		return s, 28
	}
	level := min(depth, len(listBullets)-1)
	return listBullets[level], 18
}

// markerWidth is the width a marker's column takes: room for the widest
// form the level's series reaches, so "10." and "27." keep their text
// lined up with single-digit rows.
func markerWidth(marker string) float32 {
	if len(marker) > 3 {
		return 28
	}
	return 18
}

// taskBoxSize is the task item's check box, a square the border frames
// when open and the accent fills with a check when done.
const taskBoxSize = float32(12)

// taskBox draws a task item's check box in the marker column, the width
// the list gives its markers so the item text lines up with a bulleted
// item's. The box aligns by its baseline, which an empty box takes from
// its bottom: it sits on the item's first line, not the row's bottom.
func (st *State) taskBox(c *ui.Context, task parser.Task, width float32) {
	tk := st.tokens(c)
	col := ui.Box(c).Width(width).AlignSelf(ui.Baseline)
	col.Children(func() {
		box := ui.Box(c).Size(taskBoxSize, taskBoxSize).Radius(3).Shrink(0)
		if task != parser.Checked {
			box.Border(1, tk.border)
			return
		}
		box.Background(tk.link).AlignItems(ui.Center).Justify(ui.Center)
		box.Children(func() {
			ui.Icon(c, checkIcon).Size(9, 9).TextColor(c.Theme().AccentText)
		})
	})
}

// pendingAnchorTries is the frames a pending cross-document anchor
// waits for its heading before the view gives up on it.
const pendingAnchorTries = 3

// ResetPendingAnchor arms slug as the cross-document anchor to scroll
// to once the document holds the heading, clearing any earlier wait.
func (st *State) ResetPendingAnchor(slug string) {
	st.PendingAnchor = slug
	st.pendingAnchorMisses = 0
}

// scrollPendingAnchor asks the list to scroll to the block the anchor
// names, once per anchor or version bump. A pending cross-document
// anchor resolves first: a hit promotes it to Anchor, a miss rides
// until pendingAnchorTries then drops.
func (st *State) scrollPendingAnchor(m *doc.Model) {
	if st.PendingAnchor != "" {
		slug := st.PendingAnchor
		if _, ok := m.AnchorBySlug(slug); ok {
			st.Anchor = slug
			st.PendingAnchor = ""
		} else if st.pendingAnchorMisses++; st.pendingAnchorMisses > pendingAnchorTries {
			st.PendingAnchor = ""
		}
	}
	if st.Anchor == "" || st.AnchorOf == nil {
		return
	}
	key := st.Anchor + "@" + strconv.Itoa(int(st.AnchorVersion))
	if st.anchorDone == key {
		return
	}
	for r, b := range m.Blocks() {
		if slug := st.AnchorOf(b.Index); slug == st.Anchor {
			st.List.ScrollTo(r, ui.Start)
			st.anchorDone = key
			return
		}
	}
}

// layoutKey is a layout cache's key: the leaf, the width, the font size
// and the alignment the text was shaped at. The size is in the key because
// a heading reshapes at its own size, not the body's, and rows move between
// them as the document edits.
type layoutKey struct {
	block int
	width float32
	size  float32
	align ui.Align
}

// textLayout is a shaped block of text with the key it was shaped at.
type textLayout struct {
	layout *ui.TextLayout
	width  float32
	stamp  spanStamp
}

// runText returns the text of top-level block i as the run table holds
// it, falling back to Plain for a block without a run of its own.
func runText(m *doc.Model, block int) string {
	if r := m.RunOf(block); r != nil {
		return r.Text
	}
	return m.Plain(block)
}

// layout shapes a drawn leaf at its box's width and alignment. A leaf
// without spans falls back to the run's plain text after a reload.
func (st *State) layout(block int, text string, width, size float32, align ui.Align) *ui.TextLayout {
	var spans []ui.Span
	var font ui.Font
	if hit, ok := st.hitTexts[block]; ok {
		spans, font = hit.spans, hit.font
	}
	return st.layoutWith(block, text, spans, font, width, size, align)
}

// layoutWith caches a shaped leaf only for the span set it was shaped
// from: the hit path and the overlay's rectangles must read the same
// geometry, even if an earlier frame drew different spans at this key.
func (st *State) layoutWith(block int, text string, spans []ui.Span, font ui.Font, width, size float32, align ui.Align) *ui.TextLayout {
	// The width a row can reach depends on the window and the reading
	// column's cap; a font change reshapes at new metrics. The mono font
	// and the chip's metrics move the runes too, so they ride the key.
	mono := st.MonoFontFamily
	if mono == "" {
		mono = fontMono
	}
	monoSize := st.MonoFontSize
	if monoSize <= 0 {
		monoSize = defaultMonoSize
	}
	layoutsKey := fmt.Sprintf("%g|%g|%s|%s|%g|%g|%g", st.layoutRoom, st.bodySize(),
		st.FontFamily, mono, monoSize, inlineCodeScale, inlineCodePadding)
	if st.layouts == nil || st.layoutsKey != layoutsKey {
		st.layouts, st.layoutsKey = map[layoutKey]*textLayout{}, layoutsKey
	}
	key := layoutKey{block: block, width: width, size: size, align: align}
	stamp := stampOf(spans)
	if entry := st.layouts[key]; entry != nil && entry.width == width && entry.stamp == stamp {
		return entry.layout
	}
	var layout *ui.TextLayout
	if len(spans) > 0 {
		layout = ui.ShapeRichTextWith(spans, font, ui.TextShape{Width: width, Align: align})
	} else {
		layout = ui.ShapeText(text, ui.Font{Size: size}, width)
	}
	st.layouts[key] = &textLayout{layout: layout, width: width, stamp: stamp}
	return layout
}

// RowRect returns the window rectangle the committed frame drew block i's
// row in, and whether there is one: the outline reads it to highlight the
// heading the view is scrolled to. Valid only while the shell builds a
// frame (the hook's context lives), like Bounds of any handle.
func (st *State) RowRect(block int) (ui.Rect, bool) {
	if st.ctx == nil || st.rowHandles == nil {
		return ui.Rect{}, false
	}
	h, ok := st.rowHandles[block]
	if !ok || h == nil {
		return ui.Rect{}, false
	}
	return h.Bounds(st.ctx), true
}

// HasSelection reports a selection to draw or copy: a non-empty one.
func (st *State) HasSelection() bool {
	return st.Selection.set && st.Selection.start != st.Selection.end
}

// SelectionText returns the selected text of the document, the
// markdown source the selection covers, as the Rust version copies.
func (st *State) SelectionText(m *doc.Model) string {
	if !st.Selection.set {
		return ""
	}
	s := selection.Selection{Anchor: st.Selection.start, Caret: st.Selection.end}
	return s.MarkdownOf(m)
}

// htmlBlock renders an embedded HTML block as the semantic content its
// tags hold, the way the markdown blocks around it draw: paragraphs and
// headings as rich text, tables as grids, pre as code, hr as a rule and
// img as a picture. Tags outside the whitelist the parser prunes or
// flattens to their text. The run table holds the block's visible text,
// joined with newlines, so the overlays cut it node by node: each piece
// hands overlayRun its slice's rune offset in the run, from the leaf's
// base when the block sits nested in a quote or a list, and the run's
// block, the quote or list the matches and the selection address.
// Zero-text nodes draw but take no slot in the run: a rule's line, an
// image without alt. The block reparses once a frame, HTML blocks being
// few; the run table caches the same text through doc.RunText for the
// search.
func (st *State) htmlBlock(c *ui.Context, m *doc.Model, i int) {
	nodes := htmlx.Parse(m.Lines(i))
	if len(nodes) == 0 {
		ui.Box(c)
		return
	}
	leaf, base := runBase(m, i)
	col := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
	col.Children(func() {
		at := base
		parts := 0
		for _, n := range nodes {
			if n.Text != "" {
				if parts > 0 {
					at++
				}
				parts++
				st.htmlNode(c, m, leaf, n, at)
				at += runeLen(n.Text)
				continue
			}
			st.htmlNode(c, m, leaf, n, at)
		}
	})
}

// runBase returns the block the overlays address i's text under, with the
// rune offset where the piece starts: the block itself at 0 at the top
// level, or its place in the quote's or list's run when nested.
func runBase(m *doc.Model, i int) (leaf, off int) {
	if run, at := m.RunAt(i); run != nil {
		return run.Block, at
	}
	return i, 0
}

// htmlNode renders one semantic node, drawing its piece of the run's
// text, the slice at off; i is the block the run table holds it under.
func (st *State) htmlNode(c *ui.Context, m *doc.Model, i int, n htmlx.Node, off int) {
	tk := st.tokens(c)
	switch n.Kind {
	case htmlx.Para:
		var spans []ui.Span
		for _, seg := range n.Segs {
			spans = append(spans, st.htmlSeg(c, seg, n.Level))
		}
		overlay := st.overlayRun(c, i, off, spans)
		tintChipSpans(c, spans, overlay)
		segs := localSegments(overlay, off, runeLen(joinSpans(spans)))
		el := ui.RichText(c, spans...).AlignSelf(ui.Stretch).MinWidth(0).PaddingY(4)
		if draw := st.highlightDraw(i, spans, ui.Font{Size: tk.body}, ui.Start, segs, 0, 4); draw != nil {
			el.Draw(draw)
		}
		if n.Level > 0 {
			el.Role(ui.RoleHeading).Level(n.Level)
		}
	case htmlx.Pre:
		// A pre shares the code block's panel, mono size and wrapping.
		box := ui.Column(c).Background(tk.panel).Radius(tk.radius).Padding(codeBlockPadding).MinWidth(0)
		box.Children(func() {
			spans := []ui.Span{{Text: n.Text}}
			segs := localSegments(st.overlayRun(c, i, off, spans), off, runeLen(n.Text))
			font := ui.Font{Family: tk.monoFamily(), Size: tk.monoSize}
			el := ui.RichText(c, spans...).Font(tk.monoFamily()).FontSize(tk.monoSize).MinWidth(0)
			if draw := st.highlightDraw(i, spans, font, ui.Start, segs, 0, 0); draw != nil {
				el.Draw(draw)
			}
		})
	case htmlx.Rule:
		ui.Box(c).Height(2).Background(tk.border).AlignSelf(ui.Stretch)
	case htmlx.Image:
		// No overlays over the picture, as for a markdown image block;
		// the img's width/height attributes fix the box when set.
		st.images(c, i, []doc.Image{{Dest: n.Src, Alt: n.Alt, Width: n.Width, Height: n.Height}})
	case htmlx.Table:
		st.htmlTable(c, i, n, off)
	}
}

// htmlSeg styles one inline seg of a paragraph, headings by their
// level's size, links in the accent color underlined and code as the
// markdown walk styles it: the same chip, the same tokens.
func (st *State) htmlSeg(c *ui.Context, seg htmlx.Seg, level int) ui.Span {
	tk := st.tokens(c)
	s := style{}
	if level > 0 {
		s.weight = 700
		s.size, s.color = headingStyle(c, st, level)
	} else {
		s.size, s.color = tk.body, tk.text
	}
	if seg.Bold {
		s.weight = 700
	}
	if seg.Italic {
		s.italic = true
	}
	if seg.Strike {
		s.strike = true
	}
	if seg.Underline {
		s.underline = true
	}
	if seg.Link {
		s.color = tk.link
		s.underline = true
	}
	sp := ui.Span{Text: seg.Text, Size: s.size, Weight: s.weight, Italic: s.italic, Color: s.color, Underline: s.underline, Strikethrough: s.strike}
	if seg.Code {
		sp = tk.inlineCode(sp)
	}
	return sp
}

// htmlTable renders an HTML table as a grid of rows, the header on a
// Surface background at weight 600 and the same rules the markdown table
// draws, its cells sharing the width the row gives them. The run text of
// the cells is joined with spaces, the markdown table's convention, so the
// overlays cut each cell at its rune offset in the block's run.
func (st *State) htmlTable(c *ui.Context, i int, n htmlx.Node, off int) {
	tk := st.tokens(c)
	grid := ui.Column(c).Border(1, tk.border).Radius(tk.radius).Clip().AlignSelf(ui.Stretch).MinWidth(0)
	grid.Children(func() {
		cellOff := off
		for r, row := range n.Cells {
			head, last := r == 0, r == len(n.Cells)-1
			line := ui.Row(c)
			if head {
				line.Background(tk.panel)
			}
			if !last {
				line.BorderWidth(0, 0, 1, 0).BorderColor(tk.border)
			}
			line.Children(func() {
				for k, cell := range row {
					at := cellOff
					weight := 400
					if head {
						weight = 600
					}
					spans := []ui.Span{{Text: cell, Size: tk.tableSize(), Weight: weight}}
					segs := localSegments(st.overlayRun(c, i, at, spans), at, runeLen(cell))
					box := ui.Box(c).Grow(1).Padding(6, 10).AlignSelf(ui.Stretch)
					if k < len(row)-1 {
						box.BorderWidth(0, 1, 0, 0).BorderColor(tk.border)
					}
					box.Children(func() {
						el := ui.RichText(c, spans...).FontSize(tk.tableSize())
						if draw := st.highlightDraw(i, spans, ui.Font{Size: tk.tableSize()}, ui.Start, segs, 0, 0); draw != nil {
							el.Draw(draw)
						}
					})
					cellOff += runeLen(cell) + 1
				}
			})
		}
	})
}

// debugView writes one opt-in trace line. Detail logging is capped per
// frame: a document with hundreds of links would otherwise hide the slow
// frame it was meant to explain.
func debugView(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[view] "+format+"\n", args...)
}

func (st *State) debugDetailLog(format string, args ...any) {
	const maxDetailsPerFrame = 4
	if st.debugDetail >= maxDetailsPerFrame {
		return
	}
	st.debugDetail++
	debugView(format, args...)
}

func viewMilliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
