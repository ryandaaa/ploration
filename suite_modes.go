package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"ploration/internal/model"
)

func (a *App) suiteModeMenuOverlay(c *ui.Context, pal *palette) {
	prog := c.Root().AnimateTo("suite-menu-anim", b2f(a.modeMenuOpen), popupMotion)
	if !a.modeMenuOpen && prog <= 0.02 {
		return
	}
	scrim := ui.Box(c.Key("suite-menu-scrim")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.Transparent)
	if !a.modeMenuOpen {
		scrim.PassThrough()
	} else if scrim.Clicked() || scrim.RightClicked() {
		a.modeMenuOpen = false
	}
	scrim.Children(func() {
		topY := float32(topBarH - 2)
		leftX := float32(10)
		if a.cfg.SidebarHidden {
			leftX = 14
		}
		pop := ui.Column(c.Key("suite-menu-card")).
			Absolute().Top(topY).Left(leftX).
			Width(214).Padding(5).Gap(1).
			Background(pal.popover).Radius(10)
		floating(pop, pal)
		animatePopup(pop, prog, -4)
		pop.Children(func() {
			modes := model.AllSuiteModes()
			for i, m := range modes {
				mode := m
				active := a.suiteMode == mode
				row := ui.ButtonBase(c.Key("suite-opt-"+string(mode))).
					Height(32).Padding(0, 8, 0, 8).Gap(8).AlignItems(ui.Center).
					Label(mode.FullTitle())
				if i < len(modes)-1 {
					row.BorderWidth(0, 0, 1, 0).BorderColor(pal.divider.Alpha(0.35))
				}
				hovered := row.Hovered()
				row.Children(func() {
					icoCol := pal.textFaint
					txtCol := pal.textMuted
					if active {
						icoCol = pal.accent
						txtCol = pal.text
					} else if hovered {
						icoCol = pal.textMuted
						txtCol = pal.text
					}
					ui.Icon(c, suiteModeIcon(mode)).Size(14, 14).TextColor(icoCol).Shrink(0)
					ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "Ploration").FontSize(12.5).FontWeight(600).TextColor(txtCol).SingleLine()
						ui.Text(c, mode.Title()).FontSize(12.5).FontWeight(500).TextColor(pal.textFaint).SingleLine()
					})
					if active {
						ui.Icon(c, checkIcon).Size(12, 12).TextColor(pal.accent).Shrink(0)
					} else {
						ui.Textf(c, "Alt+%d", i+1).FontSize(11).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine()
					}
				})
				if row.Clicked() {
					a.defer_(func() {
						a.SwitchSuiteMode(mode)
					})
				}
			}
		})
	})
}

func audioTrackIcon(active, playing bool) *ui.SVG {
	if active {
		if playing {
			return playIcon
		}
		return pauseIcon
	}
	return musicIcon
}

func suiteHairlineRow(c *ui.Context, key string, svg *ui.SVG, label string, meta string, active bool, h float32, pal *palette) bool {
	row := ui.Row(c.Key(key)).Height(h).Padding(0, 6).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.divider.Alpha(0.35))
	hovered := row.Hovered()
	row.Children(func() {
		icoCol := pal.textFaint
		lblCol := pal.textMuted
		weight := 500
		if active {
			icoCol = pal.accent
			lblCol = pal.accent
			weight = 600
		} else if hovered {
			icoCol = pal.text
			lblCol = pal.text
		}
		if svg != nil {
			ui.Icon(c, svg).Size(13.5, 13.5).TextColor(icoCol).Shrink(0)
		}
		ui.Text(c, label).FontSize(12.5).FontWeight(weight).TextColor(lblCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if meta != "" {
			ui.Text(c, meta).FontSize(11).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
		}
	})
	return row.Clicked()
}

func hairlineActionLink(c *ui.Context, key, label string, primary bool, pal *palette) bool {
	col := pal.textMuted
	lineCol := pal.divider.Alpha(0.7)
	if primary {
		col = pal.text
		lineCol = pal.accent
	}
	b := ui.ButtonBase(c.Key(key)).Height(26).Padding(0, 2).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(lineCol).Label(label)
	if b.Hovered() {
		col = pal.accent
		b.BorderColor(pal.accent)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(600).TextColor(col).SingleLine()
	})
	return b.Clicked()
}

