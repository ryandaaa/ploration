package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"ploration/internal/explorer"
	"ploration/internal/model"
)

const (
	barMid   = 28
	topBarH  = 52
	headerH  = 44
	cardGap  = 8
	rowInset = 10
)

var (
	sidebarMotion       = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}
	suiteStageTransition = ui.ElementTransition{
		Duration:     240 * time.Millisecond,
		Ease:         ui.CubicBezier(0.22, 1, 0.36, 1),
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.CubicBezier(0.4, 0, 1, 1),
		Enter:        &ui.Motion{Y: 6, Opacity: 0},
		Exit:         &ui.Motion{Y: -4, Opacity: 0},
	}
	suiteSideTransition = ui.ElementTransition{
		Duration:     200 * time.Millisecond,
		Ease:         ui.CubicBezier(0.22, 1, 0.36, 1),
		ExitDuration: 120 * time.Millisecond,
		ExitEase:     ui.CubicBezier(0.4, 0, 1, 1),
		Enter:        &ui.Motion{X: -6, Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
)

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func (a *App) view(c *ui.Context) {
	a.drainPendingUI()
	c.SetZoom(a.effectiveUIZoom())
	pal := backdrop(c, ui.Box(c).PassThrough())
	c.SetTheme(borderless(c, pal))

	if a.pendingToast != "" {
		c.Toast(a.pendingToast)
		a.pendingToast = ""
	}
	a.handleShortcuts(c)

	winW, _ := c.Size()
	isMobile := winW > 0 && winW < mobileBreakpoint
	bar := c.TitleBar()

	row := ui.Row(c).Fill().AlignItems(ui.Stretch)
	backdrop(c, row)

	if a.vidFullscreen && a.activeType == model.MediaVideo && a.video != nil {
		row.Children(func() {
			a.videoView(c, pal)
		})
	} else if isMobile {
		a.mobileShell(c, pal, row)
	} else {
		a.desktopShell(c, pal, bar, row)
	}

	a.explorerOverlays(c, pal)
	a.videoContextMenu(c, pal)
	a.suiteModeMenuOverlay(c, pal)
	a.paletteOverlay(c, pal)
	a.settingsOverlay(c, pal)

	if len(a.later) > 0 {
		later := a.later
		a.later = nil
		for _, fn := range later {
			fn()
		}
		c.Invalidate()
	}

	// Keep playback scrubbers and on-demand Word conversion ticks responsive.
	if a.audio.State().Playing || (a.video != nil && a.video.State().Playing) || a.wordLoading {
		c.After(150 * time.Millisecond)
	}
}

func (a *App) desktopShell(c *ui.Context, pal *palette, bar ui.TitleBar, row ui.Element) {
	leftTargetW := a.cfg.SidebarWidth
	if leftTargetW <= 0 {
		leftTargetW = defaultSidebarW
	}
	rightTargetW := a.cfg.RightWidth
	if rightTargetW <= 0 {
		rightTargetW = defaultRightW
	}

	leftProg := row.AnimateTo("sidebar", b2f(!a.cfg.SidebarHidden), sidebarMotion)
	leftW := float32(math.Round(float64(leftTargetW * min(max(leftProg, 0), 1))))

	rightProg := row.AnimateTo("right", b2f(!a.cfg.RightHidden), sidebarMotion)
	rightW := float32(math.Round(float64(rightTargetW * min(max(rightProg, 0), 1))))

	leftPad := float32(math.Round(float64(cardGap * (1 - leftW/leftTargetW))))
	rightPad := float32(math.Round(float64(cardGap * (1 - rightW/rightTargetW))))

	row.Children(func() {
		// Left Sidebar
		side := ui.Row(c.Key("left-side")).Width(leftW).Shrink(0).AlignItems(ui.Stretch).ClipX()
		if files := side.DroppedFiles(); len(files) > 0 {
			p := files[0]
			a.defer_(func() { _ = a.OpenPath(p) })
		}
		side.Children(func() {
			ui.Column(c).Width(leftTargetW).Shrink(0).Margin(0, 0, 0, leftW-leftTargetW).
				Opacity(0.4 + 0.6*(leftW/leftTargetW)).
				Children(func() {
					a.sidebarContent(c, pal, bar, false)
				})
		})

		// Center Card
		mainCol := ui.Column(c.Key("center-col")).Grow(1).MinWidth(0).Padding(cardGap, rightPad, cardGap, leftPad).DragWindow()
		if files := mainCol.DroppedFiles(); len(files) > 0 {
			p := files[0]
			a.defer_(func() { _ = a.OpenPath(p) })
		}
		mainCol.Children(func() {
			if leftW > 4 {
				a.leftResizeHandle(c, leftTargetW)
			}
			a.mainCard(c, pal, bar, leftW == 0, false)
		})

		// Right Inspector
		if rightW > 0 {
			ui.Row(c.Key("right-side")).Width(rightW).Shrink(0).AlignItems(ui.Stretch).ClipX().Children(func() {
				ui.Column(c).Width(rightTargetW).Shrink(0).AlignItems(ui.Stretch).
					Opacity(0.4 + 0.6*(rightW/rightTargetW)).
					Children(func() {
						a.rightInspector(c, pal, false)
					})
			})
			a.rightResizeHandle(c, rightTargetW)
		}
	})
}

func (a *App) mobileShell(c *ui.Context, pal *palette, row ui.Element) {
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Padding(6).Children(func() {
			a.mainCard(c, pal, ui.TitleBar{}, true, true)
		})
	})

	mobile.Drawer(c, &a.mobileLeft, mobile.DrawerOptions{Width: 290}, func() {
		ui.Column(c).Fill().Background(pal.sidebar).Children(func() {
			a.sidebarContent(c, pal, ui.TitleBar{}, true)
		})
	})

	mobile.Sheet(c, &a.mobileRight, mobile.SheetOptions{Detents: []float32{0.55, 0.9}, Label: "Inspector"}, func() {
		ui.Column(c).Fill().Background(pal.card).Children(func() {
			a.rightInspector(c, pal, true)
		})
	})
}

func (a *App) leftResizeHandle(c *ui.Context, curW float32) {
	h := ui.Box(c.Key("left-resize")).Absolute().Left(-4).Top(0).Bottom(0).Width(8).Cursor(ui.CursorResizeColumn)
	if dx, _, ok := h.Dragged(); ok {
		if a.sideDrag == 0 {
			a.sideDrag = curW
		}
		a.sideDrag += dx
		a.cfg.SidebarWidth = min(max(a.sideDrag, minSidebarW), maxSidebarW)
	} else if a.sideDrag != 0 && !h.Pressed() {
		a.sideDrag = 0
		a.saveSettings()
	}
}

func (a *App) rightResizeHandle(c *ui.Context, curW float32) {
	h := ui.Box(c.Key("right-resize")).Absolute().Right(curW - 4).Top(0).Bottom(0).Width(8).Cursor(ui.CursorResizeColumn)
	if dx, _, ok := h.Dragged(); ok {
		if a.rightDrag == 0 {
			a.rightDrag = curW
		}
		a.rightDrag -= dx
		a.cfg.RightWidth = min(max(a.rightDrag, minRightW), maxRightW)
	} else if a.rightDrag != 0 && !h.Pressed() {
		a.rightDrag = 0
		a.saveSettings()
	}
}

