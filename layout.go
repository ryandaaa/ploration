package main

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"wannawave/internal/model"
)

const (
	barMid   = 28
	topBarH  = 52
	headerH  = 44
	cardGap  = 8
	rowInset = 10
)

var sidebarMotion = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func (a *App) view(c *ui.Context) {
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

	if isMobile {
		a.mobileShell(c, pal, row)
	} else {
		a.desktopShell(c, pal, bar, row)
	}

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

	// Keep playback scrubbers and clocks smooth while audio or video plays.
	if a.audio.State().Playing || (a.video != nil && a.video.State().Playing) {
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
			iconButton(c, "side-toggle", sidebarIcon, "Toggle Sidebar", pal, false, a.toggleSidebar)
		}
		ui.Text(c, "WannaWave").FontSize(13.5).FontWeight(600).TextColor(pal.text).SingleLine()
		ui.Spacer(c)
		iconButton(c, "open-file", plusIcon, "Open File (Ctrl+O)", pal, false, a.openDialogFile)
		iconButton(c, "open-folder", folderIcon, "Open Folder", pal, false, a.openDialogFolder)
	})

	// Media filter chips
	ui.Row(c).Padding(0, 10, 8, 10).Gap(4).Wrap().Children(func() {
		filters := []struct {
			label string
			mt    model.MediaType
		}{
			{"All", ""},
			{"Video", model.MediaVideo},
			{"Music", model.MediaMusic},
			{"PDF", model.MediaPDF},
			{"MD", model.MediaMarkdown},
			{"EPUB", model.MediaEPUB},
		}
		for _, f := range filters {
			if chipButton(c, "flt-"+f.label, f.label, a.filterType == f.mt, pal) {
				a.filterType = f.mt
				a.refreshRecents()
			}
		}
	})

	// Scrollable library / folder + recents
	ui.Scroll(c.Key("side-scroll")).Grow(1).Padding(0, 8, 10, 8).Children(func() {
		if a.folderPath != "" && len(a.folderFiles) > 0 {
			ui.Row(c).Height(26).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, strings.ToUpper(filepath.Base(a.folderPath))).FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
				ui.Spacer(c)
				ui.Textf(c, "%d", len(a.folderFiles)).FontSize(10.5).TextColor(pal.textFaint)
			})
			for i, it := range a.folderFiles {
				if a.filterType != "" && it.MediaType != a.filterType {
					continue
				}
				if i >= 60 {
					break
				}
				a.sidebarItemRow(c, pal, "fld-"+it.Path, it, false)
			}
			ui.Box(c).Height(10)
		}

		ui.Row(c).Height(26).Padding(0, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "RECENT").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			if len(a.recents) > 0 {
				ui.Textf(c, "%d", len(a.recents)).FontSize(10.5).TextColor(pal.textFaint)
			}
		})
		if len(a.recents) == 0 {
			ui.Text(c, "Drop files or click + to open video, music, PDF, Markdown, or EPUB.").
				FontSize(12).TextColor(pal.textMuted).Padding(8, 6)
		} else {
			for _, it := range a.recents {
				a.sidebarItemRow(c, pal, "rec-"+it.Path, it, true)
			}
		}
	})

	// Sidebar Footer
	ui.Row(c).Height(40).Shrink(0).Padding(0, 10).Gap(4).AlignItems(ui.Center).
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
			iconButton(c, "go-home", homeIcon, "Home", pal, false, func() {
				a.saveProgress()
				a.closeActiveMedia()
				a.activeType = ""
				a.activePath = ""
				a.activeTitle = ""
				a.loadErr = ""
			})
		}
	})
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
			return fmt.Sprintf("PDF · p.%d/%d", it.Page+1, it.TotalPages)
		}
		return "PDF"
	case model.MediaEPUB:
		if it.TotalPages > 0 {
			return fmt.Sprintf("EPUB · ch.%d/%d", it.Chapter+1, it.TotalPages)
		}
		return "EPUB"
	case model.MediaVideo:
		if it.Duration > 0 && it.Position > 1 {
			return fmt.Sprintf("Video · %s / %s", formatSeconds(it.Position), formatSeconds(it.Duration))
		}
		return "Video"
	case model.MediaMusic:
		if it.Duration > 0 {
			return "Music · " + formatSeconds(it.Duration)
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
		a.cardHeader(c, pal, bar, showLeftBtn, isMobile)
		if a.searchOpen && a.activeType.IsReader() && a.loadErr == "" {
			a.searchBar(c, pal)
		}
		ui.Box(c).Grow(1).MinHeight(0).Children(func() {
			switch {
			case a.loadErr != "":
				a.errorView(c, pal)
			case a.activeType == "":
				a.homeView(c, pal)
			case a.activeType == model.MediaVideo:
				a.videoView(c, pal)
			case a.activeType == model.MediaMusic:
				a.musicView(c, pal)
			case a.activeType == model.MediaPDF:
				a.pdfView(c, pal)
			case a.activeType == model.MediaMarkdown:
				a.markdownView(c, pal)
			case a.activeType == model.MediaEPUB:
				a.epubView(c, pal)
			}
		})

		// Persistent Mini-Player whenever Music queue is active and user isn't currently on full Music screen.
		if st := a.audio.State(); st.Active && a.activeType != model.MediaMusic {
			a.miniPlayerBar(c, pal, st)
		}
	})
}