func (a *App) modeSidebarBody(c *ui.Context, pal *palette, rowH float32) {
	mode := a.suiteMode

	ui.Row(c).Height(22).Padding(0, 6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "LIBRARY").FontSize(10).FontWeight(600).TextColor(pal.textFaint).SingleLine()
	})

	allLabel := "All Files"
	var folderKind, folderLabel string
	switch mode {
	case model.ModeWave:
		allLabel = "All Music"
		folderKind, folderLabel = "music", "Music Folder"
	case model.ModeVids:
		allLabel = "All Videos"
		folderKind, folderLabel = "videos", "Videos Folder"
	case model.ModeRead:
		allLabel = "All Docs"
		folderKind, folderLabel = "home", "Home Folder"
	case model.ModeLens:
		allLabel = "All Images"
		folderKind, folderLabel = "pictures", "Pictures Folder"
	}

	activeFolder := a.modeFolders[mode]
	if suiteHairlineRow(c, "mode-home-"+string(mode), suiteModeIcon(mode), allLabel, "", a.activePath == "" && activeFolder == "", rowH, pal) {
		a.defer_(func() {
			delete(a.modeFolders, mode)
			delete(a.modeFolderFiles, mode)
			a.clearActiveMediaForModeHome()
			a.mobileLeft = false
		})
	}
	if p := a.quickPlacePath(folderKind); p != "" {
		dirActive := a.activePath == "" && activeFolder != "" && filepath.Clean(activeFolder) == filepath.Clean(p)
		if suiteHairlineRow(c, "mode-dir-"+folderKind, folderIcon, folderLabel, "", dirActive, rowH, pal) {
			dir := p
			a.defer_(func() {
				a.openFolderInCurrentMode(dir)
				a.mobileLeft = false
			})
		}
	}

	switch mode {
	case model.ModeWave:
		st := a.audio.State()
		if st.Active && len(st.Queue) > 0 {
			ui.Box(c).Height(10)
			ui.Row(c).Height(22).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "QUEUE").FontSize(10).FontWeight(600).TextColor(pal.textFaint).SingleLine()
				ui.Spacer(c)
				ui.Textf(c, "%d", len(st.Queue)).FontSize(10).TextColor(pal.textFaint).FontFeatures("tnum")
			})
			limit := min(len(st.Queue), 12)
			for i := 0; i < limit; i++ {
				q := st.Queue[i]
				title := q.Title
				if title == "" {
					title = filepath.Base(q.Path)
				}
				dur := ""
				if q.Duration > 0 {
					dur = formatSeconds(q.Duration)
				}
				if suiteHairlineRow(c, fmt.Sprintf("wave-q-%d-%s", i, q.Path), audioTrackIcon(i == st.Index, st.Playing), title, dur, i == st.Index, rowH, pal) {
					idx := i
					a.defer_(func() { _ = a.audio.PlayIndex(idx, false) })
				}
			}
		}
	case model.ModeVids:
		if len(a.vidSiblings) > 1 {
			ui.Box(c).Height(10)
			ui.Row(c).Height(22).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "PLAYLIST").FontSize(10).FontWeight(600).TextColor(pal.textFaint).SingleLine()
				ui.Spacer(c)
				ui.Textf(c, "%d", len(a.vidSiblings)).FontSize(10).TextColor(pal.textFaint).FontFeatures("tnum")
			})
			for i, sp := range a.vidSiblings[:min(len(a.vidSiblings), 14)] {
				p := sp
				if suiteHairlineRow(c, "vids-sib-"+p, filmIcon, filepath.Base(p), "", i == a.vidIdx, rowH, pal) {
					a.defer_(func() { _ = a.OpenPath(p) })
				}
			}
		}
	case model.ModeRead:
		if len(a.bookmarks) > 0 {
			ui.Box(c).Height(10)
			ui.Row(c).Height(22).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "BOOKMARKS").FontSize(10).FontWeight(600).TextColor(pal.textFaint).SingleLine()
				ui.Spacer(c)
				ui.Textf(c, "%d", len(a.bookmarks)).FontSize(10).TextColor(pal.textFaint).FontFeatures("tnum")
			})
			for _, bm := range a.bookmarks[:min(len(a.bookmarks), 10)] {
				b := bm
				locTxt := ""
				if b.Page > 0 {
					locTxt = fmt.Sprintf("p.%d", b.Page)
				}
				if suiteHairlineRow(c, fmt.Sprintf("read-bm-%d", b.ID), bookmarkIcon, b.Title, locTxt, false, rowH, pal) {
					a.defer_(func() { a.jumpToBookmark(b) })
				}
			}
		}
	case model.ModeLens:
		if len(a.imgSiblings) > 1 {
			ui.Box(c).Height(10)
			ui.Row(c).Height(22).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "FOLDER").FontSize(10).FontWeight(600).TextColor(pal.textFaint).SingleLine()
				ui.Spacer(c)
				ui.Textf(c, "%d", len(a.imgSiblings)).FontSize(10).TextColor(pal.textFaint).FontFeatures("tnum")
			})
			for i, sp := range a.imgSiblings[:min(len(a.imgSiblings), 14)] {
				p := sp
				if suiteHairlineRow(c, "lens-sib-"+p, imageIcon, filepath.Base(p), "", i == a.imgIdx, rowH, pal) {
					a.defer_(func() { _ = a.OpenPath(p) })
				}
			}
		}
	}

	items := a.recentItemsForMode(mode)
	ui.Box(c).Height(10)
	sectionTitle := "RECENT " + strings.ToUpper(mode.Title())
	switch mode {
	case model.ModeWave:
		sectionTitle = "RECENT MUSIC"
	case model.ModeVids:
		sectionTitle = "RECENT VIDEOS"
	case model.ModeRead:
		sectionTitle = "RECENT DOCS"
	case model.ModeLens:
		sectionTitle = "RECENT IMAGES"
	}
	ui.Row(c).Height(22).Padding(0, 6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, sectionTitle).FontSize(10).FontWeight(600).TextColor(pal.textFaint).SingleLine()
		ui.Spacer(c)
		if len(items) > 0 {
			ui.Textf(c, "%d", len(items)).FontSize(10).TextColor(pal.textFaint).FontFeatures("tnum")
		}
	})
	if len(items) == 0 {
		ui.Text(c, "No recent items yet.").FontSize(11.5).TextColor(pal.textMuted).Padding(6)
		return
	}
	stAud := a.audio.State()
	for _, it := range items[:min(len(items), 20)] {
		item := it
		selected := item.Path == a.activePath || (mode == model.ModeWave && stAud.Active && filepath.Clean(item.Path) == filepath.Clean(stAud.Track.Path))
		ico := mediaIcon(item.MediaType)
		if mode == model.ModeWave {
			ico = audioTrackIcon(selected, stAud.Playing)
		}
		sub := recentSubtitle(item)
		if suiteHairlineRow(c, "mrec-"+item.Path, ico, item.Title, sub, selected, max(rowH, 36), pal) {
			p := item.Path
			a.defer_(func() { _ = a.OpenPath(p) })
		}
	}
}