func (a *App) sidebarContent(c *ui.Context, pal *palette, bar ui.TitleBar, isMobile bool) {
	leadPad := float32(12)
	if !isMobile && bar.Left > 0 {
		leadPad = bar.Left + 8
	}
	ui.Row(c).Height(topBarH).Shrink(0).AlignItems(ui.Center).Padding(0, 10, 0, leadPad).Gap(4).DragWindow().Children(func() {
		if !isMobile {
			iconButton(c, "side-toggle", sidebarIcon, "Toggle Navigation Pane", pal, false, a.toggleSidebar)
		}
		modeBtn := ui.Row(c.Key("suite-mode-btn")).Height(26).Padding(0, 5).Gap(4).AlignItems(ui.Center).Radius(6)
		if a.modeMenuOpen {
			modeBtn.Background(pal.rowHover)
		} else if modeBtn.Hovered() {
			modeBtn.Background(pal.rowHover)
		}
		modeBtn.Children(func() {
			ui.Text(c, "Ploration").FontSize(13.5).FontWeight(600).TextColor(pal.text).SingleLine()
			ui.Text(c, a.suiteMode.Title()).FontSize(13.5).FontWeight(500).TextColor(pal.textFaint).SingleLine().
				ContentTransition(ui.ContentTransition{Morph: true})
			chevCol := pal.textFaint.Alpha(0.55)
			if modeBtn.Hovered() || a.modeMenuOpen {
				chevCol = pal.textMuted
			}
			ui.Icon(c, chevronDownIcon).Size(10, 10).TextColor(chevCol).Shrink(0)
		})
		if modeBtn.Clicked() {
			a.modeMenuOpen = !a.modeMenuOpen
		}
		ui.Spacer(c)
		iconButton(c, "open-file", plusIcon, "Open File (Ctrl+O)", pal, false, a.openDialogFile)
		iconButton(c, "open-folder", folderIcon, "Open Folder", pal, false, a.openDialogFolder)
	})

	rowH := float32(34)
	if isMobile {
		rowH = 44
	}
	curTab := a.expTab()
	curLoc := TabLocation{}
	if curTab != nil {
		curLoc = curTab.location()
	}

	ui.Scroll(c.Key("side-scroll")).Grow(1).Padding(0, 8, 10, 8).Children(func() {
		ui.Column(c.Key("side-body-"+string(a.suiteMode))).Transition(suiteSideTransition).Children(func() {
		if a.suiteMode != model.ModeFiles {
			a.modeSidebarBody(c, pal, rowH)
			return
		}
		ui.Row(c).Height(24).Padding(0, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "QUICK ACCESS").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			if curLoc.Dir != "" && !curLoc.RecentMode {
				lbl := "Pin Folder"
				if a.IsPinnedFolder(curLoc.Dir) {
					lbl = "Unpin Folder"
				}
				if iconBtnTiny(c, "pin-cur-dir", pinIcon, lbl, pal) {
					a.TogglePinFolder(curLoc.Dir)
				}
			}
		})

		if navSideRow(c, "nav-recents", homeIcon, "Recent Media", curLoc.RecentMode, rowH, pal) {
			a.defer_(func() {
				a.OpenRecentMediaView()
				a.mobileLeft = false
			})
		}

		if a.exp != nil {
			for _, qp := range a.exp.QuickPlaces {
				place := qp
				active := !curLoc.RecentMode && curLoc.MediaPath == "" && curLoc.Dir == place.Path
				ico := folderIcon
				switch place.Kind {
				case "home":
					ico = homeIcon
				case "music":
					ico = musicIcon
				case "videos":
					ico = filmIcon
				case "pictures":
					ico = imageIcon
				case "pin":
					ico = pinIcon
				}
				row := ui.Row(c.Key("qp-"+place.ID)).Height(rowH).Padding(0, 8, 0, rowInset).Gap(8).AlignItems(ui.Center).Radius(7).Margin(0, 0, 1, 0)
				if active {
					row.Background(pal.accent.Alpha(0.14))
				} else if row.Hovered() {
					row.Background(pal.rowHover)
				}
				if dropped := row.DroppedFiles(); len(dropped) > 0 {
					dst := place.Path
					a.defer_(func() { a.RunCopyOrMove(dropped, dst, false, nil) })
				}
				row.Children(func() {
					ui.Icon(c, ico).Size(14, 14).TextColor(pal.accent).Shrink(0)
					ui.Text(c, place.Label).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
					if place.Kind == "pin" {
						if iconBtnTiny(c, "unpin-"+place.Path, closeIcon, "Unpin", pal) {
							p := place.Path
							a.defer_(func() { a.TogglePinFolder(p) })
						}
					}
				})
				if row.Clicked() {
					p := place.Path
					a.defer_(func() {
						a.OpenExplorerDir(p)
						a.mobileLeft = false
					})
				}
			}

			ui.Box(c).Height(10)
			ui.Row(c).Height(24).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "DRIVES & FOLDERS").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			})
			for i, rootNode := range a.exp.Tree {
				a.renderTreeNode(c, pal, rootNode, 0, fmt.Sprintf("tn-%d", i), curLoc, rowH)
			}
		}

		ui.Box(c).Height(10)
		ui.Row(c).Height(24).Padding(0, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "RECENT MEDIA").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			if len(a.recents) > 0 {
				ui.Textf(c, "%d", len(a.recents)).FontSize(10.5).TextColor(pal.textFaint)
			}
		})
		ui.Row(c).Padding(0, 4, 6, 4).Children(func() {
			opts := []selectOption[model.MediaType]{
				{Value: "", Label: "All Media"},
				{Value: model.MediaVideo, Label: "Video"},
				{Value: model.MediaMusic, Label: "Music"},
				{Value: model.MediaImage, Label: "Image"},
				{Value: model.MediaPDF, Label: "PDF"},
				{Value: model.MediaWord, Label: "Word"},
				{Value: model.MediaMarkdown, Label: "Markdown"},
				{Value: model.MediaText, Label: "Text / Code"},
				{Value: model.MediaEPUB, Label: "EPUB"},
			}
			if flatSelect(c, "flt-select", &a.filterType, opts, pal, true) {
				a.refreshRecents()
			}
		})
		if len(a.recents) == 0 {
			ui.Text(c, "Open or drop video, music, PDF, Markdown, or EPUB files to track recent history.").
				FontSize(11.5).TextColor(pal.textMuted).Padding(6)
		} else {
			for _, it := range a.recents[:min(len(a.recents), 20)] {
				a.sidebarItemRow(c, pal, "rec-"+it.Path, it, true)
			}
		}
		})
	})

	// Sidebar Footer
	ui.Row(c).Height(44).Shrink(0).Padding(0, 10).Gap(4).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
		iconButton(c, "cmd-pal", searchIcon, "Quick Switcher (Ctrl+K)", pal, a.paletteOpen, func() {
			a.paletteOpen = true
			a.mobileLeft = false
		})
		dark := pal.dark
		themeIco := moonIcon
		if dark {
			themeIco = sunIcon
		}
		iconButton(c, "toggle-dark", themeIco, "Toggle Light/Dark", pal, false, func() {
			if dark {
				a.setAppearance("light")
			} else {
				a.setAppearance("dark")
			}
		})
		iconButton(c, "open-settings", gearIcon, "Themes & Settings", pal, a.settingsOpen, func() {
			a.settingsOpen = !a.settingsOpen
			a.mobileLeft = false
		})
		ui.Spacer(c)
		if a.activePath != "" {
			iconButton(c, "go-home", upIcon, "Back to Folder", pal, false, a.GoBack)
		}
	})
}

func navSideRow(c *ui.Context, key string, svg *ui.SVG, label string, active bool, h float32, pal *palette) bool {
	row := ui.Row(c.Key(key)).Height(h).Padding(0, 8, 0, rowInset).Gap(8).AlignItems(ui.Center).Radius(7).Margin(0, 0, 1, 0)
	if active {
		row.Background(pal.accent.Alpha(0.14))
	} else if row.Hovered() {
		row.Background(pal.rowHover)
	}
	row.Children(func() {
		ui.Icon(c, svg).Size(14, 14).TextColor(pal.accent).Shrink(0)
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("...")
	})
	return row.Clicked()
}