func (a *App) cardHeader(c *ui.Context, pal *palette, bar ui.TitleBar, showLeftBtn bool, isMobile bool) {
	leftPad := float32(12)
	if !isMobile && showLeftBtn && bar.Left > 0 {
		leftPad = bar.Left + 8
	}
	ui.Row(c).Height(headerH).Shrink(0).Padding(0, 10, 0, leftPad).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).DragWindow().Children(func() {
		if isMobile {
			iconButton(c, "mob-left", sidebarIcon, "Library & Recent", pal, a.mobileLeft, func() {
				a.mobileLeft = !a.mobileLeft
			})
		} else if showLeftBtn {
			iconButton(c, "hdr-left", sidebarIcon, "Show Sidebar", pal, false, a.toggleSidebar)
			iconButton(c, "hdr-open", plusIcon, "Open File", pal, false, a.openDialogFile)
		}

		title := a.activeTitle
		if title == "" {
			title = "WannaWave"
		}
		if a.activeType != "" {
			ui.Icon(c, mediaIcon(a.activeType)).Size(15, 15).TextColor(mediaAccent(a.activeType, pal)).Shrink(0)
		}
		ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		if a.activePath != "" && !isMobile {
			ui.Text(c, filepath.Base(filepath.Dir(a.activePath))).FontSize(11.5).TextColor(pal.textFaint).SingleLine().Ellipsis("…").Shrink(1)
		}
		ui.Spacer(c)

		if a.activeType.IsReader() && a.loadErr == "" {
			iconButton(c, "hdr-find", searchIcon, "Find (Ctrl+F)", pal, a.searchOpen, func() {
				a.searchOpen = !a.searchOpen
			})
		}
		if a.activePath != "" && a.loadErr == "" {
			iconButton(c, "hdr-bm", bookmarkIcon, "Bookmark (Ctrl+D)", pal, false, a.addCurrentBookmark)
		}
		if a.activeType == model.MediaMarkdown || a.activeType == model.MediaEPUB {
			if !isMobile {
				if chipButton(c, "rt-cycle", "Theme: "+string(a.cfg.ReaderTheme), false, pal) {
					order := []model.ReaderTheme{model.ReaderPaper, model.ReaderLight, model.ReaderSepia, model.ReaderDark}
					cur := slices.Index(order, a.cfg.ReaderTheme)
					a.setReaderTheme(order[(cur+1)%len(order)])
				}
			}
			iconButton(c, "font-dec", zoomOutIcon, "Smaller Text", pal, false, func() { a.adjustFontSize(-1) })
			iconButton(c, "font-inc", zoomInIcon, "Larger Text", pal, false, func() { a.adjustFontSize(1) })
		}
		if isMobile {
			iconButton(c, "mob-right", sidebarRightIcon, "Inspector", pal, a.mobileRight, func() {
				a.mobileRight = !a.mobileRight
			})
		} else {
			iconButton(c, "hdr-right", sidebarRightIcon, "Toggle Inspector", pal, !a.cfg.RightHidden, a.toggleRightSidebar)
		}

		// Native window controls when custom titlebar is active on Linux/Windows
		if !isMobile && runtime.GOOS != "darwin" && a.win != nil {
			ui.Box(c).Width(1).Height(16).Background(pal.divider).Margin(0, 2)
			iconButton(c, "win-min", minIcon, "Minimize", pal, false, func() { a.win.Minimize() })
			iconButton(c, "win-max", maxIcon, "Maximize", pal, false, func() {
				if a.win.IsMaximized() {
					a.win.Unmaximize()
				} else {
					a.win.Maximize()
				}
			})
			iconButton(c, "win-close", closeIcon, "Close", pal, false, func() { a.win.Close() })
		}
	})
}

