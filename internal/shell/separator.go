package shell

import "github.com/egoist/mygo/ui"

// paneGutter keeps mygo's always-on 1px Split divider centered in the gap:
// each pane gives up the same space, making the gutter 8 | 1 | 8.
const paneGutter = float32(8)

// gripHotspotHalf gives the custom grip a 9px hit area, close to the reach
// of mygo's native drag handle.
const gripHotspotHalf = float32(4)

// coverNativeDivider repaints the window background over mygo's always-on
// Split divider. Reusing root's Y/H bands matters: a one-column gradient
// samples the same vertical values as the full-window gradient, while the
// horizontal tint has a constant alpha at a fixed x.
func coverNativeDivider(p *ui.Painter, x float32, root ui.Rect, k AccentColors) {
	h1, h2 := root.H*0.38, root.H*0.32
	p.FillGradient(ui.Rect{X: x - 1, Y: root.Y, W: 3, H: h1 + 1},
		ui.LinearGradient{From: k.BgTop, To: k.BgMid, Angle: 180}, 0)
	p.FillGradient(ui.Rect{X: x - 1, Y: root.Y + h1, W: 3, H: h2 + 1},
		ui.LinearGradient{From: k.BgMid, To: k.BgLow, Angle: 180}, 0)
	p.FillGradient(ui.Rect{X: x - 1, Y: root.Y + h1 + h2, W: 3, H: root.H - h1 - h2},
		ui.LinearGradient{From: k.BgLow, To: k.BgBottom, Angle: 180}, 0)
	coverTintColumn(p, x, root, k)
}

// coverTintColumn restores the horizontal window tint over the masked
// strip. Its hue is fixed and only alpha varies with x, so each column gets
// a flat color matching paintAccentBackground's tint Start/End. All three
// columns (x-1..x+1) need this: tinting only the middle one leaves the outer
// columns on the untinted gradient, showing two too-bright lines in the
// tinted right gutter.
func coverTintColumn(p *ui.Painter, x float32, root ui.Rect, k AccentColors) {
	if k.BgTint.A == 0 {
		return
	}
	for cx := x - 1; cx <= x+1; cx++ {
		t := float32(0)
		if root.W > 0 {
			t = (cx + 0.5 - root.X) / root.W
		}
		tint := k.BgTint
		tint.A = uint8(float32(k.BgTint.A) * min(max((t-0.35)/0.65, 0), 1))
		if tint.A <= 0 {
			continue
		}
		p.Fill(ui.Rect{X: cx, Y: root.Y, W: 1, H: root.H}, tint, 0)
	}
}

// paneGrip hooks into Split's DrawOver, after the panes and their native
// divider are painted, so it can mask the divider and then draw the 1px
// hover accent in the middle of the gutter. Side 0 is the files pane's
// right edge; side 1 is the outline's left edge in the RTL split, one pane
// width in from the split's right edge.
func (s *Shell) paneGrip(c *ui.Context, p *ui.Painter, r ui.Rect, side int, filesW, outlineW float32) {
	k := s.accentColors(c)
	var x float32
	if side == 0 {
		x = r.X + filesW
	} else {
		x = r.X + r.W - outlineW
	}
	coverNativeDivider(p, x, s.bgRect, k)
	if side == 0 && outlineW > 0 {
		// The outer split paints its Border line after the inner split's
		// DrawOver already ran, so the outline boundary needs a second
		// cover from this outer pass.
		coverNativeDivider(p, r.X+r.W-outlineW, s.bgRect, k)
	}
	if s.gripHover[side] {
		// Centered in the gutter: the gutter runs paneGutter wide from the
		// pane boundary, so its middle sits paneGutter/2 into it.
		cx := x + paneGutter/2
		if side != 0 {
			cx = x - paneGutter/2
		}
		p.Fill(ui.Rect{X: cx, Y: r.Y, W: 1, H: r.H}, k.Accent, 0)
	}
}

// paneGripHotspots covers both gutters with invisible absolute hotspots.
// Hovered forces a rebuild, which passes the hover state to paneGrips via
// gripHover. The hotspots also shadow mygo's native grips (the hit chain
// does not fall through), so they handle dragging themselves: both widths
// go through Set*Width and the debounced save path, with the outline
// inverted for the RTL split. Reports whether a drag happened this frame.
func (s *Shell) paneGripHotspots(c *ui.Context, areaW, filesW, outlineW float32, filesMoving, outlineMoving bool) bool {
	s.gripHover[0], s.gripHover[1] = false, false
	moved := false
	if filesW > 0 && !filesMoving {
		e := ui.Box(c).Absolute().Left(filesW - gripHotspotHalf).
			Width(2*gripHotspotHalf + 1).Top(0).Bottom(0).Cursor(ui.CursorResizeEW)
		s.gripHover[0] = e.Hovered()
		if dx, _, ok := e.Dragged(); ok && dx != 0 {
			s.SetSidebarWidth(s.Sidebar.Width + dx)
			s.Sidebar.slide.snap(s.Sidebar.Width)
			s.gripHover[0] = true
			moved = true
		}
	}
	winW, _ := c.Size()
	if outlineW > 0 && !outlineMoving && winW >= outlineMinWindowWidth {
		x := areaW - outlineW - 1
		e := ui.Box(c).Absolute().Left(x - gripHotspotHalf).
			Width(2*gripHotspotHalf + 1).Top(0).Bottom(0).Cursor(ui.CursorResizeEW)
		s.gripHover[1] = e.Hovered()
		if dx, _, ok := e.Dragged(); ok && dx != 0 {
			// RTL split: dragging left (dx < 0) widens the outline.
			s.SetOutlineWidth(s.Outline.Width - dx)
			s.Outline.slide.snap(s.Outline.Width)
			s.gripHover[1] = true
			moved = true
		}
	}
	return moved
}