func (a *App) renderTreeNode(c *ui.Context, pal *palette, node *explorer.TreeNode, depth int, prefix string, curLoc TabLocation, rowH float32) {
	if node == nil || depth > 5 {
		return
	}
	indent := float32(depth*12 + 6)
	active := !curLoc.RecentMode && curLoc.MediaPath == "" && curLoc.Dir == node.Path
	row := ui.Row(c.Key(prefix)).Height(rowH).Padding(0, 6, 0, indent).Gap(4).AlignItems(ui.Center).Radius(7)
	if active {
		row.Background(pal.accent.Alpha(0.14))
	} else if row.Hovered() {
		row.Background(pal.rowHover)
	}
	if dropped := row.DroppedFiles(); len(dropped) > 0 {
		dst := node.Path
		a.defer_(func() { a.RunCopyOrMove(dropped, dst, false, nil) })
	}
	row.Children(func() {
		chev := chevronRightIcon
		if node.Expanded {
			chev = sortDescIcon
		}
		tog := ui.ButtonBase(c.Key(prefix+"-tog")).Size(22, 22).Radius(4).Center().TextColor(pal.textMuted).Label("Toggle " + node.Name)
		if tog.Hovered() {
			tog.Background(pal.rowHover).TextColor(pal.text)
		}
		tog.Children(func() { ui.Icon(c, chev).Size(11, 11) })
		if tog.Clicked() {
			n := node
			a.defer_(func() { a.ToggleTreeNode(n) })
		}
		ui.Icon(c, folderIcon).Size(14, 14).TextColor(pal.accent).Shrink(0)
		ui.Text(c, node.Name).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
	})
	if row.Clicked() {
		p := node.Path
		a.defer_(func() {
			a.OpenExplorerDir(p)
			a.mobileLeft = false
		})
	}
	if node.Expanded {
		for idx, ch := range node.Children {
			if idx >= 40 {
				break
			}
			a.renderTreeNode(c, pal, ch, depth+1, fmt.Sprintf("%s-%d", prefix, idx), curLoc, rowH)
		}
	}
}

func (a *App) sidebarItemRow(c *ui.Context, pal *palette, key string, it model.RecentItem, allowRemove bool) {
	selected := it.Path == a.activePath
	row := ui.Row(c.Key(key)).Height(44).Padding(0, 8, 0, rowInset).Gap(8).AlignItems(ui.Center).Radius(8).Margin(0, 0, 2, 0)
	hovered := row.Hovered()
	bg := ui.Transparent
	if selected {
		bg = pal.rowSelected
		chosen(row, pal)
	} else if hovered {
		bg = pal.rowHover
	}
	row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: 90 * time.Millisecond}))
	row.Children(func() {
		icoCol := mediaAccent(it.MediaType, pal)
		if it.Missing {
			icoCol = pal.danger
		}
		ui.Icon(c, mediaIcon(it.MediaType)).Size(15, 15).TextColor(icoCol).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			titleCol := pal.text
			if it.Missing {
				titleCol = pal.textMuted
			}
			ui.Text(c, it.Title).FontSize(12.5).FontWeight(500).TextColor(titleCol).SingleLine().Ellipsis("…")
			sub := recentSubtitle(it)
			subCol := pal.textFaint
			if it.Missing {
				subCol = pal.danger
			}
			ui.Text(c, sub).FontSize(11).TextColor(subCol).SingleLine().Ellipsis("…")
		})
		if allowRemove && hovered {
			iconButton(c, "del-"+key, closeIcon, "Remove", pal, false, func() {
				_ = a.store.RemoveRecent(it.Path)
				a.refreshRecents()
			})
		}
	})
	if row.Clicked() {
		p := it.Path
		a.defer_(func() { _ = a.OpenPath(p) })
	}
}

func recentSubtitle(it model.RecentItem) string {
	if it.Missing {
		return "File missing"
	}
	switch it.MediaType {
	case model.MediaPDF:
		if it.TotalPages > 0 {
			return fmt.Sprintf("PDF, p.%d/%d", it.Page+1, it.TotalPages)
		}
		return "PDF"
	case model.MediaWord:
		if it.TotalPages > 0 {
			return fmt.Sprintf("Word, p.%d/%d", it.Page+1, it.TotalPages)
		}
		return "Word"
	case model.MediaEPUB:
		if it.TotalPages > 0 {
			return fmt.Sprintf("EPUB, ch.%d/%d", it.Chapter+1, it.TotalPages)
		}
		return "EPUB"
	case model.MediaText:
		if it.TotalPages > 0 {
			if it.Page > 0 {
				return fmt.Sprintf("Text / Code, L%d/%d", it.Page+1, it.TotalPages)
			}
			return fmt.Sprintf("Text / Code, %d lines", it.TotalPages)
		}
		return "Text / Code"
	case model.MediaVideo:
		if it.Duration > 0 && it.Position > 1 {
			return fmt.Sprintf("Video, %s / %s", formatSeconds(it.Position), formatSeconds(it.Duration))
		}
		return "Video"
	case model.MediaMusic:
		if it.Duration > 0 {
			return "Music, " + formatSeconds(it.Duration)
		}
		return "Music"
	default:
		return it.MediaType.Label()
	}
}

func (a *App) mainCard(c *ui.Context, pal *palette, bar ui.TitleBar, showLeftBtn bool, isMobile bool) {
	card := ui.Column(c.Key("main-card")).Grow(1).MinHeight(0).Background(pal.card).Radius(12).Clip()
	paned(card, pal)
	card.Children(func() {
		a.explorerTabBar(c, pal, bar, showLeftBtn, isMobile)
		tab := a.expTab()
		loc := TabLocation{}
		if tab != nil {
			loc = tab.location()
		}

		if a.suiteMode == model.ModeFiles && (loc.MediaPath != "" || a.loadErr != "") && a.activePath != "" {
			a.mediaNavigationStrip(c, pal, tab)
		}
		if a.searchOpen && a.activeType.IsReader() && a.loadErr == "" {
			a.searchBar(c, pal)
		}
		ui.Box(c.Key("suite-stage-"+string(a.suiteMode))).Grow(1).MinHeight(0).
			Transition(suiteStageTransition).Children(func() {
			switch {
			case a.loadErr != "":
				a.errorView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaVideo:
				a.videoView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaMusic:
				a.musicView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaPDF:
				a.pdfView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaWord:
				a.wordView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaMarkdown:
				a.markdownView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaText:
				a.textView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaEPUB:
				a.epubView(c, pal)
			case loc.MediaPath != "" && a.activeType == model.MediaImage:
				a.imageView(c, pal)
			case a.suiteMode == model.ModeFiles && loc.RecentMode:
				a.homeView(c, pal)
			case a.activeType == model.MediaVideo:
				a.videoView(c, pal)
			case a.activeType == model.MediaMusic:
				a.musicView(c, pal)
			case a.activeType == model.MediaPDF:
				a.pdfView(c, pal)
			case a.activeType == model.MediaWord:
				a.wordView(c, pal)
			case a.activeType == model.MediaMarkdown:
				a.markdownView(c, pal)
			case a.activeType == model.MediaText:
				a.textView(c, pal)
			case a.activeType == model.MediaEPUB:
				a.epubView(c, pal)
			case a.activeType == model.MediaImage:
				a.imageView(c, pal)
			case a.suiteMode != model.ModeFiles:
				a.modeLibraryHomeView(c, pal)
			default:
				a.explorerView(c, pal, isMobile)
			}
		})

		if st := a.audio.State(); st.Active && (a.audioMiniShown || st.Playing) && a.activeType != model.MediaMusic && a.activeType != model.MediaVideo {
			a.miniPlayerBar(c, pal, st)
		}
	})
}

func (a *App) searchBar(c *ui.Context, pal *palette) {
	ui.Row(c).Height(38).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).
		Background(pal.controlHover).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
		ui.Icon(c, searchIcon).Size(14, 14).TextColor(pal.textMuted)
		in := ui.TextInputBase(c.Key("doc-search"), &a.searchQ).Placeholder("Search in document...").Grow(1).MinWidth(0).FontSize(12.5).AutoFocus()
		if in.Changed() || in.Submitted() {
			a.runSearch()
		}
		if len(a.searchMatches) > 0 {
			ui.Textf(c, "%d / %d", a.searchIdx+1, len(a.searchMatches)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
			iconButton(c, "srch-prev", chevronLeftIcon, "Previous Match", pal, false, func() { a.jumpToSearchMatch(a.searchIdx - 1) })
			iconButton(c, "srch-next", chevronRightIcon, "Next Match", pal, false, func() { a.jumpToSearchMatch(a.searchIdx + 1) })
		} else if strings.TrimSpace(a.searchQ) != "" {
			ui.Text(c, "0 matches").FontSize(11.5).TextColor(pal.textFaint)
		}
		iconButton(c, "srch-close", closeIcon, "Close Search", pal, false, func() {
			a.searchOpen = false
			a.searchQ = ""
			a.lastSearchQ = ""
			a.searchMatches = nil
		})
	})
}

type rightTabDef struct {
	label string
	idx   int
}