func (a *App) searchBar(c *ui.Context, pal *palette) {
	ui.Row(c).Height(38).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).
		Background(pal.controlHover).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
		ui.Icon(c, searchIcon).Size(14, 14).TextColor(pal.textMuted)
		in := ui.TextInputBase(c.Key("doc-search"), &a.searchQ).Placeholder("Search in document…").Grow(1).MinWidth(0).FontSize(12.5).AutoFocus()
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

func (a *App) rightInspector(c *ui.Context, pal *palette, isMobile bool) {
	ui.Row(c).Height(topBarH).Shrink(0).Padding(0, 10).AlignItems(ui.Center).Gap(6).DragWindow().Children(func() {
		ui.Segmented(c.Key("right-tabs"), &a.rightTab, "Outline", "Marks", "Notes", "Queue").
			Label("Inspector Tabs").Grow(1).FillEqually()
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
				if a.activeType == model.MediaPDF {
					ui.Textf(c, "%d", it.Page+1).FontSize(11).TextColor(pal.textFaint)
				}
			})
			if r.Clicked() {
				item := it
				a.defer_(func() {
					switch a.activeType {
					case model.MediaPDF:
						a.setPDFPage(item.Page)
					case model.MediaEPUB:
						a.setEPUBChapter(item.Chapter)
					case model.MediaMarkdown:
						a.mdOpts.Anchor = "#" + item.Target
						a.mdOpts.AnchorVersion++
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
				case model.MediaPDF:
					a.setPDFPage(b.Page)
				case model.MediaEPUB:
					a.setEPUBChapter(b.Chapter)
				case model.MediaMarkdown:
					if a.mdScroll.MaxY > 0 {
						a.mdScroll.Y = float32(b.Position) * a.mdScroll.MaxY
					}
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
					if h.MediaType == model.MediaPDF {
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
	for i, q := range st.Queue {
		idx := i
		cur := i == st.Index
		r := ui.Row(c.Key(fmt.Sprintf("qrow-%d-%s", i, q.Path))).Height(38).Padding(0, 8).Gap(8).Radius(7).AlignItems(ui.Center)
		if cur {
			r.Background(pal.accent.Alpha(0.12))
		} else if r.Hovered() {
			r.Background(pal.rowHover)
		}
		r.Children(func() {
			ui.Icon(c, musicIcon).Size(13, 13).TextColor(pal.accent).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, q.Title).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("…")
				if q.Artist != "" {
					ui.Text(c, q.Artist).FontSize(10.5).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
				}
			})
		})
		if r.Clicked() {
			a.defer_(func() { _ = a.audio.PlayIndex(idx, false) })
		}
	}
}

func (a *App) handleShortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, 'k') {
		a.paletteOpen = !a.paletteOpen
	}
	if c.Shortcut(ui.Cmd, 'f') && a.activeType.IsReader() {
		a.searchOpen = !a.searchOpen
	}
	if c.Shortcut(ui.Cmd, 'd') && a.activePath != "" {
		a.addCurrentBookmark()
	}
	if c.Shortcut(ui.Cmd, '\\') {
		a.toggleSidebar()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, '\\') {
		a.toggleRightSidebar()
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if a.paletteOpen {
			a.paletteOpen = false
		} else if a.settingsOpen {
			a.settingsOpen = false
		} else if a.searchOpen {
			a.searchOpen = false
		}
	}
	if !a.paletteOpen && !a.settingsOpen && !a.searchOpen && !a.noteInputFocused {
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
			case model.MediaPDF:
				a.setPDFPage(a.pdfPage - 1)
			case model.MediaEPUB:
				a.setEPUBChapter(a.epubChapter - 1)
			case model.MediaVideo:
				if a.video != nil {
					a.video.Seek(a.video.State().Position - 5*time.Second)
				}
			}
		}
		if c.Shortcut(0, ui.KeyRight) {
			switch a.activeType {
			case model.MediaPDF:
				a.setPDFPage(a.pdfPage + 1)
			case model.MediaEPUB:
				a.setEPUBChapter(a.epubChapter + 1)
			case model.MediaVideo:
				if a.video != nil {
					a.video.Seek(a.video.State().Position + 5*time.Second)
				}
			}
		}
	}
}
