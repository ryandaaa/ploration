package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"wannawave/internal/explorer"
	"wannawave/internal/model"
)

func entryIconAndColor(e explorer.Entry, pal *palette) (*ui.SVG, ui.Color) {
	if e.IsDir {
		return folderIcon, pal.accent
	}
	if e.MediaType != model.MediaUnknown {
		return mediaIcon(e.MediaType), mediaAccent(e.MediaType, pal)
	}
	if e.IsImage {
		if pal.mono {
			return imageIcon, pal.textMuted
		}
		return imageIcon, pal.success
	}
	if e.IsArchive {
		if pal.mono {
			return zipIcon, pal.textMuted
		}
		return zipIcon, pal.attention
	}
	return fileIcon, pal.textMuted
}

func (a *App) explorerTabBar(c *ui.Context, pal *palette, bar ui.TitleBar, showLeftBtn, isMobile bool) {
	if a.exp == nil {
		return
	}
	leftPad := float32(10)
	if !isMobile && showLeftBtn && bar.Left > 0 {
		leftPad = bar.Left + 8
	}
	ui.Row(c).Height(headerH).Shrink(0).Padding(0, 8, 0, leftPad).Gap(6).AlignItems(ui.Center).
		Background(pal.sidebar).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).DragWindow().Children(func() {
		if isMobile {
			iconButton(c, "mob-left", sidebarIcon, "Navigation & Library", pal, a.mobileLeft, func() {
				a.mobileLeft = !a.mobileLeft
			})
		} else if showLeftBtn {
			iconButton(c, "hdr-left", sidebarIcon, "Show Navigation Pane", pal, false, a.toggleSidebar)
		}

		// Tab strip
		ui.ScrollHorizontal(c.Key("tab-strip")).Grow(1).MinWidth(0).Scrollbars(false).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				for i, tb := range a.exp.Tabs {
					idx := i
					tab := tb
					active := idx == a.exp.ActiveTab
					bg := ui.Transparent
					fg := pal.textMuted
					if active {
						bg = pal.card
						fg = pal.text
					}
					tbox := ui.Row(c.Key(fmt.Sprintf("exp-tab-%d", tab.ID))).Height(32).
						MinWidth(100).MaxWidth(190).Padding(0, 8, 0, 10).Gap(6).Radius(8).
						Background(bg).AlignItems(ui.Center)
					if !active && tbox.Hovered() {
						tbox.Background(pal.rowHover)
					}
					if dropped := tbox.DroppedFiles(); len(dropped) > 0 {
						loc := tab.location()
						if loc.Dir != "" && !loc.RecentMode {
							a.defer_(func() { a.RunCopyOrMove(dropped, loc.Dir, false, nil) })
						}
					}
					if loc := tab.location(); loc.Dir != "" && !loc.RecentMode {
						a.checkInternalDropTarget(tbox, loc.Dir, pal)
					}
					tbox.Children(func() {
						ico := folderIcon
						col := pal.accent
						loc := tab.location()
						if loc.RecentMode {
							ico = homeIcon
						} else if loc.MediaPath != "" {
							mt := model.MediaTypeForExt(loc.MediaPath)
							ico = mediaIcon(mt)
							col = mediaAccent(mt, pal)
						}
						ui.Icon(c, ico).Size(13, 13).TextColor(col).Shrink(0)
						lbl := tab.Title
						if lbl == "" {
							lbl = "Explorer"
						}
						ui.Text(c, lbl).FontSize(12).FontWeight(500).TextColor(fg).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
						closeBtn := ui.ButtonBase(c.Key(fmt.Sprintf("exp-tab-x-%d", tab.ID))).Size(20, 20).Radius(5).Center().
							TextColor(pal.textMuted).Label("Close tab " + lbl)
						if closeBtn.Hovered() {
							closeBtn.Background(pal.rowHover).TextColor(pal.text)
						}
						closeBtn.Children(func() { ui.Icon(c, closeIcon).Size(11, 11) })
						if closeBtn.Clicked() {
							a.defer_(func() { a.CloseTab(idx) })
						}
					})
					if tbox.Clicked() {
						a.defer_(func() { a.SwitchTab(idx) })
					}
				}
				iconButton(c, "tab-new", plusIcon, "New Tab (Ctrl+T)", pal, false, func() {
					curDir := homeOrRoot()
					if t := a.expTab(); t != nil && t.location().Dir != "" {
						curDir = t.location().Dir
					}
					a.NewTab(curDir)
				})
			})
		})

		// Document reader actions when tab holds an active media/document item
		if a.activeType.IsReader() && a.loadErr == "" {
			iconButton(c, "hdr-find", searchIcon, "Find (Ctrl+F)", pal, a.searchOpen, func() {
				a.searchOpen = !a.searchOpen
			})
		}
		if a.activePath != "" && a.loadErr == "" {
			iconButton(c, "hdr-bm", bookmarkIcon, "Bookmark (Ctrl+D)", pal, false, a.addCurrentBookmark)
		}
		if (a.activeType == model.MediaMarkdown || a.activeType == model.MediaEPUB) && !isMobile {
			if chipButton(c, "rt-cycle", "Theme: "+string(a.cfg.ReaderTheme), false, pal) {
				order := []model.ReaderTheme{model.ReaderPaper, model.ReaderLight, model.ReaderSepia, model.ReaderDark}
				cur := slices.Index(order, a.cfg.ReaderTheme)
				a.setReaderTheme(order[(cur+1)%len(order)])
			}
			iconButton(c, "font-dec", zoomOutIcon, "Smaller Text", pal, false, func() { a.adjustFontSize(-1) })
			iconButton(c, "font-inc", zoomInIcon, "Larger Text", pal, false, func() { a.adjustFontSize(1) })
		}

		if isMobile {
			iconButton(c, "mob-right", sidebarRightIcon, "Preview & Inspector", pal, a.mobileRight, func() {
				a.mobileRight = !a.mobileRight
			})
		} else {
			iconButton(c, "hdr-right", sidebarRightIcon, "Toggle Inspector", pal, !a.cfg.RightHidden, a.toggleRightSidebar)
		}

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

func (a *App) mediaNavigationStrip(c *ui.Context, pal *palette, tab *ExplorerTab) {
	ui.Row(c).Height(38).Shrink(0).Padding(0, 10).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
		canBack := tab != nil && tab.HistIdx > 0
		if expToolbarBtn(c, "med-back", chevronLeftIcon, "Back", canBack, false, pal) {
			a.GoBack()
		}
		if a.activeType != "" {
			ui.Icon(c, mediaIcon(a.activeType)).Size(14, 14).TextColor(mediaAccent(a.activeType, pal)).Shrink(0)
		}
		ui.Text(c, a.activeTitle).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("...").Shrink(1).MinWidth(0)
		if a.activePath != "" {
			ui.Text(c, a.activePath).FontSize(11).TextColor(pal.textFaint).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
		} else {
			ui.Spacer(c)
		}
		if actionButton(c, "med-reveal", "Show Folder", false, pal) {
			if a.activePath != "" {
				a.OpenExplorerDir(filepath.Dir(a.activePath))
			}
		}
	})
}

func (a *App) explorerView(c *ui.Context, pal *palette, isMobile bool) {
	tab := a.expTab()
	if tab == nil {
		return
	}
	winW, _ := c.Size()
	compact := isMobile || winW < 760

	ui.Column(c.Key("exp-root")).Fill().Children(func() {
		a.explorerNavBar(c, pal, tab, compact)
		a.explorerCommandBar(c, pal, tab, compact)

		ui.Box(c).Grow(1).MinHeight(0).Children(func() {
			a.explorerFileCanvas(c, pal, tab, compact, isMobile)
		})

		if isMobile && len(tab.Selected) > 0 {
			a.explorerMobileActionBar(c, pal, tab)
		}
		a.explorerStatusBar(c, pal, tab, compact)
	})
}