func (a *App) contextualRightTabs() []rightTabDef {
	tab := a.expTab()
	loc := TabLocation{}
	if tab != nil {
		loc = tab.location()
	}
	inMedia := a.activePath != "" && a.loadErr == "" &&
		(loc.MediaPath != "" || (!loc.RecentMode && loc.Dir == "" && a.activeType != model.MediaUnknown))
	stAud := a.audio.State()
	hasQueue := len(stAud.Queue) > 0 && (a.audioMiniShown || stAud.Playing)
	var tabs []rightTabDef
	if !inMedia {
		switch a.suiteMode {
		case model.ModeRead:
			tabs = append(tabs, rightTabDef{"TOC", 0}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
		case model.ModeWave:
			tabs = append(tabs, rightTabDef{"Queue", 3}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
		case model.ModeVids:
			tabs = append(tabs, rightTabDef{"List", 5}, rightTabDef{"Tracks", 6}, rightTabDef{"Video", 7}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
		case model.ModeLens:
			tabs = append(tabs, rightTabDef{"Preview", 4}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
		default:
			tabs = append(tabs, rightTabDef{"Preview", 4})
		}
		if a.suiteMode != model.ModeWave && a.suiteMode != model.ModeVids && hasQueue {
			tabs = append(tabs, rightTabDef{"Queue", 3})
		}
		return tabs
	}
	switch a.activeType {
	case model.MediaPDF, model.MediaWord, model.MediaEPUB, model.MediaMarkdown, model.MediaText:
		tabs = append(tabs, rightTabDef{"TOC", 0}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
	case model.MediaMusic:
		tabs = append(tabs, rightTabDef{"Queue", 3}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
	case model.MediaVideo:
		tabs = append(tabs,
			rightTabDef{"List", 5},
			rightTabDef{"Tracks", 6},
			rightTabDef{"Video", 7},
			rightTabDef{"Marks", 1},
			rightTabDef{"Notes", 2},
		)
	case model.MediaImage:
		tabs = append(tabs, rightTabDef{"Preview", 4}, rightTabDef{"Marks", 1}, rightTabDef{"Notes", 2})
	default:
		tabs = append(tabs, rightTabDef{"Preview", 4})
	}
	if a.activeType != model.MediaMusic && a.activeType != model.MediaVideo && hasQueue {
		tabs = append(tabs, rightTabDef{"Queue", 3})
	}
	return tabs
}

func (a *App) rightInspector(c *ui.Context, pal *palette, isMobile bool) {
	tabs := a.contextualRightTabs()
	valid := false
	for _, tb := range tabs {
		if tb.idx == a.rightTab {
			valid = true
			break
		}
	}
	if !valid && len(tabs) > 0 {
		a.rightTab = tabs[0].idx
	}

	ui.Row(c).Height(topBarH).Shrink(0).Padding(0, 8).AlignItems(ui.Center).Gap(4).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).DragWindow().Children(func() {
		ui.ScrollHorizontal(c.Key("rtab-scroll")).Grow(1).MinWidth(0).Scrollbars(false).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, tb := range tabs {
					if chipButton(c, fmt.Sprintf("rtab-%d", tb.idx), tb.label, a.rightTab == tb.idx, pal) {
						a.rightTab = tb.idx
					}
				}
			})
		})
		if isMobile {
			iconButton(c, "mob-right-close", closeIcon, "Close", pal, false, func() { a.mobileRight = false })
		}
	})

	ui.Scroll(c.Key("right-scroll")).Grow(1).Padding(4, 10, 14, 10).Children(func() {
		switch a.rightTab {
		case 0:
			a.inspectorOutline(c, pal)
		case 1:
			a.inspectorBookmarks(c, pal)
		case 2:
			a.inspectorNotes(c, pal)
		case 3:
			a.inspectorQueue(c, pal)
		case 4:
			a.inspectorPreview(c, pal)
		case 5:
			a.inspectorVideoPlaylist(c, pal)
		case 6:
			a.inspectorVideoTracks(c, pal)
		case 7:
			a.inspectorVideoEQ(c, pal)
		}
	})
}

func (a *App) inspectorVideoPlaylist(c *ui.Context, pal *palette) {
	ui.Row(c).Gap(6).Padding(0, 0, 8, 0).AlignItems(ui.Center).Children(func() {
		if chipButton(c, "vp-autonext", "Auto-Next", a.vidAutoNext, pal) {
			a.vidAutoNext = !a.vidAutoNext
		}
		ui.Spacer(c)
		ui.Textf(c, "%d videos", len(a.vidSiblings)).FontSize(11).TextColor(pal.textFaint)
	})
	ui.Row(c).Fill().Height(28).Padding(0, 8).Gap(6).Radius(7).Margin(0, 0, 8, 0).AlignItems(ui.Center).
		Background(pal.controlHover).Border(1, pal.divider).Children(func() {
		ui.Icon(c, searchIcon).Size(13, 13).TextColor(pal.textMuted).Shrink(0)
		ui.TextInputBase(c.Key("vp-filter"), &a.vidListFilter).Placeholder("Filter playlist…").
			Label("Filter playlist").Grow(1).MinWidth(0).FontSize(12)
	})
	if len(a.vidSiblings) == 0 {
		ui.Text(c, "No sibling video files in this folder.").FontSize(12).TextColor(pal.textMuted).Padding(4, 2)
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.vidListFilter))
	for i, p := range a.vidSiblings {
		name := filepath.Base(p)
		if q != "" && !strings.Contains(strings.ToLower(name), q) {
			continue
		}
		cur := i == a.vidIdx
		path := p
		r := ui.Row(c.Key(fmt.Sprintf("vpl-%d-%s", i, path))).Height(38).Padding(0, 8).Gap(8).Radius(7).AlignItems(ui.Center)
		if cur {
			r.Background(pal.accent.Alpha(0.12))
		} else if r.Hovered() {
			r.Background(pal.rowHover)
		}
		r.Children(func() {
			ui.Box(c).Width(18).Shrink(0).Center().Children(func() {
				if cur {
					ui.Icon(c, playIcon).Size(11, 11).TextColor(pal.accent)
				} else {
					ui.Textf(c, "%d", i+1).FontSize(11).TextColor(pal.textFaint).FontFeatures("tnum")
				}
			})
			col := pal.text
			if cur {
				col = pal.accent
			}
			ui.Text(c, name).FontSize(12).FontWeight(500).TextColor(col).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		})
		if r.Clicked() {
			a.defer_(func() { _ = a.OpenPath(path) })
		}
	}
}