func (a *App) jumpToBookmark(b model.Bookmark) {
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
	}
}

func (a *App) modeRawThumb(c *ui.Context, path string, w, h float32, fallback *ui.SVG, pal *palette) {
	if a.exp != nil && a.exp.Thumbs != nil && path != "" {
		maxDim := int(max(w, h) * 1.5)
		if maxDim <= 0 {
			maxDim = int(h * 1.8)
		}
		if bmp := a.thumbBitmapFor(path, maxDim); bmp != nil {
			el := ui.Image(c, bmp).Height(h).Radius(3).Fit(ui.Cover).Shrink(0)
			if w > 0 {
				el.Width(w)
			} else {
				el.FillWidth()
			}
			return
		}
	}
	box := ui.Box(c).Height(h).Center().BorderWidth(1).BorderColor(pal.divider.Alpha(0.45)).Radius(3).Shrink(0)
	if w > 0 {
		box.Width(w)
	} else {
		box.FillWidth()
	}
	box.Children(func() {
		ui.Icon(c, fallback).Size(24, 24).TextColor(pal.textFaint)
	})
}

func collectModeFolders(items []model.RecentItem) []struct {
	dir   string
	count int
} {
	counts := make(map[string]int)
	var order []string
	for _, it := range items {
		d := filepath.Dir(it.Path)
		if d == "" || d == "." {
			continue
		}
		if _, exists := counts[d]; !exists {
			order = append(order, d)
		}
		counts[d]++
	}
	out := make([]struct {
		dir   string
		count int
	}, 0, len(order))
	for _, d := range order {
		out = append(out, struct {
			dir   string
			count int
		}{dir: d, count: counts[d]})
	}
	return out
}