func (a *App) explorerNavBar(c *ui.Context, pal *palette, tab *ExplorerTab, compact bool) {
	loc := tab.location()
	canBack := tab.HistIdx > 0
	canForward := tab.HistIdx+1 < len(tab.History)
	_, canUp := explorer.ParentDir(loc.Dir)

	btnSz := float32(28)
	barH := float32(42)
	if compact {
		btnSz = 38
		barH = 50
	}

	ui.Row(c).Height(barH).Shrink(0).Padding(0, 10).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
		if expNavIcon(c, "nav-back", chevronLeftIcon, "Back (Alt+Left)", canBack, btnSz, pal) {
			a.GoBack()
		}
		if expNavIcon(c, "nav-fwd", chevronRightIcon, "Forward (Alt+Right)", canForward, btnSz, pal) {
			a.GoForward()
		}
		if expNavIcon(c, "nav-up", upIcon, "Up (Alt+Up)", canUp, btnSz, pal) {
			a.GoUp()
		}
		if expNavIcon(c, "nav-ref", refreshIcon, "Refresh (F5)", true, btnSz, pal) {
			a.RefreshActiveTab()
		}

		// Unified Address / Search Pill
		searchW := float32(204)
		if compact {
			searchW = 104
		}
		ui.Row(c.Key("nav-pill")).Grow(1).MinWidth(0).Height(btnSz + 2).Radius(8).
			Background(pal.card).Border(1, pal.divider).AlignItems(ui.Center).Children(func() {
			addrBox := ui.Row(c.Key("addr-bar")).Grow(1).MinWidth(0).Height(btnSz).Padding(0, 4, 0, 8).Gap(2).AlignItems(ui.Center)
			if tab.AddrEditing {
				addrBox.Children(func() {
					in := ui.TextInputBase(c.Key("addr-input"), &tab.AddrBuf).
						Placeholder("Type a folder path...").Grow(1).MinWidth(0).FontSize(12.5)
					if tab.AddrFocus {
						in.AutoFocus()
						tab.AddrFocus = false
					}
					if in.Submitted() {
						target := strings.TrimSpace(tab.AddrBuf)
						tab.AddrEditing = false
						if target != "" {
							a.OpenExplorerDir(target)
						}
					}
					if iconBtnTiny(c, "addr-cancel", closeIcon, "Cancel editing path", pal) {
						tab.AddrEditing = false
						tab.AddrBuf = loc.Dir
					}
				})
			} else {
				addrBox.Children(func() {
					crumbs := explorer.Breadcrumbs(loc.Dir)
					if compact && len(crumbs) > 0 {
						curSeg := crumbs[len(crumbs)-1]
						ui.Text(c, curSeg.Label).FontSize(12).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
					} else {
						ui.ScrollHorizontal(c.Key("crumb-scroll")).Grow(1).MinWidth(0).Scrollbars(false).Children(func() {
							ui.Row(c).Gap(1).AlignItems(ui.Center).Children(func() {
								for i, seg := range crumbs {
									s := seg
									b := ui.ButtonBase(c.Key(fmt.Sprintf("crumb-%d-%s", i, s.Path))).Height(btnSz - 4).Padding(0, 6).Radius(5).
										Center().TextColor(pal.text).Label("Open " + s.Label)
									if b.Hovered() {
										b.Background(pal.rowHover)
									}
									if dropped := b.DroppedFiles(); len(dropped) > 0 {
										a.defer_(func() { a.RunCopyOrMove(dropped, s.Path, false, nil) })
									}
									a.checkInternalDropTarget(b, s.Path, pal)
									b.Children(func() {
										ui.Text(c, s.Label).FontSize(12).FontWeight(500).SingleLine()
									})
									if b.Clicked() {
										a.defer_(func() { a.OpenExplorerDir(s.Path) })
									}

									chevActive := a.exp.ChevOpen && a.exp.ChevDir == s.Path
									cb := ui.ButtonBase(c.Key(fmt.Sprintf("crumb-chev-%d", i))).Size(18, btnSz-4).Radius(4).Center().
										TextColor(pal.textFaint).Label("Subfolders of " + s.Label)
									if chevActive {
										cb.Background(pal.accent.Alpha(0.14)).TextColor(pal.accent)
									} else if cb.Hovered() {
										cb.Background(pal.rowHover).TextColor(pal.text)
									}
									cb.Children(func() {
										ico := chevronRightIcon
										if chevActive {
											ico = sortDescIcon
										}
										ui.Icon(c, ico).Size(10, 10)
									})
									if cb.Clicked() {
										bnd := cb.Bounds()
										dirPath := s.Path
										a.defer_(func() { a.OpenBreadcrumbChevron(dirPath, bnd.X, bnd.Y+bnd.H+4) })
									}
								}
							})
						})
					}
					if iconBtnTiny(c, "addr-edit-btn", renameIcon, "Edit path (Ctrl+L)", pal) {
						tab.AddrEditing = true
						tab.AddrBuf = loc.Dir
						tab.AddrFocus = true
					}
				})
				if addrBox.Clicked() {
					tab.AddrEditing = true
					tab.AddrBuf = loc.Dir
					tab.AddrFocus = true
				}
			}

			ui.Box(c).Width(1).Height(18).Background(pal.divider).Shrink(0)

			// Integrated Folder Search inside the same pill
			ui.Row(c.Key("exp-search-box")).Width(searchW).Shrink(0).Height(btnSz).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, searchIcon).Size(13, 13).TextColor(pal.textMuted).Shrink(0)
				ph := "Search folder"
				if compact {
					ph = "Search"
				}
				sin := ui.TextInputBase(c.Key("exp-search-in"), &tab.SearchQ).Placeholder(ph).Grow(1).MinWidth(0).FontSize(12)
				if sin.Changed() || sin.Submitted() {
					q := tab.SearchQ
					a.runTabSearch(tab, q)
				}
				if tab.SearchQ != "" {
					if iconBtnTiny(c, "exp-search-clr", closeIcon, "Clear search", pal) {
						tab.SearchQ = ""
						a.runTabSearch(tab, "")
					}
				}
			})
		})
	})
}