func (a *App) inspectorVideoTracks(c *ui.Context, pal *palette) {
	if a.video == nil {
		return
	}
	st := a.video.State()
	var audioTracks, subTracks []struct {
		id       int
		label    string
		selected bool
	}
	for _, t := range st.Tracks {
		lbl := t.Title
		if lbl == "" && t.Lang != "" {
			lbl = strings.ToUpper(t.Lang)
		} else if lbl != "" && t.Lang != "" {
			lbl = fmt.Sprintf("%s (%s)", lbl, strings.ToUpper(t.Lang))
		}
		if lbl == "" {
			lbl = fmt.Sprintf("Track %d", t.ID)
		}
		if t.Codec != "" {
			lbl += ", " + t.Codec
		}
		switch t.Type {
		case "audio":
			audioTracks = append(audioTracks, struct {
				id       int
				label    string
				selected bool
			}{t.ID, lbl, t.ID == st.AudioID})
		case "sub":
			audioTag := ""
			if t.External {
				audioTag = " [Ext]"
			}
			subTracks = append(subTracks, struct {
				id       int
				label    string
				selected bool
			}{t.ID, lbl + audioTag, t.ID == st.SubID})
		}
	}

	ui.Column(c).Gap(12).Children(func() {
		// Audio Tracks & Sync
		ui.Column(c).Gap(5).Children(func() {
			ui.Text(c, "AUDIO TRACK").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint)
			if len(audioTracks) == 0 {
				ui.Text(c, "Default audio stream").FontSize(12).TextColor(pal.textMuted)
			} else {
				for _, at := range audioTracks {
					tid := at.id
					if chipButton(c, fmt.Sprintf("vaud-%d", tid), at.label, at.selected, pal) {
						a.video.SetAudioTrack(tid)
						a.showVideoOSD("Audio: " + at.label)
					}
				}
			}
			ui.Row(c).Gap(6).Padding(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Audio Sync").FontSize(11.5).TextColor(pal.textMuted).Grow(1)
				if chipButton(c, "vaud-d-", "-0.1s", false, pal) {
					a.video.SetAudioDelay(st.AudioDelay - 0.1)
					a.showVideoOSD(fmt.Sprintf("Audio Delay: %+.1fs", st.AudioDelay-0.1))
				}
				ui.Textf(c, "%+.1fs", st.AudioDelay).FontSize(11.5).TextColor(pal.text).FontFeatures("tnum").Width(44)
				if chipButton(c, "vaud-d+", "+0.1s", false, pal) {
					a.video.SetAudioDelay(st.AudioDelay + 0.1)
					a.showVideoOSD(fmt.Sprintf("Audio Delay: %+.1fs", st.AudioDelay+0.1))
				}
			})
		})

		ui.Box(c).Height(1).Background(pal.divider)

		// Subtitle Tracks & Styling
		ui.Column(c).Gap(5).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "SUBTITLES").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint)
				ui.Spacer(c)
				if chipButton(c, "vsub-load", "Load .srt/.ass…", false, pal) {
					a.loadSubtitleDialog()
				}
			})
			ui.Row(c).Gap(4).Wrap().Children(func() {
				if chipButton(c, "vsub-off", "Off", st.SubID <= 0, pal) {
					a.video.SetSubtitleTrack(0)
					a.showVideoOSD("Subtitles: Off")
				}
				for _, sb := range subTracks {
					sid := sb.id
					if chipButton(c, fmt.Sprintf("vsub-%d", sid), sb.label, sb.selected, pal) {
						a.video.SetSubtitleTrack(sid)
						a.showVideoOSD("Subtitle: " + sb.label)
					}
				}
			})
			ui.Row(c).Gap(6).Padding(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Sub Delay").FontSize(11.5).TextColor(pal.textMuted).Grow(1)
				if chipButton(c, "vsub-d-", "-0.1s", false, pal) {
					a.video.SetSubDelay(st.SubDelay - 0.1)
					a.showVideoOSD(fmt.Sprintf("Sub Delay: %+.1fs", st.SubDelay-0.1))
				}
				ui.Textf(c, "%+.1fs", st.SubDelay).FontSize(11.5).TextColor(pal.text).FontFeatures("tnum").Width(44)
				if chipButton(c, "vsub-d+", "+0.1s", false, pal) {
					a.video.SetSubDelay(st.SubDelay + 0.1)
					a.showVideoOSD(fmt.Sprintf("Sub Delay: %+.1fs", st.SubDelay+0.1))
				}
			})
			subScale := st.SubScale
			if subScale <= 0 {
				subScale = 1.0
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Size").FontSize(11.5).TextColor(pal.textMuted).Width(42)
				if ui.Slider(c.Key("vsub-scale"), &subScale, 0.5, 2.0).Grow(1).Label("Subtitle Size").Changed() {
					a.video.SetSubScale(subScale)
				}
				ui.Textf(c, "%d%%", int(subScale*100+0.5)).FontSize(11).TextColor(pal.textMuted).FontFeatures("tnum").Width(36)
			})
			subPos := float64(st.SubPos)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Pos").FontSize(11.5).TextColor(pal.textMuted).Width(42)
				if ui.Slider(c.Key("vsub-pos"), &subPos, 20, 120).Grow(1).Label("Subtitle Position").Changed() {
					a.video.SetSubPos(int(subPos))
				}
				ui.Textf(c, "%d%%", st.SubPos).FontSize(11).TextColor(pal.textMuted).FontFeatures("tnum").Width(36)
			})
		})

		if len(st.Chapters) > 0 {
			ui.Box(c).Height(1).Background(pal.divider)
			ui.Column(c).Gap(4).Children(func() {
				ui.Textf(c, "CHAPTERS (%d)", len(st.Chapters)).FontSize(10.5).FontWeight(600).TextColor(pal.textFaint)
				for i, ch := range st.Chapters {
					chap := ch
					r := ui.Row(c.Key(fmt.Sprintf("vchap-%d", i))).Height(30).Padding(0, 6).Gap(8).Radius(6).AlignItems(ui.Center)
					if r.Hovered() {
						r.Background(pal.rowHover)
					}
					r.Children(func() {
						ui.Text(c, formatDuration(chap.Time)).FontSize(11).TextColor(pal.accent).FontFeatures("tnum").Width(42)
						ui.Text(c, chap.Title).FontSize(12).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					})
					if r.Clicked() {
						a.video.Seek(chap.Time)
						a.showVideoOSD("Chapter: " + chap.Title)
					}
				}
			})
		}
	})
}

func (a *App) inspectorVideoEQ(c *ui.Context, pal *palette) {
	if a.video == nil {
		return
	}
	st := a.video.State()
	ui.Column(c).Gap(12).Children(func() {
		// Aspect Ratio & Orientation
		ui.Column(c).Gap(6).Children(func() {
			ui.Text(c, "ASPECT & FRAMING").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint)
			ui.Row(c).Gap(4).Wrap().Children(func() {
				for _, asp := range []struct {
					val string
					lbl string
				}{{"", "Auto"}, {"16:9", "16:9"}, {"4:3", "4:3"}, {"21:9", "21:9"}, {"1:1", "1:1"}} {
					ratio := asp.val
					if chipButton(c, "vasp-"+asp.lbl, asp.lbl, st.Aspect == ratio, pal) {
						a.video.SetAspect(ratio)
						a.showVideoOSD("Aspect: " + asp.lbl)
					}
				}
			})
			ui.Row(c).Gap(6).Wrap().Children(func() {
				if chipButton(c, "vrot-90", fmt.Sprintf("Rotate %d°", st.Rotate), st.Rotate != 0, pal) {
					deg := a.video.Rotate90()
					a.showVideoOSD(fmt.Sprintf("Rotate: %d°", deg))
				}
				if chipButton(c, "vfit-fill", "Fill Screen", st.Panscan > 0.5, pal) {
					if st.Panscan > 0.5 {
						a.video.SetPanscan(0)
					} else {
						a.video.SetPanscan(1.0)
					}
				}
				if chipButton(c, "vpitch", "Pitch Sync", st.PitchCorrection, pal) {
					a.video.SetPitchCorrection(!st.PitchCorrection)
				}
			})
			z := st.Zoom
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Zoom").FontSize(11.5).TextColor(pal.textMuted).Width(42)
				if ui.Slider(c.Key("vid-zoom"), &z, -0.5, 1.5).Grow(1).Label("Video Zoom").Changed() {
					a.video.SetZoom(z)
				}
				ui.Textf(c, "%+.1f", st.Zoom).FontSize(11).TextColor(pal.textMuted).FontFeatures("tnum").Width(34)
			})
		})

		ui.Box(c).Height(1).Background(pal.divider)

		// Picture Equalizer
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "PICTURE EQUALIZER").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint)
				ui.Spacer(c)
				if chipButton(c, "veq-reset", "Reset", false, pal) {
					a.video.ResetEQ()
					a.showVideoOSD("Video settings reset")
				}
			})
			eqRow := func(key, label string, cur int, apply func(int)) {
				val := float64(cur)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, label).FontSize(11.5).TextColor(pal.textMuted).Width(68)
					if ui.Slider(c.Key(key), &val, -100, 100).Grow(1).Label(label).Changed() {
						apply(int(val))
					}
					ui.Textf(c, "%+d", cur).FontSize(11).TextColor(pal.textMuted).FontFeatures("tnum").Width(34)
				})
			}
			eqRow("veq-bri", "Brightness", st.Brightness, func(v int) { a.video.SetEQ(v, st.Contrast, st.Saturation, st.Gamma) })
			eqRow("veq-con", "Contrast", st.Contrast, func(v int) { a.video.SetEQ(st.Brightness, v, st.Saturation, st.Gamma) })
			eqRow("veq-sat", "Saturation", st.Saturation, func(v int) { a.video.SetEQ(st.Brightness, st.Contrast, v, st.Gamma) })
			eqRow("veq-gam", "Gamma", st.Gamma, func(v int) { a.video.SetEQ(st.Brightness, st.Contrast, st.Saturation, v) })
		})

		if st.Width > 0 && st.Height > 0 {
			ui.Box(c).Height(1).Background(pal.divider)
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, "STREAM INFO").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).Padding(0, 0, 4, 0)
				propRow(c, "Resolution", fmt.Sprintf("%dx%d", st.Width, st.Height), pal)
				if st.FPS > 0 {
					propRow(c, "Frame Rate", fmt.Sprintf("%.2f fps", st.FPS), pal)
				}
				if st.VideoCodec != "" {
					propRow(c, "Video", st.VideoCodec, pal)
				}
				if st.AudioCodec != "" {
					propRow(c, "Audio", st.AudioCodec, pal)
				}
			})
		}
	})
}