func (a *App) modeLibraryHomeView(c *ui.Context, pal *palette) {
	mode := a.suiteMode
	items := a.modeDisplayItems(mode)
	winW, _ := c.Size()
	split := winW == 0 || winW >= 820

	var emptyTitle, emptyDesc string
	switch mode {
	case model.ModeWave:
		emptyTitle = "No Music Loaded"
		emptyDesc = "Open an audio track or music folder."
	case model.ModeVids:
		emptyTitle = "No Video Loaded"
		emptyDesc = "Open a video file or folder."
	case model.ModeRead:
		emptyTitle = "No Document Open"
		emptyDesc = "Open a PDF, EPUB, or Markdown file."
	default:
		emptyTitle = "No Image Open"
		emptyDesc = "Open an image file or folder."
	}

	ui.Scroll(c.Key("mode-home-"+string(mode))).Fill().Padding(28, 36).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(1200).Margin(0, ui.Auto).AlignItems(ui.Stretch).Gap(0).Children(func() {
			// 1. Top bilateral spread (50:50 around center vertical hairline)
			a.renderModeTopSpread(c, pal, mode, items, emptyTitle, emptyDesc, split)

			// 2. Single structural horizontal divider
			ui.Box(c).Height(1).Background(pal.divider.Alpha(0.55)).Margin(20, 0, 20, 0)

			// 3. Bottom symmetric-yet-non-repetitive spread
			switch mode {
			case model.ModeWave:
				a.renderWaveBottomSpread(c, pal, items, split)
			case model.ModeRead:
				a.renderReadBottomSpread(c, pal, items, split)
			case model.ModeVids:
				a.renderVidsBottomSpread(c, pal, items, split)
			default:
				a.renderLensBottomSpread(c, pal, items)
			}
		})
	})
}

func recentReadFraction(it model.RecentItem) float64 {
	switch it.MediaType {
	case model.MediaPDF, model.MediaWord:
		if it.TotalPages > 0 {
			return min(max(float64(it.Page+1)/float64(it.TotalPages), 0), 1)
		}
	case model.MediaEPUB:
		if it.Position > 0 && it.Position <= 1 {
			return it.Position
		}
		if it.TotalPages > 0 {
			return min(max(float64(it.Chapter+1)/float64(it.TotalPages), 0), 1)
		}
	case model.MediaMarkdown:
		return min(max(it.Position, 0), 1)
	case model.MediaText:
		if it.TotalPages > 0 {
			return min(max(float64(it.Page+1)/float64(it.TotalPages), 0), 1)
		}
	}
	return 0
}