func (a *App) explorerCommandBar(c *ui.Context, pal *palette, tab *ExplorerTab, compact bool) {
	paths := a.SelectedPaths(tab)
	hasSel := len(paths) > 0
	oneSel := len(paths) == 1
	isZip := oneSel && strings.ToLower(filepath.Ext(paths[0])) == ".zip"
	canPaste := len(a.exp.ClipPaths) > 0
	isDirSel := oneSel && isDirPath(paths[0])

	barH := float32(40)
	if compact {
		barH = 48
	}

	ui.Row(c).Height(barH).Shrink(0).Padding(0, 10).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
		ui.ScrollHorizontal(c.Key("cmdbar-scroll")).Grow(1).MinWidth(0).Scrollbars(false).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if cmdChipBtn(c, "cmd-new-folder", folderIcon, "New Folder", true, pal, compact) {
					a.OpenNewItemDialog(true)
				}
				if !compact {
					if cmdChipBtn(c, "cmd-new-file", plusIcon, "New File", true, pal, compact) {
						a.OpenNewItemDialog(false)
					}
				}
				ui.Box(c).Width(1).Height(18).Background(pal.divider).Margin(0, 3)

				if expToolbarBtn(c, "cmd-cut", cutIcon, "Cut (Ctrl+X)", hasSel, false, pal) {
					a.CopySelection(true)
				}
				if expToolbarBtn(c, "cmd-copy", copyIcon, "Copy (Ctrl+C)", hasSel, false, pal) {
					a.CopySelection(false)
				}
				if expToolbarBtn(c, "cmd-paste", pasteIcon, "Paste (Ctrl+V)", canPaste, false, pal) {
					a.PasteIntoActiveDir()
				}
				if expToolbarBtn(c, "cmd-rename", renameIcon, "Rename (F2)", oneSel, false, pal) {
					a.StartInlineRename(tab, paths[0])
				}
				if expToolbarBtn(c, "cmd-zip", zipIcon, "Compress to ZIP", hasSel, false, pal) {
					a.CompressSelectionZIP()
				}
				if isZip {
					if cmdChipBtn(c, "cmd-extract", zipIcon, "Extract All", true, pal, compact) {
						a.ExtractSelectedZIP()
					}
				}
				if isDirSel {
					pinned := a.IsPinnedFolder(paths[0])
					lbl := "Pin"
					if pinned {
						lbl = "Unpin"
					}
					if expToolbarBtn(c, "cmd-pin", pinIcon, lbl+" Quick Access", true, pinned, pal) {
						a.TogglePinFolder(paths[0])
					}
				}
				if expToolbarBtn(c, "cmd-del", trashIcon, "Delete (Del)", hasSel, false, pal) {
					a.DeleteSelection(false)
				}
				if expToolbarBtn(c, "cmd-props", infoIcon, "Properties (Alt+Enter)", true, false, pal) {
					a.OpenProperties(paths)
				}

				ui.Box(c).Width(1).Height(18).Background(pal.divider).Margin(0, 3)
				if !compact {
					if cmdChipBtn(c, "cmd-undo", chevronLeftIcon, "Undo", a.exp.Undo.CanUndo(), pal, compact) {
						a.UndoLast()
					}
					if cmdChipBtn(c, "cmd-redo", chevronRightIcon, "Redo", a.exp.Undo.CanRedo(), pal, compact) {
						a.RedoLast()
					}
				}
			})
		})

		ui.Box(c).Width(1).Height(18).Background(pal.divider).Margin(0, 2)
		if expToolbarBtn(c, "cmd-hidden", eyeIcon, "Show Hidden Files", true, a.cfg.ShowHidden, pal) {
			a.ToggleShowHidden()
		}
		if expToolbarBtn(c, "view-details", detailsViewIcon, "Details View", true, tab.View == explorer.ViewDetails, pal) {
			a.SetTabViewMode(explorer.ViewDetails)
		}
		if expToolbarBtn(c, "view-list", listViewIcon, "List View", true, tab.View == explorer.ViewList, pal) {
			a.SetTabViewMode(explorer.ViewList)
		}
		if expToolbarBtn(c, "view-grid", gridViewIcon, "Grid Icons View", true, tab.View == explorer.ViewGrid, pal) {
			a.SetTabViewMode(explorer.ViewGrid)
		}
		if !compact {
			if expToolbarBtn(c, "cmd-preview", sidebarRightIcon, "Preview Pane (Alt+P)", true, a.rightTab == 4 && !a.cfg.RightHidden, pal) {
				a.TogglePreviewPane()
			}
		}
	})
}

func (a *App) explorerFileCanvas(c *ui.Context, pal *palette, tab *ExplorerTab, compact, isMobile bool) {
	loc := tab.location()
	canvas := ui.Column(c.Key("exp-canvas")).Fill()
	if dropped := canvas.DroppedFiles(); len(dropped) > 0 && loc.Dir != "" {
		a.defer_(func() { a.RunCopyOrMove(dropped, loc.Dir, false, nil) })
	}
	if canvas.RightClicked() && len(tab.Entries) == 0 {
		a.openContextMenuAt(c, canvas, "")
	}

	canvas.Children(func() {
		if tab.LoadErr != "" {
			ui.Column(c).Fill().Center().Padding(24).Children(func() {
				ui.Column(c).MaxWidth(440).Padding(20).Gap(10).Radius(10).Background(pal.dangerSoft).Border(1, pal.danger.Alpha(0.35)).Children(func() {
					ui.Text(c, "Cannot open this folder").FontSize(15).FontWeight(600).TextColor(pal.danger)
					ui.Text(c, tab.LoadErr).FontSize(12.5).TextColor(pal.text)
					ui.Row(c).Gap(8).Children(func() {
						if actionButton(c, "exp-err-up", "Go Up", true, pal) {
							a.GoUp()
						}
						if actionButton(c, "exp-err-retry", "Retry", false, pal) {
							a.RefreshActiveTab()
						}
					})
				})
			})
			return
		}
		if tab.Searching {
			ui.Column(c).Fill().Center().Gap(8).Children(func() {
				ui.Textf(c, "Searching for %q...", tab.LastSearch).FontSize(13.5).TextColor(pal.textMuted)
			})
			return
		}
		if len(tab.Entries) == 0 {
			ui.Column(c).Fill().Center().Padding(24).Gap(10).Children(func() {
				if strings.TrimSpace(tab.SearchQ) != "" {
					ui.Textf(c, "No items match %q.", tab.SearchQ).FontSize(13.5).FontWeight(600).TextColor(pal.text)
					if actionButton(c, "exp-empty-clr", "Clear Search", true, pal) {
						tab.SearchQ = ""
						a.runTabSearch(tab, "")
					}
				} else {
					ui.Icon(c, folderIcon).Size(28, 28).TextColor(pal.textFaint)
					ui.Text(c, "This folder is empty.").FontSize(13.5).FontWeight(600).TextColor(pal.text)
					ui.Text(c, "Drop files here or create a new folder to start organizing.").FontSize(12).TextColor(pal.textMuted)
					ui.Row(c).Gap(8).Padding(4, 0, 0, 0).Children(func() {
						if actionButton(c, "empty-new-fld", "New Folder", true, pal) {
							a.OpenNewItemDialog(true)
						}
						if len(a.exp.ClipPaths) > 0 {
							if actionButton(c, "empty-paste", "Paste Here", false, pal) {
								a.PasteIntoActiveDir()
							}
						}
					})
				}
			})
			return
		}

		if tab.View == explorer.ViewDetails {
			a.explorerDetailsHeader(c, pal, tab, compact)
		}

		sc := ui.Scroll(c.Key("exp-scroll")).TrackScroll(&tab.Scroll).Grow(1).Padding(6, 10)
		if sc.RightClicked() {
			a.openContextMenuAt(c, sc, "")
		}
		if len(a.exp.DragPaths) == 0 {
			if _, _, ok := sc.Dragged(); ok {
				if px, py, okp := sc.PointerPosition(); okp {
					if !a.exp.MarqueeActive {
						a.exp.MarqueeActive = true
						a.exp.MarqueeStart = ui.Point{X: px, Y: py}
					}
					a.exp.MarqueeCur = ui.Point{X: px, Y: py}
				}
			} else if _, _, ended := sc.DragEnded(); ended || (!sc.Pressed() && a.exp.MarqueeActive) {
				a.exp.MarqueeActive = false
			}
		}

		var marqueeRect ui.Rect
		if a.exp.MarqueeActive {
			sb := sc.Bounds()
			x0 := min(a.exp.MarqueeStart.X, a.exp.MarqueeCur.X)
			x1 := max(a.exp.MarqueeStart.X, a.exp.MarqueeCur.X)
			y0 := min(a.exp.MarqueeStart.Y, a.exp.MarqueeCur.Y)
			y1 := max(a.exp.MarqueeStart.Y, a.exp.MarqueeCur.Y)
			marqueeRect = ui.Rect{
				X: sb.X + x0,
				Y: sb.Y + y0,
				W: x1 - x0,
				H: y1 - y0,
			}
		}

		a.exp.DragSeenFrame = false
		sc.Children(func() {
			switch tab.View {
			case explorer.ViewList:
				a.explorerListView(c, pal, tab, compact, isMobile)
			case explorer.ViewGrid:
				a.explorerGridView(c, pal, tab, compact, isMobile)
			default:
				a.explorerDetailsRows(c, pal, tab, compact, isMobile)
			}

			// Blank tail click clears selection or opens empty-canvas context menu.
			blank := ui.Box(c.Key("exp-blank-tail")).Height(48).Grow(1)
			if blank.Clicked() {
				a.ClearSelection(tab)
			}
			if blank.RightClicked() {
				a.ClearSelection(tab)
				a.openContextMenuAt(c, blank, "")
			}
		})
		if !a.exp.DragSeenFrame && len(a.exp.DragPaths) > 0 {
			a.exp.DragPaths = nil
			a.exp.DragHoverDir = ""
		}

		if a.exp.MarqueeActive && marqueeRect.W > 3 && marqueeRect.H > 3 {
			for _, ent := range tab.Entries {
				var el ui.Element
				switch tab.View {
				case explorer.ViewList:
					el = ui.Row(c.Key("lrow-" + ent.Path))
				case explorer.ViewGrid:
					el = ui.Column(c.Key("grow-" + ent.Path))
				default:
					el = ui.Row(c.Key("erow-" + ent.Path))
				}
				if rectsOverlap(el.Bounds(), marqueeRect) {
					if tab.Selected == nil {
						tab.Selected = make(map[string]bool)
					}
					tab.Selected[ent.Path] = true
				}
			}
			x0 := min(a.exp.MarqueeStart.X, a.exp.MarqueeCur.X)
			y0 := min(a.exp.MarqueeStart.Y, a.exp.MarqueeCur.Y)
			ui.Box(c.Key("exp-marquee-box")).Absolute().Left(x0).Top(y0).
				Width(marqueeRect.W).Height(marqueeRect.H).
				Background(pal.accent.Alpha(0.12)).Border(1, pal.accent).PassThrough()
		}
	})
}