func (a *App) inspectorOutline(c *ui.Context, pal *palette) {
	if len(a.toc) == 0 {
		ui.Text(c, "No table of contents for this item.").FontSize(12).TextColor(pal.textMuted).Padding(8, 4)
		return
	}
	var renderItems func(items []model.TOCItem, depth int, prefix string)
	renderItems = func(items []model.TOCItem, depth int, prefix string) {
		for i, it := range items {
			key := fmt.Sprintf("%s-%d", prefix, i)
			indent := float32(min(depth, 4) * 12)
			r := ui.Row(c.Key(key)).MinHeight(28).Padding(4, 8, 4, 8+indent).Radius(6).AlignItems(ui.Center)
			if r.Hovered() {
				r.Background(pal.rowHover)
			}
			r.Children(func() {
				ui.Text(c, it.Title).FontSize(12).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1)
				if a.activeType == model.MediaPDF || a.activeType == model.MediaWord {
					ui.Textf(c, "%d", it.Page+1).FontSize(11).TextColor(pal.textFaint)
				} else if a.activeType == model.MediaText {
					ui.Textf(c, "L%d", it.Page+1).FontSize(11).TextColor(pal.textFaint)
				}
			})
			if r.Clicked() {
				item := it
				a.defer_(func() {
					switch a.activeType {
					case model.MediaPDF, model.MediaWord:
						a.setPDFPage(item.Page)
					case model.MediaEPUB:
						a.setEPUBChapter(item.Chapter)
					case model.MediaMarkdown:
						a.mdOpts.Anchor = "#" + item.Target
						a.mdOpts.AnchorVersion++
					case model.MediaText:
						a.setTextLine(item.Page)
					}
					a.mobileRight = false
				})
			}
			if len(it.Children) > 0 {
				renderItems(it.Children, depth+1, key)
			}
		}
	}
	renderItems(a.toc, 0, "toc")
}

func (a *App) inspectorBookmarks(c *ui.Context, pal *palette) {
	if a.activePath != "" && a.loadErr == "" {
		if actionButton(c, "add-bm-btn", "+ Bookmark Current Position", false, pal) {
			a.addCurrentBookmark()
		}
		ui.Box(c).Height(8)
	}
	if len(a.bookmarks) == 0 {
		ui.Text(c, "No bookmarks yet.").FontSize(12).TextColor(pal.textMuted).Padding(6, 2)
		return
	}
	for _, bm := range a.bookmarks {
		b := bm
		r := ui.Row(c.Key(fmt.Sprintf("bm-%d", b.ID))).MinHeight(34).Padding(4, 8).Gap(8).Radius(7).AlignItems(ui.Center)
		if r.Hovered() {
			r.Background(pal.rowHover)
		}
		r.Children(func() {
			ui.Icon(c, bookmarkIcon).Size(13, 13).TextColor(pal.accent).Shrink(0)
			ui.Text(c, b.Title).FontSize(12).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1)
			iconButton(c, fmt.Sprintf("del-bm-%d", b.ID), trashIcon, "Delete Bookmark", pal, false, func() {
				_ = a.store.DeleteBookmark(b.ID)
				a.loadAnnotations(a.activePath)
			})
		})
		if r.Clicked() {
			a.defer_(func() {
				switch b.MediaType {
				case model.MediaPDF, model.MediaWord:
					a.setPDFPage(b.Page)
				case model.MediaEPUB:
					a.setEPUBChapter(b.Chapter)
				case model.MediaMarkdown:
					if a.mdScroll.MaxY > 0 {
						a.mdScroll.Y = float32(b.Position) * a.mdScroll.MaxY
					}
				case model.MediaText:
					a.setTextLine(b.Page)
				case model.MediaVideo:
					if a.video != nil {
						a.video.Seek(time.Duration(b.Position * float64(time.Second)))
					}
				case model.MediaMusic:
					a.audio.Seek(time.Duration(b.Position * float64(time.Second)))
				}
				a.mobileRight = false
			})
		}
	}
}

func (a *App) inspectorNotes(c *ui.Context, pal *palette) {
	if a.activePath != "" && a.loadErr == "" {
		ui.Column(c).Gap(6).Padding(8).Radius(8).Background(pal.chip).Children(func() {
			nt := ui.TextInputBase(c.Key("note-title"), &a.noteTitleBuf).Placeholder("Note title (optional)").FontSize(12)
			nb := ui.TextInputBase(c.Key("note-body"), &a.noteBodyBuf).Placeholder("Write a note…").FontSize(12)
			a.noteInputFocused = nt.Focused() || nb.Focused()
			ui.Row(c).Gap(6).Children(func() {
				if actionButton(c, "save-note-btn", "Save Note", true, pal) {
					a.saveDraftNote()
				}
				if a.noteEditingID > 0 {
					if actionButton(c, "cancel-note-btn", "Cancel", false, pal) {
						a.noteEditingID = 0
						a.noteTitleBuf = ""
						a.noteBodyBuf = ""
					}
				}
			})
		})
		ui.Box(c).Height(10)
	}

	if len(a.highlights) > 0 {
		ui.Text(c, "HIGHLIGHTS").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).Padding(0, 2, 4, 2)
		for _, hl := range a.highlights {
			h := hl
			card := ui.Column(c.Key(fmt.Sprintf("hl-%d", h.ID))).Padding(8).Gap(4).Radius(8).
				Background(highlightColorFor(h.Color, pal)).Margin(0, 0, 6, 0)
			card.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					loc := fmt.Sprintf("p.%d", h.Page+1)
					if h.MediaType == model.MediaEPUB {
						loc = fmt.Sprintf("ch.%d", h.Chapter+1)
					}
					ui.Text(c, loc).FontSize(10.5).FontWeight(600).TextColor(pal.textMuted)
					ui.Spacer(c)
					iconButton(c, fmt.Sprintf("del-hl-%d", h.ID), trashIcon, "Delete Highlight", pal, false, func() {
						_ = a.store.DeleteHighlight(h.ID)
						a.loadAnnotations(a.activePath)
					})
				})
				ui.Text(c, "“"+h.Quote+"”").FontSize(12).TextColor(pal.text)
				if h.Note != "" {
					ui.Text(c, h.Note).FontSize(11.5).TextColor(pal.textMuted)
				}
			})
			if card.Clicked() {
				a.defer_(func() {
					if h.MediaType == model.MediaPDF || h.MediaType == model.MediaWord {
						a.setPDFPage(h.Page)
					} else if h.MediaType == model.MediaEPUB {
						a.setEPUBChapter(h.Chapter)
					}
					a.mobileRight = false
				})
			}
		}
		ui.Box(c).Height(8)
	}

	ui.Text(c, "NOTES").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).Padding(0, 2, 4, 2)
	if len(a.notes) == 0 {
		ui.Text(c, "No notes yet.").FontSize(12).TextColor(pal.textMuted).Padding(4, 2)
		return
	}
	for _, n := range a.notes {
		note := n
		card := ui.Column(c.Key(fmt.Sprintf("note-%d", note.ID))).Padding(8).Gap(3).Radius(8).
			Background(pal.rowHover).Margin(0, 0, 6, 0)
		card.Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, note.Title).FontSize(12).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1)
				iconButton(c, fmt.Sprintf("del-note-%d", note.ID), trashIcon, "Delete Note", pal, false, func() {
					_ = a.store.DeleteNote(note.ID)
					a.loadAnnotations(a.activePath)
				})
			})
			ui.Text(c, note.Body).FontSize(12).TextColor(pal.textMuted)
		})
		if card.Clicked() {
			a.noteEditingID = note.ID
			a.noteTitleBuf = note.Title
			a.noteBodyBuf = note.Body
		}
	}
}