func (a *App) renderModeTopSpread(c *ui.Context, pal *palette, mode model.SuiteMode, items []model.RecentItem, emptyTitle, emptyDesc string, split bool) {
	renderLeftWing := func() {
		if len(items) == 0 {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				if mode == model.ModeWave {
					a.musicCoverBox(c, "", 84, 3, pal)
				} else {
					ui.Box(c).Size(64, 64).Center().BorderWidth(1).BorderColor(pal.divider.Alpha(0.45)).Radius(3).Children(func() {
						ui.Icon(c, suiteModeIcon(mode)).Size(26, 26).TextColor(pal.textFaint)
					})
				}
				ui.Column(c).Gap(4).MinWidth(0).Children(func() {
					ui.Text(c, emptyTitle).FontSize(18).FontWeight(700).TextColor(pal.text)
					ui.Text(c, emptyDesc).FontSize(12.5).TextColor(pal.textMuted)
				})
			})
			return
		}

		feat := items[0]
		if mode == model.ModeWave {
			if st := a.audio.State(); st.Active && st.Track.Path != "" {
				feat = model.RecentItem{
					Path:      st.Track.Path,
					Title:     st.Track.Title,
					MediaType: model.MediaMusic,
					Duration:  st.Duration.Seconds(),
				}
			}
		}

		row := ui.Row(c.Key("mh-featured-"+feat.Path)).Gap(16).AlignItems(ui.Center)
		row.Children(func() {
			switch mode {
			case model.ModeWave:
				a.musicCoverBox(c, feat.Path, 88, 3, pal)
			case model.ModeVids:
				a.modeRawThumb(c, feat.Path, 148, 84, filmIcon, pal)
			case model.ModeRead:
				a.modeRawThumb(c, feat.Path, 68, 94, bookIcon, pal)
			default:
				a.modeRawThumb(c, feat.Path, 128, 86, imageIcon, pal)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(feat.Path), "."))
				if ext == "" {
					ext = feat.MediaType.Label()
				}
				dirName := filepath.Base(filepath.Dir(feat.Path))
				ui.Text(c, feat.Title).FontSize(18).FontWeight(700).TextColor(pal.text).SingleLine().Ellipsis("…")
				meta := ext
				if sub := recentSubtitle(feat); sub != "" {
					meta += ", " + sub
				}
				if dirName != "" && dirName != "." {
					meta += " - " + dirName
				}
				ui.Text(c, meta).FontSize(12).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
			})
		})
		if row.Clicked() {
			p := feat.Path
			a.defer_(func() { _ = a.OpenPath(p) })
		}
	}

	renderRightWing := func() {
		sourceText := "All library items"
		if src := a.modeFolders[mode]; src != "" {
			sourceText = "Source: " + filepath.Base(src)
		}
		ui.Column(c).Gap(10).Children(func() {
			ui.Text(c, sourceText).FontSize(12).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				if hairlineActionLink(c, "mh-open-file", "Open File…", true, pal) {
					a.openDialogFile()
				}
				if hairlineActionLink(c, "mh-open-folder", "Open Folder…", false, pal) {
					a.openDialogFolder()
				}
			})
		})
	}

	if !split {
		ui.Column(c).Gap(16).Children(func() {
			renderLeftWing()
			renderRightWing()
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 28, 0, 0).Justify(ui.Center).Children(renderLeftWing)
		ui.Box(c).Width(1).Background(pal.divider.Alpha(0.55))
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 0, 0, 28).Justify(ui.Center).Children(renderRightWing)
	})
}

func (a *App) renderWaveBottomSpread(c *ui.Context, pal *palette, items []model.RecentItem, split bool) {
	renderLeft := func() {
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "RECENT TRACKS").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			ui.Textf(c, "%02d", len(items)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum")
		})
		if len(items) == 0 {
			ui.Text(c, "No audio tracks opened yet.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
			return
		}
		st := a.audio.State()
		limit := min(len(items), 16)
		for i := 0; i < limit; i++ {
			rec := items[i]
			active := rec.Path == a.activePath || (st.Active && filepath.Clean(rec.Path) == filepath.Clean(st.Track.Path))
			ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(rec.Path), "."))
			dur := formatSeconds(rec.Duration)
			row := ui.Row(c.Key("mh-item-"+rec.Path)).Height(38).Padding(0, 4).Gap(10).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.divider.Alpha(0.35))
			hovered := row.Hovered()
			row.Children(func() {
				if active {
					ui.Box(c).Width(20).Center().Shrink(0).Children(func() {
						ui.Icon(c, audioTrackIcon(true, st.Playing)).Size(12, 12).TextColor(pal.accent)
					})
				} else {
					ui.Textf(c, "%02d", i+1).FontSize(11).TextColor(pal.textFaint).FontFeatures("tnum").Width(20).Shrink(0)
				}
				col := pal.textMuted
				weight := 500
				if active {
					col = pal.accent
					weight = 600
				} else if hovered {
					col = pal.text
				}
				ui.Text(c, rec.Title).FontSize(12.5).FontWeight(weight).TextColor(col).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				ui.Text(c, ext).FontSize(10.5).TextColor(pal.textFaint).SingleLine().Shrink(0)
				ui.Text(c, dur).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine().Shrink(0)
			})
			if row.Clicked() {
				p := rec.Path
				a.defer_(func() { _ = a.OpenPath(p) })
			}
		}
	}

	renderRight := func() {
		st := a.audio.State()
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "PLAYING QUEUE").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			ui.Textf(c, "%02d", len(st.Queue)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum")
		})
		if len(st.Queue) == 0 {
			ui.Text(c, "Queue is empty.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
		} else {
			qLimit := min(len(st.Queue), 8)
			for i := 0; i < qLimit; i++ {
				q := st.Queue[i]
				title := q.Title
				if title == "" {
					title = filepath.Base(q.Path)
				}
				dur := ""
				if q.Duration > 0 {
					dur = formatSeconds(q.Duration)
				}
				activeQ := st.Active && i == st.Index
				if suiteHairlineRow(c, fmt.Sprintf("wave-spread-q-%d-%s", i, q.Path), audioTrackIcon(activeQ, st.Playing), title, dur, activeQ, 36, pal) {
					idx := i
					a.defer_(func() { _ = a.audio.PlayIndex(idx, false) })
				}
			}
		}

		folders := collectModeFolders(items)
		if len(folders) > 0 {
			ui.Box(c).Height(16)
			ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "BY FOLDER").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			})
			for _, f := range folders[:min(len(folders), 6)] {
				fld := f
				if suiteHairlineRow(c, "wave-fld-"+fld.dir, folderIcon, filepath.Base(fld.dir), fmt.Sprintf("%d tracks", fld.count), false, 34, pal) {
					d := fld.dir
					a.defer_(func() { a.openFolderInCurrentMode(d) })
				}
			}
		}
	}

	if !split {
		ui.Column(c).Gap(20).Children(func() {
			renderLeft()
			renderRight()
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 28, 0, 0).Children(renderLeft)
		ui.Box(c).Width(1).Background(pal.divider.Alpha(0.55))
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 0, 0, 28).Children(renderRight)
	})
}

