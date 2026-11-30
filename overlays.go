package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"wannawave/internal/model"
)

func (a *App) paletteOverlay(c *ui.Context, pal *palette) {
	if !a.paletteOpen {
		return
	}
	type entry struct {
		label string
		sub   string
		run   func()
	}
	var items []entry
	q := strings.ToLower(strings.TrimSpace(a.paletteQ))
	addIf := func(label, sub string, run func()) {
		if q == "" || strings.Contains(strings.ToLower(label+" "+sub), q) {
			items = append(items, entry{label, sub, run})
		}
	}

	addIf("Open File…", "Action · Choose video, music, PDF, MD, or EPUB", func() {
		a.paletteOpen = false
		a.openDialogFile()
	})
	addIf("Open Folder…", "Action · Browse a folder of media files", func() {
		a.paletteOpen = false
		a.openDialogFolder()
	})
	addIf("Toggle Light / Dark", "Action · Switch appearance", func() {
		a.paletteOpen = false
		if pal.dark {
			a.setAppearance("light")
		} else {
			a.setAppearance("dark")
		}
	})
	addIf("Settings & Themes", "Action · Pick Paper/Petal/Mist wash & reader style", func() {
		a.paletteOpen = false
		a.settingsOpen = true
	})

	for _, r := range a.recents {
		rec := r
		addIf(rec.Title, recentSubtitle(rec)+" · "+rec.Path, func() {
			a.paletteOpen = false
			a.defer_(func() { _ = a.OpenPath(rec.Path) })
		})
	}
	for _, f := range a.folderFiles {
		ff := f
		addIf(ff.Title, "Folder · "+ff.MediaType.Label(), func() {
			a.paletteOpen = false
			a.defer_(func() { _ = a.OpenPath(ff.Path) })
		})
	}

	backdropBox := ui.Box(c.Key("pal-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(pal.overlay).Center().Padding(24)
	if backdropBox.Clicked() {
		a.paletteOpen = false
	}
	backdropBox.Children(func() {
		panel := ui.Column(c.Key("pal-panel")).Width(min(float32(540), 540)).MaxHeight(440).
			Background(pal.popover).Radius(12).Clip()
		floating(panel, pal)
		panel.Children(func() {
			ui.Row(c).Height(44).Padding(0, 14).Gap(8).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
				ui.Icon(c, searchIcon).Size(15, 15).TextColor(pal.textMuted)
				in := ui.TextInputBase(c.Key("pal-input"), &a.paletteQ).Placeholder("Jump to file or command…").
					Grow(1).MinWidth(0).FontSize(13.5).AutoFocus()
				if in.Submitted() && len(items) > 0 {
					items[0].run()
				}
				iconButton(c, "pal-close", closeIcon, "Close", pal, false, func() { a.paletteOpen = false })
			})
			ui.Scroll(c.Key("pal-list")).Grow(1).Padding(6).Children(func() {
				if len(items) == 0 {
					ui.Text(c, "No matching files or commands.").FontSize(12.5).TextColor(pal.textMuted).Padding(12)
					return
				}
				for i, it := range items[:min(len(items), 30)] {
					e := it
					r := ui.Row(c.Key(fmt.Sprintf("pal-item-%d", i))).Height(42).Padding(0, 10).Gap(8).Radius(8).AlignItems(ui.Center)
					if r.Hovered() {
						r.Background(pal.rowHover)
					}
					r.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, e.label).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("…")
							ui.Text(c, e.sub).FontSize(11).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
						})
					})
					if r.Clicked() {
						e.run()
					}
				}
			})
		})
	})
}

func (a *App) settingsOverlay(c *ui.Context, pal *palette) {
	if !a.settingsOpen {
		return
	}
	backdropBox := ui.Box(c.Key("set-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(pal.overlay).Center().Padding(20)
	if backdropBox.Clicked() {
		a.settingsOpen = false
	}
	backdropBox.Children(func() {
		panel := ui.Column(c.Key("set-panel")).Width(500).MaxHeight(520).
			Background(pal.popover).Radius(12).Clip()
		floating(panel, pal)
		panel.Children(func() {
			ui.Row(c).Height(44).Padding(0, 14).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
				ui.Icon(c, paletteIcon).Size(15, 15).TextColor(pal.accent)
				ui.Text(c, "Appearance & Reader Settings").FontSize(13.5).FontWeight(600).TextColor(pal.text).Padding(0, 8)
				ui.Spacer(c)
				iconButton(c, "set-close", closeIcon, "Close", pal, false, func() { a.settingsOpen = false })
			})

			ui.Scroll(c.Key("set-scroll")).Grow(1).Padding(16).Children(func() {
				ui.Column(c).Gap(14).Children(func() {
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, "Appearance").FontSize(12).FontWeight(600).TextColor(pal.textMuted)
						ui.Row(c).Gap(6).Children(func() {
							for _, mode := range []string{"light", "dark", "system"} {
								m := mode
								if chipButton(c, "app-"+m, strings.ToUpper(m[:1])+m[1:], a.cfg.Appearance == m, pal) {
									a.setAppearance(m)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, "Window Backdrop Wash (Kero Style)").FontSize(12).FontWeight(600).TextColor(pal.textMuted)
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for _, id := range washOrder {
								w := washDefs[id]
								if chipButton(c, "wash-"+w.id, w.name, a.cfg.Wash == w.id, pal) {
									a.setWash(w.id)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, "Reader Surface Theme (EPUB & Markdown)").FontSize(12).FontWeight(600).TextColor(pal.textMuted)
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for _, rt := range []model.ReaderTheme{model.ReaderPaper, model.ReaderLight, model.ReaderSepia, model.ReaderDark} {
								theme := rt
								if chipButton(c, "rth-"+string(theme), string(theme), a.cfg.ReaderTheme == theme, pal) {
									a.setReaderTheme(theme)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Textf(c, "Reader Font Size: %.0f px", a.cfg.ReaderFontSize).FontSize(12).FontWeight(600).TextColor(pal.textMuted)
						ui.Row(c).Gap(8).Children(func() {
							if actionButton(c, "set-fdec", "A-", false, pal) {
								a.adjustFontSize(-1)
							}
							if actionButton(c, "set-finc", "A+", false, pal) {
								a.adjustFontSize(1)
							}
						})
					})
				})
			})
		})
	})
}