func (a *App) inspectorQueue(c *ui.Context, pal *palette) {
	st := a.audio.State()
	ui.Row(c).Gap(6).Padding(0, 0, 8, 0).AlignItems(ui.Center).Children(func() {
		iconButton(c, "q-shuf", shuffleIcon, "Shuffle", pal, st.Shuffle, func() {
			a.audio.SetShuffle(!st.Shuffle)
			a.saveSettings()
		})
		iconButton(c, "q-rep", repeatIcon, "Repeat: "+string(st.Repeat), pal, st.Repeat != model.RepeatOff, func() {
			a.audio.CycleRepeat()
			a.saveSettings()
		})
		ui.Spacer(c)
		ui.Textf(c, "%d tracks", len(st.Queue)).FontSize(11).TextColor(pal.textFaint)
	})
	if len(st.Queue) == 0 {
		ui.Text(c, "Open a music file to populate the playback queue.").FontSize(12).TextColor(pal.textMuted).Padding(4, 2)
		return
	}

	// Build actual playback order starting from the current position.
	ordered := make([]int, 0, len(st.Queue))
	if len(st.Order) == len(st.Queue) && st.OrderPos >= 0 && st.OrderPos < len(st.Order) {
		for _, idx := range st.Order[st.OrderPos:] {
			ordered = append(ordered, idx)
		}
		for _, idx := range st.Order[:st.OrderPos] {
			ordered = append(ordered, idx)
		}
	} else {
		for i := range st.Queue {
			ordered = append(ordered, i)
		}
	}

	renderRow := func(pos int, idx int) {
		q := st.Queue[idx]
		cur := idx == st.Index
		r := ui.Row(c.Key(fmt.Sprintf("qrow-%d-%d-%s", pos, idx, q.Path))).Height(44).Padding(0, 8).Gap(8).Radius(7).AlignItems(ui.Center)
		if cur {
			r.Background(pal.accent.Alpha(0.12))
		} else if r.Hovered() {
			r.Background(pal.rowHover)
		}
		r.Children(func() {
			a.musicCoverBox(c, q.Path, 28, 5, pal)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				titleCol := pal.text
				if cur {
					titleCol = pal.accent
				}
				ui.Text(c, q.Title).FontSize(12).FontWeight(500).TextColor(titleCol).SingleLine().Ellipsis("…")
				ui.Text(c, a.trackArtistOrFolder(q)).FontSize(10.5).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
			})
			if q.Duration > 0 {
				ui.Text(c, formatSeconds(q.Duration)).FontSize(10.5).TextColor(pal.textMuted).FontFeatures("tnum").Shrink(0)
			}
		})
		if r.Clicked() {
			a.defer_(func() { _ = a.audio.PlayIndex(idx, false) })
		}
	}

	if st.Index >= 0 && st.Index < len(st.Queue) {
		ui.Text(c, "NOW PLAYING").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).Padding(2, 2, 4, 2)
		renderRow(0, st.Index)
	}
	if len(ordered) > 1 {
		lbl := "NEXT IN QUEUE"
		if st.Shuffle {
			lbl = "NEXT IN QUEUE (SHUFFLED)"
		}
		ui.Text(c, lbl).FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).Padding(10, 2, 4, 2)
		for pos, idx := range ordered {
			if idx == st.Index {
				continue
			}
			renderRow(pos+1, idx)
		}
	}
}