func (a *App) renderReadBottomSpread(c *ui.Context, pal *palette, items []model.RecentItem, split bool) {
	renderLeft := func() {
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "READING LIST").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			ui.Textf(c, "%02d", len(items)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum")
		})
		if len(items) == 0 {
			ui.Text(c, "No documents in history yet.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
			return
		}
		for _, it := range items[:min(len(items), 14)] {
			rec := it
			pct := int(recentReadFraction(rec) * 100)
			row := ui.Column(c.Key("mh-item-"+rec.Path)).Padding(8, 0, 0, 0).Gap(7)
			row.Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, mediaIcon(rec.MediaType)).Size(14, 14).TextColor(mediaAccent(rec.MediaType, pal)).Shrink(0)
					ui.Text(c, rec.Title).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					ui.Text(c, rec.MediaType.Label()).FontSize(10.5).TextColor(pal.textFaint).SingleLine().Shrink(0)
					ui.Textf(c, "%d%%", pct).FontSize(11).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine().Shrink(0)
				})
				// 2px progress hairline acting simultaneously as faded row separator
				ui.Row(c).Height(2).Children(func() {
					if pct > 0 {
						ui.Box(c).Height(2).Grow(float32(pct)).Basis(0).Background(pal.accent.Alpha(0.72))
					}
					if pct < 100 {
						ui.Box(c).Height(1).Grow(float32(100 - pct)).Basis(0).Background(pal.divider.Alpha(0.35))
					}
				})
			})
			if row.Clicked() {
				p := rec.Path
				a.defer_(func() { _ = a.OpenPath(p) })
			}
		}
	}

	renderRight := func() {
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "BOOKMARKS & NOTES").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
		})
		var bms []model.Bookmark
		var notes []model.Note
		if a.store != nil {
			bms, _ = a.store.ListRecentBookmarks(6)
			notes, _ = a.store.ListRecentNotes(6)
		}
		if len(bms) == 0 && len(notes) == 0 {
			ui.Text(c, "Bookmarks and notes you save while reading will collect here.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
			return
		}
		for _, bm := range bms {
			b := bm
			locTxt := filepath.Base(b.FilePath)
			if b.Page > 0 {
				locTxt = fmt.Sprintf("p.%d, %s", b.Page, locTxt)
			}
			if suiteHairlineRow(c, fmt.Sprintf("read-spread-bm-%d", b.ID), bookmarkIcon, b.Title, locTxt, false, 36, pal) {
				p := b.FilePath
				a.defer_(func() {
					_ = a.OpenPath(p)
					a.jumpToBookmark(b)
				})
			}
		}
		for _, nt := range notes {
			n := nt
			title := n.Title
			if title == "" {
				title = n.Body
			}
			if suiteHairlineRow(c, fmt.Sprintf("read-spread-nt-%d", n.ID), noteIcon, title, filepath.Base(n.FilePath), false, 36, pal) {
				p := n.FilePath
				a.defer_(func() { _ = a.OpenPath(p) })
			}
		}
	}

	if !split {
		ui.Column(c).Gap(20).Children(func() {
			renderLeft()
			renderRight()
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 28, 0, 0).Children(renderLeft)
		ui.Box(c).Width(1).Background(pal.divider.Alpha(0.55))
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 0, 0, 28).Children(renderRight)
	})
}