func (a *App) explorerDetailsHeader(c *ui.Context, pal *palette, tab *ExplorerTab, compact bool) {
	ui.Row(c).Height(32).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).
		Background(pal.controlHover).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
		a.sortHeaderBtn(c, pal, tab, "Name", explorer.SortName, true, tab.ColWidths[0])
		if !compact {
			a.colDividerDrag(c, pal, tab, 0)
			a.sortHeaderBtn(c, pal, tab, "Date modified", explorer.SortDate, false, tab.ColWidths[1])
			a.colDividerDrag(c, pal, tab, 1)
			a.sortHeaderBtn(c, pal, tab, "Type", explorer.SortType, false, tab.ColWidths[2])
			a.colDividerDrag(c, pal, tab, 2)
		}
		a.sortHeaderBtn(c, pal, tab, "Size", explorer.SortSize, false, tab.ColWidths[3])
	})
}

func (a *App) colDividerDrag(c *ui.Context, pal *palette, tab *ExplorerTab, colIdx int) {
	h := ui.Box(c.Key(fmt.Sprintf("col-div-%d", colIdx))).Width(6).Height(20).Cursor(ui.CursorResizeColumn).Center()
	h.Children(func() { ui.Box(c).Width(1).Height(14).Background(pal.divider) })
	if dx, _, ok := h.Dragged(); ok {
		w := tab.ColWidths[colIdx] + dx
		tab.ColWidths[colIdx] = min(max(w, 80), 620)
	}
}

func (a *App) sortHeaderBtn(c *ui.Context, pal *palette, tab *ExplorerTab, label string, field explorer.SortField, grow bool, width float32) {
	b := ui.ButtonBase(c.Key("hdr-" + string(field))).Height(26).Padding(0, 6).Radius(5).AlignItems(ui.Center).Gap(4).Label("Sort by " + label)
	if grow {
		b.Grow(1).MinWidth(120)
	} else {
		b.Width(width).Shrink(0)
	}
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(600).TextColor(pal.textMuted).SingleLine()
		if tab.SortBy == field {
			ico := sortAscIcon
			if !tab.SortAsc {
				ico = sortDescIcon
			}
			ui.Icon(c, ico).Size(11, 11).TextColor(pal.accent)
		}
	})
	if b.Clicked() {
		a.ToggleTabSort(field)
	}
}

func (a *App) explorerDetailsRows(c *ui.Context, pal *palette, tab *ExplorerTab, compact, isMobile bool) {
	rowH := float32(30)
	if isMobile {
		rowH = 46
	}
	cutSet := a.cutSetMap()
	for i, ent := range tab.Entries {
		e := ent
		sel := tab.Selected[e.Path]
		row := ui.Row(c.Key("erow-"+e.Path)).Height(rowH).Padding(0, 8).Gap(8).AlignItems(ui.Center).Radius(6).Margin(0, 0, 2, 0)
		if sel {
			row.Background(pal.accent.Alpha(0.14))
		} else if row.Hovered() {
			row.Background(pal.rowHover)
		}
		if cutSet[e.Path] {
			row.Opacity(0.55)
		}
		if e.IsDir {
			if dropped := row.DroppedFiles(); len(dropped) > 0 {
				dst := e.Path
				a.defer_(func() { a.RunCopyOrMove(dropped, dst, false, nil) })
			}
		}

		row.Children(func() {
			if isMobile && (a.exp.MultiSelectMobile || len(tab.Selected) > 0) {
				cb := ui.ButtonBase(c.Key(fmt.Sprintf("mchk-%d", i))).Size(36, 36).Center().Label("Select " + e.Name)
				cb.Children(func() {
					box := ui.Box(c).Size(18, 18).Radius(4).Center()
					if sel {
						box.Background(pal.accent)
						box.Children(func() { ui.Icon(c, checkIcon).Size(12, 12).TextColor(onAccent(pal)) })
					} else {
						box.Border(1.5, pal.textMuted)
					}
				})
				if cb.Clicked() {
					a.SelectEntry(tab, e.Path, true, false)
				}
			}

			ico, col := entryIconAndColor(e, pal)
			ui.Icon(c, ico).Size(16, 16).TextColor(col).Shrink(0)

			ui.Box(c).Grow(1).MinWidth(80).Children(func() {
				if tab.RenPath == e.Path {
					a.inlineRenameInput(c, pal, tab)
				} else {
					fw := 400
					if e.IsDir {
						fw = 500
					}
					ui.Text(c, e.Name).FontSize(12.5).FontWeight(fw).TextColor(pal.text).SingleLine().Ellipsis("...")
				}
			})

			if !compact {
				modStr := "-"
				if !e.ModTime.IsZero() {
					modStr = e.ModTime.Format("2006-01-02 15:04")
				}
				ui.Text(c, modStr).Width(tab.ColWidths[1]).Shrink(0).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
				ui.Text(c, e.TypeLabel).Width(tab.ColWidths[2]).Shrink(0).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("...")
			}
			szStr := "-"
			if !e.IsDir {
				szStr = explorer.FormatSize(e.Size)
			}
			ui.Text(c, szStr).Width(tab.ColWidths[3]).Shrink(0).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
		})

		a.wireEntryInteraction(c, tab, e, row, isMobile)
	}
}

