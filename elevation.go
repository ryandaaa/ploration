package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var popupMotion = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(0.22, 1, 0.36, 1)}

func animatePopup(panel ui.Element, t float32, yShift float32) {
	sc := 0.96 + 0.04*t
	panel.Scale(sc, sc).Translate(0, yShift*(1-t)).Opacity(0.08 + 0.92*t)
}

func raised(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return darkShadow(litEdge(e, pal))
	}
	return e.Shadow(0, 1, 2, 0, pal.cardShadow).Shadow(0, 1, 6, 0, pal.cardShadow2)
}

func paned(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return raised(e, pal)
	}
	return e.Border(0.5, ui.RGBA(0, 0, 0, 0.105)).InsetShadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.055))
}

func chosen(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return raised(e, pal)
	}
	return e.Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06)).Shadow(0, 0.5, 2, 0, ui.RGBA(0, 0, 0, 0.05))
}

func floating(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return darkShadow(litEdge(e, pal)).Shadow(0, 16, 40, 0, pal.floatShadow)
	}
	return e.Shadow(0, 1, 3, 0, pal.cardShadow).Shadow(0, 16, 40, 0, pal.floatShadow)
}

func litEdge(e ui.Element, pal *palette) ui.Element {
	return e.Border(1, pal.cardBorder)
}

func darkShadow(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 1, 0, ui.RGBA(0, 0, 0, 0.2)).Shadow(0, 2, 2, -1, ui.RGBA(0, 0, 0, 0.2)).Shadow(0, 4, 6, -3, ui.RGBA(0, 0, 0, 0.24))
}

func face(e ui.Element, pal *palette, bg ui.Color) ui.Element {
	e.Background(bg)
	if pal.controlShadow {
		return e.Shadow(0, 0.5, 1.5, 0, ui.RGBA(0, 0, 0, 0.13)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.05))
	}
	return darkShadow(litEdge(e, pal))
}

func borderless(c *ui.Context, pal *palette) *ui.Theme {
	t := *c.Theme()
	t.Accent = pal.accent
	t.Selection = pal.accent.Alpha(0.25)
	t.Border = pal.divider
	t.Surface = pal.control
	t.SurfaceHover = pal.controlHover
	t.SurfacePressed = pal.controlHover.Mix(pal.text, 0.06)
	t.Text = pal.text
	t.TextMuted = pal.textMuted
	t.Background = pal.card
	return &t
}

func iconButton(c *ui.Context, key string, svg *ui.SVG, label string, pal *palette, active bool, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Size(28, 26).Radius(6).Center().TextColor(pal.textMuted).Label(label).Tooltip(label)
	if active {
		b.Background(pal.accent.Alpha(0.14)).TextColor(pal.accent)
	} else if b.Pressed() {
		b.Background(pal.rowHover.Alpha(0.16))
	} else if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() { ui.Icon(c, svg).Size(15, 15) })
	if b.Clicked() {
		fn()
	}
}

func actionButton(c *ui.Context, key, label string, primary bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(30).Padding(0, 12).Gap(6).Radius(8).AlignItems(ui.Center).Label(label)
	bg, fg := pal.control, pal.text
	if primary {
		bg, fg = pal.accent, onAccent(pal)
	}
	switch {
	case b.Pressed():
		bg = bg.Mix(ui.Hex("#000000"), 0.08)
	case b.Hovered() && primary:
		if pal.mono && pal.dark {
			bg = bg.Mix(ui.Hex("#000000"), 0.08)
		} else {
			bg = bg.Mix(ui.Hex("#ffffff"), 0.08)
		}
	case b.Hovered():
		bg = pal.controlHover
	}
	face(b, pal, bg).TextColor(fg)
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(500).SingleLine()
	})
	return b.Clicked()
}

func chipButton(c *ui.Context, key, label string, selected bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 9).Radius(6).Center().Label(label)
	bg, fg := pal.chip, pal.textMuted
	if selected {
		bg, fg = pal.accent.Alpha(0.14), pal.accent
	} else if b.Hovered() {
		bg, fg = pal.rowHover, pal.text
	}
	b.Background(bg).TextColor(fg)
	b.Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(500).SingleLine()
	})
	return b.Clicked()
}

type selectOption[T comparable] struct {
	Value T
	Label string
	Dot   ui.Color
}

type selectAnim struct {
	showing bool
	closing bool
}

func flatSelect[T comparable](c *ui.Context, key string, selected *T, opts []selectOption[T], pal *palette, fullWidth bool) bool {
	if len(opts) == 0 {
		return false
	}
	cur := opts[0]
	for _, opt := range opts {
		if opt.Value == *selected {
			cur = opt
			break
		}
	}
	saPtr := ui.Local(c.Root(), "sel-"+key, func() *selectAnim { return &selectAnim{} })
	sa := *saPtr
	wasOpen := sa.showing && !sa.closing

	sel := ui.SelectBaseOpen(c.Key(key), selected, &sa.showing)
	trig := sel.Trigger.Height(30).Padding(0, 10).Gap(7).Radius(7).AlignItems(ui.Center).Label(cur.Label)
	if fullWidth {
		trig.Grow(1).MinWidth(0)
	}
	bg := pal.controlHover
	if trig.Hovered() {
		bg = pal.controlHover.Mix(pal.text, 0.05)
	}
	trig.Background(bg)
	trig.Children(func() {
		if cur.Dot.A > 0 {
			ui.Box(c).Size(8, 8).Radius(4).Background(cur.Dot).Shrink(0)
		}
		lbl := ui.Text(c, cur.Label).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine()
		if fullWidth {
			lbl.Grow(1).MinWidth(0).Ellipsis("...")
		}
		ui.Icon(c, sortDescIcon).Size(11, 11).TextColor(pal.textMuted).Shrink(0)
	})

	wantOpen := sa.showing && !sa.closing
	t := c.Root().AnimateTo("sel-anim-"+key, b2f(wantOpen), popupMotion)
	if sa.closing {
		if t <= 0.02 || c.Instant() {
			sa.closing = false
			sa.showing = false
		} else {
			sa.showing = true
		}
	} else if wasOpen && !sa.showing && !c.Instant() {
		sa.closing = true
		sa.showing = true
		t = c.Root().AnimateTo("sel-anim-"+key, 0, popupMotion)
	}

	sel.Popup(func(panel ui.Element) {
		panel.MinWidth(164).MaxHeight(228).Padding(4).Radius(9).Background(pal.popover).Clip()
		floating(panel, pal)
		animatePopup(panel, t, -4)
		if sa.closing {
			panel.PassThrough()
		}
		ui.Scroll(c.Key(key + "-scroll")).MaxHeight(220).Children(func() {
			for _, o := range opts {
				opt := o
				active := opt.Value == *selected
				item := sel.Item(opt.Value).Height(30).Padding(0, 10).Gap(8).Radius(6).AlignItems(ui.Center)
				if active {
					item.Background(pal.accent.Alpha(0.14))
				} else if item.Hovered() || item.Highlighted() {
					item.Background(pal.rowHover)
				}
				item.Children(func() {
					if opt.Dot.A > 0 {
						ui.Box(c).Size(8, 8).Radius(4).Background(opt.Dot).Shrink(0)
					}
					ui.Text(c, opt.Label).FontSize(12.5).FontWeight(500).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine()
					if active {
						ui.Icon(c, checkIcon).Size(12, 12).TextColor(pal.accent).Shrink(0)
					}
				})
			}
		})
	})
	return sel.Trigger.Changed()
}