func (a *App) handleShortcuts(c *ui.Context) {
	tab := a.expTab()
	editingText := a.noteInputFocused || c.FocusTakesText() || (tab != nil && (tab.AddrEditing || tab.RenPath != "")) || (a.exp != nil && (a.exp.NewItemOpen || a.exp.ArcPassOpen))

	if c.Shortcut(ui.Cmd, ui.KeyS) && a.activeType == model.MediaText && a.textEditMode {
		_ = a.saveTextFile()
	}
	if c.Shortcut(ui.Cmd, ui.KeyE) && a.activeType == model.MediaText && !a.noteInputFocused && !(a.exp != nil && a.exp.ArcPassOpen) {
		a.toggleTextEditMode()
	}

	if c.Shortcut(ui.Cmd, ui.KeyEqual) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual) {
		a.stepUIZoom(0.10)
	}
	if c.Shortcut(ui.Cmd, ui.KeyMinus) {
		a.stepUIZoom(-0.10)
	}
	if c.Shortcut(ui.Cmd, ui.Key0) {
		a.setUIZoom(1.0)
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.paletteOpen = !a.paletteOpen
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) && a.activeType.IsReader() {
		a.searchOpen = !a.searchOpen
	}
	if c.Shortcut(ui.Cmd, ui.KeyD) && a.activePath != "" {
		a.addCurrentBookmark()
	}
	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		a.toggleSidebar()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBackslash) {
		a.toggleRightSidebar()
	}
	if c.Shortcut(ui.Cmd, ui.KeyT) {
		a.NewTab(homeOrRoot())
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) && a.exp != nil {
		a.CloseTab(a.exp.ActiveTab)
	}
	if c.Shortcut(ui.Cmd, ui.KeyTab) {
		a.NextTab()
	}
	if c.Shortcut(ui.Alt, ui.KeyLeft) {
		a.GoBack()
	}
	if c.Shortcut(ui.Alt, ui.KeyRight) {
		a.GoForward()
	}
	if c.Shortcut(ui.Alt, ui.KeyUp) {
		a.GoUp()
	}
	if c.Shortcut(0, ui.KeyF5) {
		a.RefreshActiveTab()
	}
	if c.Shortcut(ui.Alt, ui.KeyP) {
		a.TogglePreviewPane()
	}
	if c.Shortcut(ui.Alt, ui.KeyD) || c.Shortcut(ui.Cmd, ui.KeyL) {
		if tab != nil {
			tab.AddrEditing = true
			tab.AddrBuf = tab.location().Dir
			tab.AddrFocus = true
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyN) {
		a.OpenNewItemDialog(true)
	}

	if c.Shortcut(ui.Alt, ui.Key1) {
		a.SwitchSuiteMode(model.ModeFiles)
	}
	if c.Shortcut(ui.Alt, ui.Key2) {
		a.SwitchSuiteMode(model.ModeWave)
	}
	if c.Shortcut(ui.Alt, ui.Key3) {
		a.SwitchSuiteMode(model.ModeVids)
	}
	if c.Shortcut(ui.Alt, ui.Key4) {
		a.SwitchSuiteMode(model.ModeRead)
	}
	if c.Shortcut(ui.Alt, ui.Key5) {
		a.SwitchSuiteMode(model.ModeLens)
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if a.modeMenuOpen {
			a.modeMenuOpen = false
		} else if a.vidMenuOpen {
			a.vidMenuOpen = false
		} else if a.vidFullscreen {
			a.toggleVideoFullscreen()
		} else if a.exp != nil && a.exp.ChevOpen {
			a.exp.ChevOpen = false
		} else if a.exp != nil && a.exp.CtxOpen {
			a.exp.CtxOpen = false
		} else if a.exp != nil && a.exp.NewItemOpen {
			a.exp.NewItemOpen = false
		} else if a.exp != nil && a.exp.ArcPassOpen {
			a.exp.ArcPassOpen = false
		} else if a.exp != nil && a.exp.PropsOpen {
			a.exp.PropsOpen = false
		} else if a.exp != nil && a.exp.ConfirmDelOpen {
			a.exp.ConfirmDelOpen = false
		} else if a.exp != nil && a.exp.ConflictOpen {
			a.ReplyConflict(explorer.ConflictAsk, true)
		} else if tab != nil && tab.RenPath != "" {
			a.CancelInlineRename(tab)
		} else if tab != nil && tab.AddrEditing {
			tab.AddrEditing = false
		} else if a.paletteOpen {
			a.paletteOpen = false
		} else if a.settingsOpen {
			a.settingsOpen = false
		} else if a.searchOpen {
			a.searchOpen = false
		}
	}

	// File Explorer navigation & file-ops shortcuts when viewing a folder (and not typing text).
	loc := TabLocation{}
	if tab != nil {
		loc = tab.location()
	}
	if !editingText && !a.paletteOpen && !a.settingsOpen && !a.searchOpen && a.activeType == "" && loc.Dir != "" && !loc.RecentMode {
		if c.Shortcut(ui.Cmd, ui.KeyA) {
			a.SelectAll(tab)
		}
		if c.Shortcut(ui.Cmd, ui.KeyC) {
			a.CopySelection(false)
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyC) {
			a.CopyAsPath()
		}
		if c.Shortcut(ui.Cmd, ui.KeyX) {
			a.CopySelection(true)
		}
		if c.Shortcut(ui.Cmd, ui.KeyV) {
			a.PasteIntoActiveDir()
		}
		if c.Shortcut(ui.Cmd, ui.KeyZ) {
			a.UndoLast()
		}
		if c.Shortcut(ui.Cmd, ui.KeyY) {
			a.RedoLast()
		}
		if c.Shortcut(0, ui.KeyF2) {
			if paths := a.SelectedPaths(tab); len(paths) == 1 {
				a.StartInlineRename(tab, paths[0])
			}
		}
		if c.Shortcut(0, ui.KeyDelete) {
			a.DeleteSelection(false)
		}
		if c.Shortcut(ui.Shift, ui.KeyDelete) {
			a.DeleteSelection(true)
		}
		if c.Shortcut(ui.Alt, ui.KeyEnter) {
			a.OpenProperties(a.SelectedPaths(tab))
		}
		if c.Shortcut(0, ui.KeyEnter) {
			if paths := a.SelectedPaths(tab); len(paths) == 1 {
				for _, e := range tab.Entries {
					if e.Path == paths[0] {
						a.OpenEntry(e)
						break
					}
				}
			}
		}
		down := c.Shortcut(0, ui.KeyDown)
		up := !down && c.Shortcut(0, ui.KeyUp)
		if down || up {
			if len(tab.Entries) > 0 {
				dir := 1
				if up {
					dir = -1
				}
				nextIdx := 0
				if up && tab.LastClicked == "" {
					nextIdx = len(tab.Entries) - 1
				} else {
					for i, e := range tab.Entries {
						if e.Path == tab.LastClicked {
							nextIdx = min(max(i+dir, 0), len(tab.Entries)-1)
							break
						}
					}
				}
				a.SelectEntry(tab, tab.Entries[nextIdx].Path, false, false)
			}
		}
	}

	if !editingText && !a.paletteOpen && !a.settingsOpen && !a.searchOpen && a.activeType != "" {
		if c.Shortcut(0, ui.KeySpace) {
			switch a.activeType {
			case model.MediaVideo:
				if a.video != nil {
					a.video.TogglePlay()
				}
			case model.MediaMusic:
				a.audio.TogglePlay()
			}
		}
		if c.Shortcut(0, ui.KeyLeft) {
			switch a.activeType {
			case model.MediaPDF, model.MediaWord:
				a.setPDFPage(a.pdfPage - 1)
			case model.MediaEPUB:
				a.setEPUBChapter(a.epubChapter - 1)
			case model.MediaVideo:
				if a.video != nil {
					a.video.Seek(a.video.State().Position - 5*time.Second)
					a.showVideoOSD("-5s")
				}
			}
		}
		if c.Shortcut(0, ui.KeyRight) {
			switch a.activeType {
			case model.MediaPDF, model.MediaWord:
				a.setPDFPage(a.pdfPage + 1)
			case model.MediaEPUB:
				a.setEPUBChapter(a.epubChapter + 1)
			case model.MediaVideo:
				if a.video != nil {
					a.video.Seek(a.video.State().Position + 5*time.Second)
					a.showVideoOSD("+5s")
				}
			}
		}
		if a.activeType == model.MediaText && !a.textEditMode && a.textDoc != nil && len(a.textDoc.Lines) > 0 {
			if c.Shortcut(0, ui.KeyDown) {
				next := min(max(a.textSelLine+1, 0), len(a.textDoc.Lines)-1)
				a.textSelLine = next
				a.textList.ScrollIntoView(next)
			}
			if c.Shortcut(0, ui.KeyUp) {
				next := a.textSelLine - 1
				if a.textSelLine < 0 {
					next = len(a.textDoc.Lines) - 1
				}
				next = min(max(next, 0), len(a.textDoc.Lines)-1)
				a.textSelLine = next
				a.textList.ScrollIntoView(next)
			}
		}
		if a.activeType == model.MediaVideo && a.video != nil {
			if c.Shortcut(ui.Shift, ui.KeyLeft) {
				a.video.Seek(a.video.State().Position - time.Second)
				a.showVideoOSD("-1s")
			}
			if c.Shortcut(ui.Shift, ui.KeyRight) {
				a.video.Seek(a.video.State().Position + time.Second)
				a.showVideoOSD("+1s")
			}
			if c.Shortcut(ui.Cmd, ui.KeyLeft) {
				a.video.Seek(a.video.State().Position - 30*time.Second)
				a.showVideoOSD("-30s")
			}
			if c.Shortcut(ui.Cmd, ui.KeyRight) {
				a.video.Seek(a.video.State().Position + 30*time.Second)
				a.showVideoOSD("+30s")
			}
			if c.Shortcut(0, ui.KeyUp) {
				v := min(a.video.State().Volume+0.05, 1.5)
				a.setVideoVolume(v)
				a.showVideoOSD(fmt.Sprintf("Volume: %d%%", int(v*100+0.5)))
			}
			if c.Shortcut(0, ui.KeyDown) {
				v := max(a.video.State().Volume-0.05, 0)
				a.setVideoVolume(v)
				a.showVideoOSD(fmt.Sprintf("Volume: %d%%", int(v*100+0.5)))
			}
			if c.Shortcut(0, ui.KeyM) {
				m := !a.video.State().Muted
				a.video.SetMuted(m)
				if m {
					a.showVideoOSD("Muted")
				} else {
					a.showVideoOSD("Unmuted")
				}
			}
			if c.Shortcut(0, ui.KeyF) || c.Shortcut(0, ui.KeyF11) {
				a.toggleVideoFullscreen()
			}
			if c.Shortcut(0, ui.KeyPeriod) {
				a.video.FrameStep()
				a.showVideoOSD("Frame Step")
			}
			if c.Shortcut(0, ui.KeyComma) {
				a.video.FrameBackStep()
				a.showVideoOSD("Frame Back")
			}
			if c.Shortcut(0, ui.KeyBracketRight) {
				sp := min(a.video.State().Speed+0.25, 4.0)
				a.video.SetSpeed(sp)
				a.showVideoOSD(fmt.Sprintf("Speed: %.2gx", sp))
			}
			if c.Shortcut(0, ui.KeyBracketLeft) {
				sp := max(a.video.State().Speed-0.25, 0.25)
				a.video.SetSpeed(sp)
				a.showVideoOSD(fmt.Sprintf("Speed: %.2gx", sp))
			}
			if c.Shortcut(0, ui.KeyV) {
				a.showVideoOSD(a.video.CycleSubtitleTrack())
			}
			if c.Shortcut(0, ui.KeyB) {
				a.showVideoOSD(a.video.CycleAudioTrack())
			}
			if c.Shortcut(0, ui.KeyG) {
				d := a.video.State().SubDelay - 0.1
				a.video.SetSubDelay(d)
				a.showVideoOSD(fmt.Sprintf("Sub Delay: %+.1fs", d))
			}
			if c.Shortcut(0, ui.KeyH) {
				d := a.video.State().SubDelay + 0.1
				a.video.SetSubDelay(d)
				a.showVideoOSD(fmt.Sprintf("Sub Delay: %+.1fs", d))
			}
			if c.Shortcut(0, ui.KeyA) {
				a.showVideoOSD(a.video.CycleAspect())
			}
			if c.Shortcut(0, ui.KeyR) {
				deg := a.video.Rotate90()
				a.showVideoOSD(fmt.Sprintf("Rotate: %d°", deg))
			}
			if c.Shortcut(0, ui.KeyS) {
				a.captureVideoSnapshot()
			}
		}
	}
}