func (a *App) explorerListView(c *ui.Context, pal *palette, tab *ExplorerTab, compact, isMobile bool) {
	itemW := float32(230)
	itemH := float32(36)
	if isMobile {
		itemW = 170
		itemH = 46
	}
	cutSet := a.cutSetMap()
	ui.Row(c).Wrap().Gap(6).Children(func() {
		for _, ent := range tab.Entries {
			e := ent
			sel := tab.Selected[e.Path]
			cell := ui.Row(c.Key("lrow-"+e.Path)).Width(itemW).Height(itemH).Padding(0, 10).Gap(8).AlignItems(ui.Center).Radius(8)
			if sel {
				cell.Background(pal.accent.Alpha(0.14))
			} else if cell.Hovered() {
				cell.Background(pal.rowHover)
			}
			if cutSet[e.Path] {
				cell.Opacity(0.55)
			}
			cell.Children(func() {
				ico, col := entryIconAndColor(e, pal)
				ui.Icon(c, ico).Size(16, 16).TextColor(col).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					if tab.RenPath == e.Path {
						a.inlineRenameInput(c, pal, tab)
					} else {
						ui.Text(c, e.Name).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("...")
						if !e.IsDir {
							ui.Text(c, explorer.FormatSize(e.Size)).FontSize(10.5).TextColor(pal.textMuted).SingleLine()
						}
					}
				})
			})
			a.wireEntryInteraction(c, tab, e, cell, isMobile)
		}
	})
}

func (a *App) explorerGridView(c *ui.Context, pal *palette, tab *ExplorerTab, compact, isMobile bool) {
	cardW := float32(128)
	if isMobile {
		cardW = 108
	}
	cutSet := a.cutSetMap()
	ui.Row(c).Wrap().Gap(10).Children(func() {
		for _, ent := range tab.Entries {
			e := ent
			sel := tab.Selected[e.Path]
			card := ui.Column(c.Key("grow-"+e.Path)).Width(cardW).Padding(10).Gap(6).Radius(10).AlignItems(ui.Center)
			if sel {
				card.Background(pal.accent.Alpha(0.14))
			} else if card.Hovered() {
				card.Background(pal.rowHover)
			}
			if cutSet[e.Path] {
				card.Opacity(0.55)
			}
			if e.IsDir {
				if dropped := card.DroppedFiles(); len(dropped) > 0 {
					dst := e.Path
					a.defer_(func() { a.RunCopyOrMove(dropped, dst, false, nil) })
				}
			}

			card.Children(func() {
				thumbBox := ui.Box(c).Size(76, 60).Radius(6).Center().Background(pal.controlHover).Clip()
				thumbBox.Children(func() {
					var bmp *ui.Bitmap
					if e.IsImage || e.MediaType == model.MediaPDF || e.MediaType == model.MediaEPUB {
						bmp = a.thumbBitmapFor(e.Path, 128)
					}
					if bmp != nil {
						ui.Image(c, bmp).Fill().Fit(ui.Contain)
					} else {
						ico, col := entryIconAndColor(e, pal)
						ui.Icon(c, ico).Size(28, 28).TextColor(col)
					}
				})
				if tab.RenPath == e.Path {
					a.inlineRenameInput(c, pal, tab)
				} else {
					ui.Text(c, e.Name).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("...")
					ui.Text(c, e.TypeLabel).FontSize(10).TextColor(pal.textMuted).SingleLine().Ellipsis("...")
				}
			})
			a.wireEntryInteraction(c, tab, e, card, isMobile)
		}
	})
}

func (a *App) inlineRenameInput(c *ui.Context, pal *palette, tab *ExplorerTab) {
	in := ui.TextInputBase(c.Key("ren-in-"+tab.RenPath), &tab.RenBuf).
		Grow(1).MinWidth(80).Height(24).Padding(0, 6).FontSize(12).Radius(4).
		Background(pal.card).Border(1, pal.accent)
	if tab.RenJustStarted {
		in.AutoFocus()
		stem, _ := explorer.SplitStemExt(tab.RenBuf, isDirPath(tab.RenPath))
		in.SetTextSelection(0, len([]rune(stem)))
		tab.RenJustStarted = false
	}
	if in.Submitted() {
		a.CommitInlineRename(tab)
	}
}

func (a *App) checkInternalDropTarget(el ui.Element, dstDir string, pal *palette) {
	if a.exp == nil || len(a.exp.DragPaths) == 0 || dstDir == "" {
		return
	}
	if el.Hovered() && !slices.Contains(a.exp.DragPaths, dstDir) {
		el.Background(pal.accent.Alpha(0.16))
		a.exp.DragHoverDir = dstDir
	}
}

func rectsOverlap(a, b ui.Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < b.X+b.W && a.X+a.W > b.X &&
		a.Y < b.Y+b.H && a.Y+a.H > b.Y
}

func (a *App) wireEntryInteraction(c *ui.Context, tab *ExplorerTab, e explorer.Entry, el ui.Element, isMobile bool) {
	if e.IsDir {
		a.checkInternalDropTarget(el, e.Path, activeLook(c).pal)
	}
	if !isMobile {
		if dx, dy, dragging := el.Dragged(); dragging {
			a.exp.DragSeenFrame = true
			if len(a.exp.DragPaths) == 0 && (dx != 0 || dy != 0) {
				if !tab.Selected[e.Path] {
					a.SelectEntry(tab, e.Path, false, false)
				}
				a.exp.DragPaths = a.SelectedPaths(tab)
			}
			a.exp.DragHoverDir = ""
		} else if _, _, ended := el.DragEnded(); ended && len(a.exp.DragPaths) > 0 {
			a.exp.DragSeenFrame = true
			srcs := append([]string(nil), a.exp.DragPaths...)
			dst := a.exp.DragHoverDir
			a.exp.DragPaths = nil
			a.exp.DragHoverDir = ""
			if dst != "" {
				a.defer_(func() { a.RunCopyOrMove(srcs, dst, true, nil) })
			}
		}
	}
	if el.DoubleClicked() {
		ent := e
		a.defer_(func() { a.OpenEntry(ent) })
		return
	}
	if el.RightClicked() {
		if !tab.Selected[e.Path] {
			a.SelectEntry(tab, e.Path, false, false)
		}
		a.openContextMenuAt(c, el, e.Path)
		return
	}
	if isMobile && el.LongPressed() {
		a.exp.MultiSelectMobile = true
		a.SelectEntry(tab, e.Path, true, false)
		return
	}
	if el.Clicked() {
		mods := c.Modifiers()
		ctrl := mods&ui.Cmd != 0 || mods&ui.Ctrl != 0
		shift := mods&ui.Shift != 0
		if isMobile && !ctrl && !shift && !a.exp.MultiSelectMobile && len(tab.Selected) == 0 {
			// Single tap opens on touch devices when not in multi-select mode; selection happens on checkbox/long-press.
			ent := e
			a.defer_(func() { a.OpenEntry(ent) })
			return
		}
		a.SelectEntry(tab, e.Path, ctrl || a.exp.MultiSelectMobile, shift)
	}
}

func (a *App) cutSetMap() map[string]bool {
	m := make(map[string]bool)
	if a.exp != nil && a.exp.ClipCut {
		for _, p := range a.exp.ClipPaths {
			m[p] = true
		}
	}
	return m
}