func (a *App) renderVidsBottomSpread(c *ui.Context, pal *palette, items []model.RecentItem, split bool) {
	renderLeft := func() {
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "RESUME & PLAYLIST").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
			ui.Spacer(c)
			ui.Textf(c, "%02d", len(items)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum")
		})
		if len(items) == 0 {
			ui.Text(c, "No videos opened yet.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
			return
		}
		for i, it := range items[:min(len(items), 12)] {
			rec := it
			meta := formatSeconds(rec.Duration)
			if rec.Position > 3 && rec.Duration > 0 {
				meta = formatSeconds(rec.Position) + " / " + meta
			}
			if suiteHairlineRow(c, fmt.Sprintf("mh-item-%d-%s", i, rec.Path), filmIcon, rec.Title, meta, rec.Path == a.activePath, 38, pal) {
				p := rec.Path
				a.defer_(func() { _ = a.OpenPath(p) })
			}
		}
	}

	renderRight := func() {
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "CONTACT SHEET").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
		})
		if len(items) == 0 {
			ui.Text(c, "Video frames appear here.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
			return
		}
		cols := 2
		for i := 0; i < min(len(items), 8); i += cols {
			ui.Row(c).Gap(12).Padding(6, 0, 8, 0).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider.Alpha(0.32)).Children(func() {
				for j := 0; j < cols && i+j < len(items); j++ {
					rec := items[i+j]
					tile := ui.Column(c.Key("vid-cs-"+rec.Path)).Grow(1).Basis(0).MinWidth(0).Gap(5)
					tile.Children(func() {
						a.modeRawThumb(c, rec.Path, 0, 108, filmIcon, pal)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, rec.Title).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							ui.Text(c, formatSeconds(rec.Duration)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
						})
					})
					if tile.Clicked() {
						p := rec.Path
						a.defer_(func() { _ = a.OpenPath(p) })
					}
				}
			})
		}
	}

	if !split {
		ui.Column(c).Gap(20).Children(func() {
			renderLeft()
			renderRight()
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 28, 0, 0).Children(renderLeft)
		ui.Box(c).Width(1).Background(pal.divider.Alpha(0.55))
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 0, 0, 28).Children(renderRight)
	})
}

func (a *App) renderLensBottomSpread(c *ui.Context, pal *palette, items []model.RecentItem) {
	ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "CONTACT SHEET").FontSize(10.5).FontWeight(600).TextColor(pal.textFaint).SingleLine()
		ui.Spacer(c)
		ui.Textf(c, "%02d", len(items)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum")
	})
	if len(items) == 0 {
		ui.Text(c, "Images from your library or folders will tile cleanly here.").FontSize(12.5).TextColor(pal.textMuted).Padding(8, 0)
		return
	}
	winW, _ := c.Size()
	cols := 4
	if winW > 0 && winW < 700 {
		cols = 2
	} else if winW > 0 && winW < 1000 {
		cols = 3
	}
	for i := 0; i < min(len(items), 16); i += cols {
		ui.Row(c).Gap(14).Padding(8, 0, 10, 0).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider.Alpha(0.32)).Children(func() {
			for j := 0; j < cols; j++ {
				if i+j >= len(items) {
					ui.Box(c).Grow(1).Basis(0)
					continue
				}
				rec := items[i+j]
				tile := ui.Column(c.Key("mh-item-"+rec.Path)).Grow(1).Basis(0).MinWidth(0).Gap(5)
				tile.Children(func() {
					a.modeRawThumb(c, rec.Path, 0, 130, imageIcon, pal)
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, rec.Title).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if rec.FileSize > 0 {
							ui.Text(c, formatSize(rec.FileSize)).FontSize(10.5).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
						}
					})
				})
				if tile.Clicked() {
					p := rec.Path
					a.defer_(func() { _ = a.OpenPath(p) })
				}
			}
		})
	}
}