func (a *App) explorerMobileActionBar(c *ui.Context, pal *palette, tab *ExplorerTab) {
	paths := a.SelectedPaths(tab)
	ui.Row(c).Height(52).Shrink(0).Padding(0, 8).Gap(4).AlignItems(ui.Center).
		Background(pal.control).BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
		if mobBarBtn(c, "mob-act-copy", copyIcon, "Copy", pal) {
			a.CopySelection(false)
		}
		if mobBarBtn(c, "mob-act-cut", cutIcon, "Move", pal) {
			a.CopySelection(true)
		}
		if len(paths) == 1 {
			if mobBarBtn(c, "mob-act-ren", renameIcon, "Rename", pal) {
				a.StartInlineRename(tab, paths[0])
			}
		}
		if mobBarBtn(c, "mob-act-del", trashIcon, "Trash", pal) {
			a.DeleteSelection(false)
		}
		if mobBarBtn(c, "mob-act-clr", closeIcon, "Clear", pal) {
			a.exp.MultiSelectMobile = false
			a.ClearSelection(tab)
		}
	})
}

func (a *App) explorerStatusBar(c *ui.Context, pal *palette, tab *ExplorerTab, compact bool) {
	total, selCount, selBytes := a.SelectionSummary(tab)
	ui.Row(c).Height(30).Shrink(0).Padding(0, 12).Gap(10).AlignItems(ui.Center).
		Background(pal.sidebar).BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
		ui.Textf(c, "%d items", total).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
		if selCount > 0 {
			if selBytes > 0 {
				ui.Textf(c, "|  %d selected (%s)", selCount, explorer.FormatSize(selBytes)).FontSize(11.5).TextColor(pal.text).FontFeatures("tnum")
			} else {
				ui.Textf(c, "|  %d selected", selCount).FontSize(11.5).TextColor(pal.text).FontFeatures("tnum")
			}
		}
		if a.exp.ClipCut && len(a.exp.ClipPaths) > 0 {
			ui.Textf(c, "|  Cut: %d", len(a.exp.ClipPaths)).FontSize(11).TextColor(pal.attention)
		}
		ui.Spacer(c)
		if !compact {
			ui.Text(c, string(tab.View)).FontSize(11).TextColor(pal.textFaint)
		}
		ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
			if statusZoomBtn(c, "st-zout", "-", "Zoom Out (Ctrl+-)", pal) {
				a.stepUIZoom(-0.10)
			}
			pct := int(a.effectiveUIZoom()*100 + 0.5)
			if statusZoomBtn(c, "st-zrst", fmt.Sprintf("%d%%", pct), "Reset UI Zoom (Ctrl+0)", pal) {
				a.setUIZoom(1.0)
			}
			if statusZoomBtn(c, "st-zin", "+", "Zoom In (Ctrl+=)", pal) {
				a.stepUIZoom(0.10)
			}
		})
	})
}

func statusZoomBtn(c *ui.Context, key, label, tooltip string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(22).MinWidth(22).Padding(0, 5).Radius(4).Center().
		TextColor(pal.textMuted).Label(tooltip).Tooltip(tooltip)
	if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(500).FontFeatures("tnum").SingleLine()
	})
	return b.Clicked()
}

func (a *App) inspectorPreview(c *ui.Context, pal *palette) {
	if a.exp == nil || a.exp.PreviewEntry == nil {
		ui.Column(c).Padding(12).Gap(8).Children(func() {
			ui.Text(c, "Select a file or folder to inspect its preview, metadata, or cover art.").
				FontSize(12).TextColor(pal.textMuted)
		})
		return
	}
	ent := *a.exp.PreviewEntry
	ui.Column(c).Gap(10).Padding(6, 2).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ico, col := entryIconAndColor(ent, pal)
			ui.Icon(c, ico).Size(20, 20).TextColor(col).Shrink(0)
			ui.Text(c, ent.Name).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
		})

		var bmp *ui.Bitmap
		if a.exp.PreviewBmp != nil {
			bmp = a.exp.PreviewBmp
		} else if ent.IsImage || ent.MediaType == model.MediaEPUB {
			bmp = a.thumbBitmapFor(ent.Path, 240)
		}
		if bmp != nil {
			ui.Box(c).MaxWidth(240).MaxHeight(200).Radius(8).Background(pal.controlHover).
				Border(1, pal.divider).Center().Clip().Children(func() {
				ui.Image(c, bmp).Fill().Fit(ui.Contain)
			})
		}

		if a.exp.PreviewLoading {
			ui.Text(c, "Loading preview...").FontSize(12).TextColor(pal.textMuted)
		} else if a.exp.PreviewErr != "" {
			ui.Text(c, "Preview unavailable: "+a.exp.PreviewErr).FontSize(11.5).TextColor(pal.danger)
		}

		if len(a.exp.PreviewMeta) > 0 {
			ui.Column(c).Gap(4).Padding(8).Radius(8).Background(pal.controlHover).Children(func() {
				for _, m := range a.exp.PreviewMeta {
					ui.Text(c, m).FontSize(11.5).TextColor(pal.text)
				}
			})
		}
		if a.exp.PreviewText != "" {
			ui.Column(c).Padding(10).Radius(8).Background(pal.controlHover).Border(1, pal.divider).Children(func() {
				ui.Text(c, a.exp.PreviewText).FontSize(11.5).TextColor(pal.text)
			})
		}

		ui.Row(c).Gap(6).Wrap().Children(func() {
			lbl := "Open"
			if ent.MediaType != model.MediaUnknown {
				lbl = "Open in WannaWave"
			}
			if actionButton(c, "prev-open", lbl, true, pal) {
				a.OpenEntry(ent)
			}
			if ent.IsDir {
				if actionButton(c, "prev-tab", "Open Tab", false, pal) {
					a.NewTab(ent.Path)
				}
			}
		})
	})
}

func (a *App) explorerOverlays(c *ui.Context, pal *palette) {
	if a.exp == nil {
		return
	}
	a.explorerProgressBanner(c, pal)
	a.explorerContextMenu(c, pal)
	a.explorerNewItemModal(c, pal)
	a.explorerConflictModal(c, pal)
	a.explorerConfirmDeleteModal(c, pal)
	a.explorerPropertiesModal(c, pal)
}

func (a *App) explorerProgressBanner(c *ui.Context, pal *palette) {
	if !a.exp.BatchActive {
		return
	}
	p := a.exp.BatchProgress
	box := ui.Row(c.Key("batch-bar")).Absolute().Right(16).Bottom(16).Width(320).Padding(12).Gap(10).
		Radius(10).Background(pal.popover).AlignItems(ui.Center)
	floating(box, pal)
	box.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Textf(c, "%s (%d / %d)", p.Op, p.Done, p.Total).FontSize(12.5).FontWeight(600).TextColor(pal.text)
			if p.Current != "" {
				ui.Text(c, p.Current).FontSize(11).TextColor(pal.textMuted).SingleLine().Ellipsis("...")
			}
		})
		if actionButton(c, "batch-cancel", "Cancel", false, pal) {
			if a.exp.BatchCancel != nil {
				a.exp.BatchCancel()
			}
		}
	})
}

func (a *App) openContextMenuAt(c *ui.Context, el ui.Element, target string) {
	a.exp.CtxTarget = target
	a.exp.CtxOpen = true
	if lx, ly, ok := el.PointerPosition(); ok {
		b := el.Bounds()
		a.exp.CtxX = b.X + lx
		a.exp.CtxY = b.Y + ly
		return
	}
	if rx, ry, ok := c.Root().PointerPosition(); ok {
		a.exp.CtxX = rx
		a.exp.CtxY = ry
		return
	}
	if b := el.Bounds(); b.W > 0 && b.H > 0 {
		a.exp.CtxX = b.X + min(float32(48), b.W*0.5)
		a.exp.CtxY = b.Y + b.H*0.5
	}
}

func (a *App) explorerContextMenu(c *ui.Context, pal *palette) {
	if !a.exp.CtxOpen {
		return
	}
	bg := ui.Box(c.Key("ctx-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.Transparent)
	if bg.Clicked() || bg.RightClicked() {
		a.exp.CtxOpen = false
	}
	winW, winH := c.Size()
	const menuW = float32(244)
	estH := float32(340)
	if a.exp.CtxTarget == "" {
		estH = 210
	} else if !isDirPath(a.exp.CtxTarget) && strings.ToLower(filepath.Ext(a.exp.CtxTarget)) != ".zip" {
		estH = 290
	}
	mx := a.exp.CtxX
	my := a.exp.CtxY
	if winW > 0 {
		if mx+menuW > winW-8 {
			mx = max(mx-menuW, 8)
		}
		mx = min(max(mx, 8), max(winW-menuW-8, 8))
	}
	if winH > 0 {
		if my+estH > winH-8 {
			my = max(my-estH, 8)
		}
		my = min(max(my, 8), max(winH-estH-8, 8))
	}
	bg.Children(func() {
		menu := ui.Column(c.Key("ctx-menu")).Absolute().Left(mx).Top(my).Width(menuW).Padding(6).Gap(2).Radius(10).Background(pal.popover)
		floating(menu, pal)
		tab := a.expTab()
		target := a.exp.CtxTarget
		menu.Children(func() {
			if target != "" {
				isDir := isDirPath(target)
				if ctxMenuItem(c, "ctx-open", "Open", "Enter", pal) {
					a.exp.CtxOpen = false
					if tab != nil {
						for _, e := range tab.Entries {
							if e.Path == target {
								ent := e
								a.defer_(func() { a.OpenEntry(ent) })
								break
							}
						}
					}
				}
				if isDir {
					if ctxMenuItem(c, "ctx-newtab", "Open in New Tab", "", pal) {
						a.exp.CtxOpen = false
						a.NewTab(target)
					}
					pinLbl := "Pin to Quick Access"
					if a.IsPinnedFolder(target) {
						pinLbl = "Unpin from Quick Access"
					}
					if ctxMenuItem(c, "ctx-pin", pinLbl, "", pal) {
						a.exp.CtxOpen = false
						a.TogglePinFolder(target)
					}
				}
				if strings.ToLower(filepath.Ext(target)) == ".zip" {
					if ctxMenuItem(c, "ctx-extract", "Extract All...", "", pal) {
						a.exp.CtxOpen = false
						a.ExtractSelectedZIP()
					}
				}
				ui.Box(c).Height(1).Background(pal.divider).Margin(4, 0)
				if ctxMenuItem(c, "ctx-cut", "Cut", "Ctrl+X", pal) {
					a.exp.CtxOpen = false
					a.CopySelection(true)
				}
				if ctxMenuItem(c, "ctx-copy", "Copy", "Ctrl+C", pal) {
					a.exp.CtxOpen = false
					a.CopySelection(false)
				}
				if ctxMenuItem(c, "ctx-copypath", "Copy as Path", "Ctrl+Shift+C", pal) {
					a.exp.CtxOpen = false
					a.CopyAsPath()
				}
				if ctxMenuItem(c, "ctx-zip", "Compress to ZIP", "", pal) {
					a.exp.CtxOpen = false
					a.CompressSelectionZIP()
				}
				if ctxMenuItem(c, "ctx-ren", "Rename", "F2", pal) {
					a.exp.CtxOpen = false
					a.StartInlineRename(tab, target)
				}
				ui.Box(c).Height(1).Background(pal.divider).Margin(4, 0)
				if ctxMenuItem(c, "ctx-trash", "Move to Trash", "Del", pal) {
					a.exp.CtxOpen = false
					a.DeleteSelection(false)
				}
				if ctxMenuItem(c, "ctx-perm", "Delete Permanently", "Shift+Del", pal) {
					a.exp.CtxOpen = false
					a.DeleteSelection(true)
				}
				if ctxMenuItem(c, "ctx-props", "Properties", "Alt+Enter", pal) {
					a.exp.CtxOpen = false
					a.OpenProperties(a.SelectedPaths(tab))
				}
			} else {
				if ctxMenuItem(c, "ctx-nf", "New Folder", "Ctrl+Shift+N", pal) {
					a.exp.CtxOpen = false
					a.OpenNewItemDialog(true)
				}
				if ctxMenuItem(c, "ctx-nfile", "New File", "", pal) {
					a.exp.CtxOpen = false
					a.OpenNewItemDialog(false)
				}
				if len(a.exp.ClipPaths) > 0 {
					if ctxMenuItem(c, "ctx-paste", "Paste", "Ctrl+V", pal) {
						a.exp.CtxOpen = false
						a.PasteIntoActiveDir()
					}
				}
				ui.Box(c).Height(1).Background(pal.divider).Margin(4, 0)
				if ctxMenuItem(c, "ctx-selall", "Select All", "Ctrl+A", pal) {
					a.exp.CtxOpen = false
					a.SelectAll(tab)
				}
				if ctxMenuItem(c, "ctx-ref", "Refresh", "F5", pal) {
					a.exp.CtxOpen = false
					a.RefreshActiveTab()
				}
				if ctxMenuItem(c, "ctx-bprops", "Folder Properties", "Alt+Enter", pal) {
					a.exp.CtxOpen = false
					a.OpenProperties(nil)
				}
			}
		})
	})
}

func (a *App) explorerNewItemModal(c *ui.Context, pal *palette) {
	if !a.exp.NewItemOpen {
		return
	}
	bg := ui.Box(c.Key("new-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(pal.overlay).Center().Padding(20)
	if bg.Clicked() {
		a.exp.NewItemOpen = false
	}
	bg.Children(func() {
		panel := ui.Column(c.Key("new-panel")).Width(420).Padding(18).Gap(12).Radius(12).Background(pal.popover)
		floating(panel, pal)
		panel.Children(func() {
			title := "Create New File"
			if a.exp.NewItemDir {
				title = "Create New Folder"
			}
			ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(pal.text)
			in := ui.TextInputBase(c.Key("new-item-input"), &a.exp.NewItemBuf).
				Height(36).Padding(0, 10).Radius(8).FontSize(13).
				Background(pal.controlHover).Border(1, pal.divider).AutoFocus()
			if in.Submitted() {
				a.SubmitNewItem()
			}
			if a.exp.NewItemErr != "" {
				ui.Text(c, a.exp.NewItemErr).FontSize(12).TextColor(pal.danger)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if actionButton(c, "new-cancel", "Cancel", false, pal) {
					a.exp.NewItemOpen = false
				}
				if actionButton(c, "new-create", "Create", true, pal) {
					a.SubmitNewItem()
				}
			})
		})
	})
}

func (a *App) explorerConflictModal(c *ui.Context, pal *palette) {
	if !a.exp.ConflictOpen {
		return
	}
	bg := ui.Box(c.Key("conf-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(pal.overlay).Center().Padding(20)
	bg.Children(func() {
		panel := ui.Column(c.Key("conf-panel")).Width(460).Padding(18).Gap(12).Radius(12).Background(pal.popover)
		floating(panel, pal)
		panel.Children(func() {
			ui.Text(c, "Replace or Skip Files").FontSize(14.5).FontWeight(600).TextColor(pal.text)
			ui.Textf(c, "The destination already contains an item named %q.", filepath.Base(a.exp.Conflict.DstPath)).
				FontSize(12.5).TextColor(pal.textMuted)
			if a.exp.Conflict.Remaining > 0 {
				ui.Checkbox(c, &a.exp.ConflictApplyAll, fmt.Sprintf("Apply to next %d conflict(s)", a.exp.Conflict.Remaining))
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if actionButton(c, "conf-replace", "Replace", true, pal) {
					a.ReplyConflict(explorer.ConflictReplace, false)
				}
				if actionButton(c, "conf-skip", "Skip", false, pal) {
					a.ReplyConflict(explorer.ConflictSkip, false)
				}
				if actionButton(c, "conf-keep", "Keep Both", false, pal) {
					a.ReplyConflict(explorer.ConflictKeepBoth, false)
				}
				if actionButton(c, "conf-cancel", "Cancel", false, pal) {
					a.ReplyConflict(explorer.ConflictAsk, true)
				}
			})
		})
	})
}

func (a *App) explorerConfirmDeleteModal(c *ui.Context, pal *palette) {
	if !a.exp.ConfirmDelOpen {
		return
	}
	bg := ui.Box(c.Key("del-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(pal.overlay).Center().Padding(20)
	if bg.Clicked() {
		a.exp.ConfirmDelOpen = false
	}
	bg.Children(func() {
		panel := ui.Column(c.Key("del-panel")).Width(420).Padding(18).Gap(12).Radius(12).Background(pal.popover)
		floating(panel, pal)
		panel.Children(func() {
			ui.Text(c, "Confirm Permanent Delete").FontSize(14.5).FontWeight(600).TextColor(pal.danger)
			ui.Textf(c, "Permanently delete %d selected item(s)? This cannot be undone.", len(a.exp.ConfirmDelPaths)).
				FontSize(12.5).TextColor(pal.text)
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if actionButton(c, "del-cancel", "Cancel", false, pal) {
					a.exp.ConfirmDelOpen = false
				}
				if actionButton(c, "del-confirm", "Delete Permanently", true, pal) {
					a.ConfirmPermanentDelete()
				}
			})
		})
	})
}

func (a *App) explorerPropertiesModal(c *ui.Context, pal *palette) {
	if !a.exp.PropsOpen {
		return
	}
	bg := ui.Box(c.Key("prop-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(pal.overlay).Center().Padding(20)
	if bg.Clicked() {
		a.exp.PropsOpen = false
	}
	bg.Children(func() {
		panel := ui.Column(c.Key("prop-panel")).Width(430).Padding(18).Gap(10).Radius(12).Background(pal.popover)
		floating(panel, pal)
		panel.Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Properties").FontSize(14.5).FontWeight(600).TextColor(pal.text)
				ui.Spacer(c)
				iconButton(c, "prop-x", closeIcon, "Close", pal, false, func() { a.exp.PropsOpen = false })
			})
			switch {
			case a.exp.PropsLoading:
				ui.Text(c, "Calculating folder size and item counts...").FontSize(12.5).TextColor(pal.textMuted)
			case a.exp.PropsErr != "":
				ui.Text(c, a.exp.PropsErr).FontSize(12.5).TextColor(pal.danger)
			default:
				p := a.exp.PropsData
				propRow(c, "Name", p.Name, pal)
				propRow(c, "Type", p.TypeLabel, pal)
				propRow(c, "Location", p.ParentDir, pal)
				propRow(c, "Size", fmt.Sprintf("%s (%d bytes)", explorer.FormatSize(p.Size), p.Size), pal)
				propRow(c, "Contains", fmt.Sprintf("%d Files, %d Folders", p.Files, p.Folders), pal)
				if !p.ModTime.IsZero() {
					propRow(c, "Modified", p.ModTime.Format("2006-01-02 15:04:05"), pal)
				}
				attr := "Read/Write"
				if p.ReadOnly {
					attr = "Read-only"
				}
				if p.Hidden {
					attr += ", Hidden"
				}
				propRow(c, "Attributes", attr, pal)
			}
			ui.Row(c).Padding(4, 0, 0, 0).Children(func() {
				ui.Spacer(c)
				if actionButton(c, "prop-ok", "Close", true, pal) {
					a.exp.PropsOpen = false
				}
			})
		})
	})
}

func propRow(c *ui.Context, key, val string, pal *palette) {
	ui.Row(c).Gap(10).Padding(3, 0).Children(func() {
		ui.Text(c, key).Width(84).Shrink(0).FontSize(12).FontWeight(600).TextColor(pal.textMuted)
		ui.Text(c, val).Grow(1).MinWidth(0).FontSize(12).TextColor(pal.text)
	})
}

func ctxMenuItem(c *ui.Context, key, label, shortcut string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(32).Padding(0, 10).Radius(6).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(pal.text).Grow(1)
		if shortcut != "" {
			ui.Text(c, shortcut).FontSize(11).TextColor(pal.textFaint)
		}
	})
	return b.Clicked()
}

func expNavIcon(c *ui.Context, key string, svg *ui.SVG, label string, enabled bool, size float32, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Size(size, size).Radius(7).Center().Label(label).Tooltip(label)
	if !enabled {
		b.TextColor(pal.textFaint).Opacity(0.45)
		b.Children(func() { ui.Icon(c, svg).Size(15, 15) })
		return false
	}
	b.TextColor(pal.textMuted)
	if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() { ui.Icon(c, svg).Size(15, 15) })
	return b.Clicked()
}

func expToolbarBtn(c *ui.Context, key string, svg *ui.SVG, label string, enabled, active bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Size(32, 30).Radius(6).Center().Label(label).Tooltip(label)
	if !enabled {
		b.TextColor(pal.textFaint).Opacity(0.42)
		b.Children(func() { ui.Icon(c, svg).Size(15, 15) })
		return false
	}
	if active {
		b.Background(pal.accent.Alpha(0.14)).TextColor(pal.accent)
	} else if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	} else {
		b.TextColor(pal.textMuted)
	}
	b.Children(func() { ui.Icon(c, svg).Size(15, 15) })
	return b.Clicked()
}

func cmdChipBtn(c *ui.Context, key string, svg *ui.SVG, label string, enabled bool, pal *palette, compact bool) bool {
	h := float32(28)
	if compact {
		h = 36
	}
	b := ui.ButtonBase(c.Key(key)).Height(h).Padding(0, 9).Gap(5).Radius(7).AlignItems(ui.Center).Label(label)
	if !enabled {
		b.TextColor(pal.textFaint).Opacity(0.42)
		b.Children(func() {
			ui.Icon(c, svg).Size(13, 13)
			ui.Text(c, label).FontSize(12).SingleLine()
		})
		return false
	}
	b.TextColor(pal.text)
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Icon(c, svg).Size(13, 13).TextColor(pal.textMuted)
		ui.Text(c, label).FontSize(12).FontWeight(500).SingleLine()
	})
	return b.Clicked()
}

func iconBtnTiny(c *ui.Context, key string, svg *ui.SVG, label string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(5).Center().TextColor(pal.textMuted).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() { ui.Icon(c, svg).Size(12, 12) })
	return b.Clicked()
}

func mobBarBtn(c *ui.Context, key string, svg *ui.SVG, label string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Grow(1).Height(44).Gap(3).Radius(8).Center().Label(label)
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Column(c).Center().Gap(2).Children(func() {
			ui.Icon(c, svg).Size(16, 16).TextColor(pal.text)
			ui.Text(c, label).FontSize(10.5).TextColor(pal.textMuted).SingleLine()
		})
	})
	return b.Clicked()
}
