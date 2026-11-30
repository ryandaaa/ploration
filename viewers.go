package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	mdview "github.com/egoist/mygo/ui/markdown"

	"wannawave/internal/audioplayer"
	"wannawave/internal/epub"
	"wannawave/internal/model"
)

func (a *App) homeView(c *ui.Context, pal *palette) {
	ui.Scroll(c.Key("home-scroll")).Fill().Padding(28).Children(func() {
		ui.Column(c).MaxWidth(760).Margin(0, ui.Auto).Gap(20).Children(func() {
			ui.Column(c).Padding(22).Gap(10).Radius(12).Background(pal.chip).Children(func() {
				ui.Text(c, "All-in-One Lightweight Media & Reader").FontSize(22).FontWeight(700).TextColor(pal.text)
				ui.Text(c, "Open Video (MP4/MKV), Music (MP3/FLAC/OGG/WAV/M4A), Image (PNG/JPG/WebP/GIF), PDF, Markdown, or EPUB. Drop any file here or pick one below.").
					FontSize(13).TextColor(pal.textMuted)
				ui.Row(c).Gap(8).Padding(6, 0, 0, 0).Wrap().Children(func() {
					if actionButton(c, "home-open-file", "Open File…", true, pal) {
						a.openDialogFile()
					}
					if actionButton(c, "home-open-folder", "Open Folder…", false, pal) {
						a.openDialogFolder()
					}
					if actionButton(c, "home-palette", "Quick Switcher (Ctrl+K)", false, pal) {
						a.paletteOpen = true
					}
				})
			})

			if len(a.recents) > 0 {
				ui.Column(c).Gap(8).Children(func() {
					ui.Text(c, "CONTINUE").FontSize(11).FontWeight(600).TextColor(pal.textFaint)
					for _, it := range a.recents[:min(len(a.recents), 8)] {
						rec := it
						card := ui.Row(c.Key("home-rec-"+rec.Path)).Padding(12).Gap(12).Radius(10).
							Background(pal.control).AlignItems(ui.Center)
						raised(card, pal)
						card.Children(func() {
							ui.Box(c).Size(34, 34).Radius(8).Center().Background(mediaAccent(rec.MediaType, pal).Alpha(0.12)).Children(func() {
								ui.Icon(c, mediaIcon(rec.MediaType)).Size(16, 16).TextColor(mediaAccent(rec.MediaType, pal))
							})
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, rec.Title).FontSize(13.5).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…")
								ui.Text(c, recentSubtitle(rec)+" · "+rec.Path).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
							})
						})
						if card.Clicked() {
							a.defer_(func() { _ = a.OpenPath(rec.Path) })
						}
					}
				})
			}
		})
	})
}

func (a *App) errorView(c *ui.Context, pal *palette) {
	ui.Column(c).Fill().Center().Padding(24).Children(func() {
		ui.Column(c).MaxWidth(460).Padding(20).Gap(10).Radius(12).Background(pal.dangerSoft).
			Border(1, pal.danger.Alpha(0.3)).Children(func() {
			ui.Text(c, "Could not open file").FontSize(16).FontWeight(600).TextColor(pal.danger)
			ui.Text(c, a.loadErr).FontSize(13).TextColor(pal.text)
			if a.activePath != "" {
				ui.Text(c, a.activePath).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
			}
			ui.Row(c).Gap(8).Padding(6, 0, 0, 0).Children(func() {
				if actionButton(c, "err-open", "Open Another File", true, pal) {
					a.openDialogFile()
				}
				if a.activePath != "" {
					if actionButton(c, "err-remove", "Remove from Recents", false, pal) {
						p := a.activePath
						_ = a.store.RemoveRecent(p)
						a.refreshRecents()
						a.loadErr = ""
						a.activePath = ""
						a.activeTitle = ""
						a.activeType = ""
						dir := filepath.Dir(p)
						if a.exp != nil && isDirPath(dir) {
							a.OpenExplorerDir(dir)
						} else if a.exp != nil {
							a.OpenRecentMediaView()
						}
					}
				}
			})
		})
	})
}

func (a *App) videoView(c *ui.Context, pal *palette) {
	if a.video == nil {
		return
	}
	st := a.video.State()
	ui.Column(c).Fill().Children(func() {
		ui.Box(c).Grow(1).MinHeight(0).Background(ui.Hex("#0e0e12")).Center().Children(func() {
			a.video.Render(c)
			if st.Error != "" {
				ui.Text(c, st.Error).FontSize(13).TextColor(ui.Hex("#ff6961")).Padding(12).Radius(8).Background(ui.RGBA(0, 0, 0, 0.75)).Absolute()
			} else if !st.Ready {
				ui.Spinner(c).Absolute()
			}
		})

		// Transport Bar
		ui.Column(c).Padding(10, 14).Gap(6).Background(pal.card).BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
			pos := st.Position.Seconds()
			dur := max(st.Duration.Seconds(), 0.01)
			if ui.Slider(c.Key("vid-seek"), &pos, 0, dur).Label("Video Position").Changed() {
				a.video.Seek(time.Duration(pos * float64(time.Second)))
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				ico := playIcon
				lbl := "Play"
				if st.Playing {
					ico = pauseIcon
					lbl = "Pause"
				}
				iconButton(c, "vid-play", ico, lbl, pal, st.Playing, a.video.TogglePlay)
				ui.Text(c, formatDuration(st.Position)+" / "+formatDuration(st.Duration)).FontSize(12).TextColor(pal.textMuted).FontFeatures("tnum")
				ui.Spacer(c)

				for _, sp := range []float64{0.75, 1.0, 1.25, 1.5, 2.0} {
					speed := sp
					if chipButton(c, fmt.Sprintf("vid-spd-%.2f", sp), fmt.Sprintf("%.2gx", sp), st.Speed == sp, pal) {
						a.video.SetSpeed(speed)
					}
				}

				volIco := volumeIcon
				if st.Muted {
					volIco = muteIcon
				}
				iconButton(c, "vid-mute", volIco, "Mute", pal, st.Muted, func() { a.video.SetMuted(!st.Muted) })
				vol := st.Volume
				if ui.Slider(c.Key("vid-vol"), &vol, 0, 1).Width(90).Label("Volume").Changed() {
					a.video.SetVolume(vol)
				}
			})
		})
	})
}

func (a *App) musicView(c *ui.Context, pal *palette) {
	st := a.audio.State()
	ui.Scroll(c.Key("music-scroll")).Fill().Padding(24).Children(func() {
		ui.Column(c).MaxWidth(640).Margin(0, ui.Auto).Gap(18).Children(func() {
			if st.LastError != "" {
				ui.Text(c, st.LastError).FontSize(12.5).TextColor(pal.danger).Padding(10).Radius(8).Background(pal.dangerSoft)
			}
			// Now Playing Card
			card := ui.Column(c).Padding(20).Gap(14).Radius(14).Background(pal.chip)
			card.Children(func() {
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(64, 64).Radius(12).Center().Background(mediaAccent(model.MediaMusic, pal).Alpha(0.16)).Children(func() {
						ui.Icon(c, musicIcon).Size(28, 28).TextColor(mediaAccent(model.MediaMusic, pal))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						title := st.Track.Title
						if title == "" {
							title = "No Track Loaded"
						}
						ui.Text(c, title).FontSize(18).FontWeight(700).TextColor(pal.text).SingleLine().Ellipsis("…")
						sub := st.Track.Artist
						if sub == "" && st.Track.Path != "" {
							sub = filepath.Base(filepath.Dir(st.Track.Path))
						}
						if st.Track.Album != "" {
							sub += " · " + st.Track.Album
						}
						ui.Text(c, sub).FontSize(13).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
					})
				})

				pos := st.Position.Seconds()
				dur := max(st.Duration.Seconds(), 0.01)
				if ui.Slider(c.Key("mus-seek"), &pos, 0, dur).Label("Track Position").Changed() {
					a.audio.Seek(time.Duration(pos * float64(time.Second)))
				}
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, formatDuration(st.Position)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
					ui.Spacer(c)
					ui.Text(c, formatDuration(st.Duration)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
				})

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					iconButton(c, "mus-shuf", shuffleIcon, "Shuffle", pal, st.Shuffle, func() {
						a.audio.SetShuffle(!st.Shuffle)
						a.saveSettings()
					})
					iconButton(c, "mus-prev", prevIcon, "Previous", pal, false, func() { _ = a.audio.Prev() })
					playIco := playIcon
					if st.Playing {
						playIco = pauseIcon
					}
					iconButton(c, "mus-play", playIco, "Play/Pause", pal, st.Playing, a.audio.TogglePlay)
					iconButton(c, "mus-next", nextIcon, "Next", pal, false, func() { _ = a.audio.Next() })
					iconButton(c, "mus-rep", repeatIcon, "Repeat: "+string(st.Repeat), pal, st.Repeat != model.RepeatOff, func() {
						a.audio.CycleRepeat()
						a.saveSettings()
					})
					ui.Spacer(c)
					volIco := volumeIcon
					if st.Muted {
						volIco = muteIcon
					}
					iconButton(c, "mus-mute", volIco, "Mute", pal, st.Muted, func() { a.audio.SetMuted(!st.Muted) })
					vol := st.Volume
					if ui.Slider(c.Key("mus-vol"), &vol, 0, 1).Width(90).Label("Music Volume").Changed() {
						a.audio.SetVolume(vol)
						a.saveSettings()
					}
				})

				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "Speed").FontSize(11.5).TextColor(pal.textMuted)
					for _, sp := range []float64{0.75, 1.0, 1.25, 1.5, 2.0} {
						speed := sp
						if chipButton(c, fmt.Sprintf("mus-spd-%.2f", sp), fmt.Sprintf("%.2gx", sp), st.Speed == sp, pal) {
							a.audio.SetSpeed(speed)
							a.saveSettings()
						}
					}
				})
			})

			// Folder Queue list
			if len(st.Queue) > 0 {
				ui.Column(c).Gap(4).Children(func() {
					ui.Textf(c, "UP NEXT (%d)", len(st.Queue)).FontSize(11).FontWeight(600).TextColor(pal.textFaint)
					for i, q := range st.Queue {
						idx := i
						cur := i == st.Index
						r := ui.Row(c.Key(fmt.Sprintf("mus-q-%d", i))).Height(38).Padding(0, 10).Gap(10).Radius(8).AlignItems(ui.Center)
						if cur {
							r.Background(pal.accent.Alpha(0.12))
						} else if r.Hovered() {
							r.Background(pal.rowHover)
						}
						r.Children(func() {
							ui.Textf(c, "%d", i+1).FontSize(11.5).TextColor(pal.textFaint).Width(20)
							ui.Text(c, q.Title).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1)
							if q.Duration > 0 {
								ui.Text(c, formatSeconds(q.Duration)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
							}
						})
						if r.Clicked() {
							a.defer_(func() { _ = a.audio.PlayIndex(idx, false) })
						}
					}
				})
			}
		})
	})
}

func (a *App) miniPlayerBar(c *ui.Context, pal *palette, st audioplayer.State) {
	ui.Row(c.Key("mini-player")).Height(46).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).
		Background(pal.controlHover).BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
		ui.Icon(c, musicIcon).Size(14, 14).TextColor(mediaAccent(model.MediaMusic, pal)).Shrink(0)
		titleBtn := ui.ButtonBase(c.Key("mini-jump")).Grow(1).MinWidth(0).AlignItems(ui.Center).Label("Open Music Player")
		titleBtn.Children(func() {
			ui.Text(c, st.Track.Title).FontSize(12).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…")
		})
		if titleBtn.Clicked() {
			a.defer_(func() {
				a.saveProgress()
				a.closeActiveMedia()
				a.activeType = model.MediaMusic
				a.activePath = st.Track.Path
				a.activeTitle = st.Track.Title
				a.loadAnnotations(st.Track.Path)
			})
		}

		iconButton(c, "mini-prev", prevIcon, "Previous", pal, false, func() { _ = a.audio.Prev() })
		ico := playIcon
		if st.Playing {
			ico = pauseIcon
		}
		iconButton(c, "mini-play", ico, "Play/Pause", pal, st.Playing, a.audio.TogglePlay)
		iconButton(c, "mini-next", nextIcon, "Next", pal, false, func() { _ = a.audio.Next() })
		ui.Text(c, formatDuration(st.Position)).FontSize(11).TextColor(pal.textMuted).FontFeatures("tnum")
	})
}

func (a *App) pdfView(c *ui.Context, pal *palette) {
	if a.pdfDoc == nil {
		return
	}
	ui.Column(c).Fill().Children(func() {
		// PDF Toolbar
		ui.Row(c).Height(38).Shrink(0).Padding(0, 12).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
			iconButton(c, "pdf-prev", chevronLeftIcon, "Previous Page", pal, false, func() { a.setPDFPage(a.pdfPage - 1) })
			ui.Textf(c, "Page %d / %d", a.pdfPage+1, a.pdfDoc.PageCount).FontSize(12).TextColor(pal.textMuted).FontFeatures("tnum")
			iconButton(c, "pdf-next", chevronRightIcon, "Next Page", pal, false, func() { a.setPDFPage(a.pdfPage + 1) })

			ui.Box(c).Width(1).Height(16).Background(pal.divider).Margin(0, 4)
			iconButton(c, "pdf-zout", zoomOutIcon, "Zoom Out", pal, false, func() {
				a.pdfZoom = max(0.6, a.pdfZoom-0.2)
				a.renderCurrentPDFPage(int(760 * a.pdfZoom))
			})
			ui.Textf(c, "%d%%", int(a.pdfZoom*100)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
			iconButton(c, "pdf-zin", zoomInIcon, "Zoom In", pal, false, func() {
				a.pdfZoom = min(2.2, a.pdfZoom+0.2)
				a.renderCurrentPDFPage(int(760 * a.pdfZoom))
			})

			ui.Spacer(c)
			if a.pdfSelLen > 0 {
				ui.Text(c, "Selected:").FontSize(11).TextColor(pal.textMuted)
				for _, col := range []string{"yellow", "mint", "rose", "sky"} {
					cn := col
					if chipButton(c, "pdf-hl-"+cn, cn, a.hlColor == cn, pal) {
						a.hlColor = cn
					}
				}
				if actionButton(c, "pdf-save-hl", "Highlight", true, pal) {
					a.saveSelectionHighlight("")
				}
			} else {
				ui.Text(c, "Click text on page to select & highlight").FontSize(11).TextColor(pal.textFaint)
			}
		})

		// PDF Page Canvas
		ui.Scroll(c.Key("pdf-scroll")).Grow(1).TrackScroll(&a.pdfScroll).Padding(18).Background(pal.chip).Children(func() {
			ui.Column(c).Fill().AlignItems(ui.Center).Children(func() {
				if a.pdfBitmap == nil {
					ui.Spinner(c).Margin(40)
					return
				}
				bw, bh := a.pdfBitmap.Size()
				dispW := float32(bw)
				dispH := float32(bh)
				winW, _ := c.Size()
				maxW := max(float32(280), winW-60)
				if dispW > maxW && a.pdfZoom <= 1.0 {
					dispH = dispH * (maxW / dispW)
					dispW = maxW
				}

				pageBox := ui.Box(c.Key(fmt.Sprintf("pdf-page-%d", a.pdfPage))).Size(dispW, dispH).
					Background(ui.Hex("#ffffff")).Radius(4)
				raised(pageBox, pal)
				pageBox.Children(func() {
					ui.Image(c, a.pdfBitmap).Fill()

					// Saved highlights on current page
					for i, hl := range a.highlights {
						if hl.Page != a.pdfPage {
							continue
						}
						col := highlightColorFor(hl.Color, pal)
						for j, r := range hl.Rects {
							ui.Box(c.Key(fmt.Sprintf("phl-%d-%d", i, j))).Absolute().
								Left(float32(r.X)*dispW).Top(float32(r.Y)*dispH).
								Size(max(2, float32(r.W)*dispW), max(2, float32(r.H)*dispH)).
								Background(col).PassThrough()
						}
					}

					// Search match highlights on current page
					for i, m := range a.searchMatches {
						if m.Page != a.pdfPage {
							continue
						}
						col := ui.RGBA(251, 146, 60, 0.35)
						if i == a.searchIdx {
							col = ui.RGBA(249, 115, 22, 0.55)
						}
						for j, r := range m.Rects {
							ui.Box(c.Key(fmt.Sprintf("psrh-%d-%d", i, j))).Absolute().
								Left(float32(r.X)*dispW).Top(float32(r.Y)*dispH).
								Size(max(2, float32(r.W)*dispW), max(2, float32(r.H)*dispH)).
								Background(col).PassThrough()
						}
					}

					// Active selection rects
					for j, r := range a.pdfSelRects {
						ui.Box(c.Key(fmt.Sprintf("psel-%d", j))).Absolute().
							Left(float32(r.X)*dispW).Top(float32(r.Y)*dispH).
							Size(max(2, float32(r.W)*dispW), max(2, float32(r.H)*dispH)).
							Background(pal.accent.Alpha(0.28)).PassThrough()
					}
				})
				if pageBox.Clicked() {
					if px, py, ok := pageBox.PointerPosition(); ok && dispW > 0 && dispH > 0 {
						nx, ny := float64(px/dispW), float64(py/dispH)
						if cs, cl, quote, rects, hit := a.pdfDoc.CharRangeAtNormalized(a.pdfPage, nx, ny); hit {
							a.pdfSelStart, a.pdfSelLen, a.pdfSelQuote, a.pdfSelRects = cs, cl, quote, rects
						} else {
							a.pdfSelStart, a.pdfSelLen, a.pdfSelQuote, a.pdfSelRects = 0, 0, "", nil
						}
					}
				}
			})
		})
	})
}

func (a *App) markdownView(c *ui.Context, pal *palette) {
	if a.mdDoc == nil {
		return
	}
	bg, fg, muted := readerSurfaceColors(a.cfg.ReaderTheme, pal)
	th := mdview.DefaultTheme(c.Theme())
	th.Text = fg
	th.Muted = muted
	th.FontSize = a.cfg.ReaderFontSize
	th.Link = pal.accent
	a.mdOpts.Theme = th

	ui.Scroll(c.Key("md-scroll")).Fill().TrackScroll(&a.mdScroll).Background(bg).Padding(24).Children(func() {
		ui.Column(c).MaxWidth(760).Margin(0, ui.Auto).Gap(10).Children(func() {
			if strings.TrimSpace(a.mdDoc.Source) == "" {
				ui.Text(c, "This Markdown document is empty.").FontSize(13).TextColor(muted)
				return
			}
			mdview.View(c, a.mdDoc.Source, &a.mdOpts)
		})
	})
}

func (a *App) epubView(c *ui.Context, pal *palette) {
	if a.epubBook == nil || len(a.epubBook.Chapters) == 0 {
		return
	}
	ch := a.epubBook.Chapters[min(max(a.epubChapter, 0), len(a.epubBook.Chapters)-1)]
	bg, fg, muted := readerSurfaceColors(a.cfg.ReaderTheme, pal)
	fs := a.cfg.ReaderFontSize

	ui.Column(c).Fill().Background(bg).Children(func() {
		// Chapter Navigation & Highlight bar
		ui.Row(c).Height(38).Shrink(0).Padding(0, 12).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
			iconButton(c, "epub-prev", chevronLeftIcon, "Previous Chapter", pal, false, func() { a.setEPUBChapter(a.epubChapter - 1) })
			ui.Textf(c, "Ch %d / %d", a.epubChapter+1, len(a.epubBook.Chapters)).FontSize(12).TextColor(muted).FontFeatures("tnum").SingleLine()
			iconButton(c, "epub-next", chevronRightIcon, "Next Chapter", pal, false, func() { a.setEPUBChapter(a.epubChapter + 1) })
			if ch.Title != "" {
				ui.Text(c, "· "+ch.Title).FontSize(12).TextColor(fg).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			}
			ui.Spacer(c)
			winW, _ := c.Size()
			if a.epubSelLen > 0 {
				for _, col := range []string{"yellow", "mint", "rose", "sky"} {
					cn := col
					if chipButton(c, "ep-hl-"+cn, cn, a.hlColor == cn, pal) {
						a.hlColor = cn
					}
				}
				if actionButton(c, "ep-save-hl", "Highlight", true, pal) {
					a.saveSelectionHighlight("")
				}
			} else if winW >= mobileBreakpoint {
				ui.Text(c, "Click paragraph to highlight").FontSize(11).TextColor(muted).SingleLine()
			}
		})

		ui.Scroll(c.Key(fmt.Sprintf("epub-scroll-%d", a.epubChapter))).Grow(1).TrackScroll(&a.epubScroll).Padding(24).Children(func() {
			ui.Column(c).MaxWidth(720).Margin(0, ui.Auto).Gap(12).Children(func() {
				if ch.LoadErr != "" {
					ui.Text(c, "Chapter error: "+ch.LoadErr).FontSize(13).TextColor(pal.danger)
					return
				}
				for bi, blk := range ch.Blocks {
					b := blk
					switch b.Kind {
					case epub.BlockHR:
						ui.Box(c).Height(1).FillWidth().Background(pal.divider).Margin(6, 0)
					case epub.BlockImage:
						a.renderEPUBImage(c, ch.Index, b, muted)
					default:
						a.renderEPUBTextBlock(c, pal, ch.Index, bi, b, fs, fg, muted)
					}
				}
			})
		})
	})
}

func (a *App) renderEPUBTextBlock(c *ui.Context, pal *palette, chIdx, blkIdx int, b epub.Block, fs float32, fg, muted ui.Color) {
	selected := a.epubSelLen > 0 && a.epubSelStart == b.CharStart && a.epubSelLen == len(b.Text)
	highlightedColor := ""
	for _, hl := range a.highlights {
		if hl.Chapter == chIdx && overlaps(b.CharStart, b.CharEnd, hl.CharStart, hl.CharStart+hl.CharLen) {
			highlightedColor = hl.Color
			break
		}
	}
	searchHit := false
	for _, m := range a.searchMatches {
		if m.Chapter == chIdx && overlaps(b.CharStart, b.CharEnd, m.CharStart, m.CharStart+m.CharLen) {
			searchHit = true
			break
		}
	}

	box := ui.Column(c.Key(fmt.Sprintf("epb-%d-%d", chIdx, blkIdx))).Padding(4, 8).Radius(6)
	switch {
	case selected:
		box.Background(pal.accent.Alpha(0.18))
	case highlightedColor != "":
		box.Background(highlightColorFor(highlightedColor, pal))
	case searchHit:
		box.Background(ui.RGBA(251, 146, 60, 0.25))
	case box.Hovered():
		box.Background(pal.rowHover)
	}

	switch b.Kind {
	case epub.BlockQuote:
		box.Padding(6, 12).BorderWidth(0, 0, 0, 3).BorderColor(pal.accent.Alpha(0.5))
	case epub.BlockCode:
		box.Padding(10, 12).Background(pal.chip)
	case epub.BlockListItem:
		box.Padding(2, 8, 2, float32(12+b.Level*10))
	}

	box.Children(func() {
		size := fs
		weight := 400
		col := fg
		if b.Kind == epub.BlockHeading {
			weight = 700
			switch b.Level {
			case 1:
				size = fs * 1.6
			case 2:
				size = fs * 1.35
			case 3:
				size = fs * 1.18
			default:
				size = fs * 1.08
			}
		} else if b.Kind == epub.BlockQuote {
			col = muted
		} else if b.Kind == epub.BlockCode {
			size = max(12, fs-2)
		}

		txt := b.Text
		if b.Kind == epub.BlockListItem {
			txt = "• " + txt
		}
		t := ui.Text(c, txt).FontSize(size).FontWeight(weight).TextColor(col)
		if b.Kind == epub.BlockCode {
			t.Font("monospace")
		}
	})
	if box.Clicked() && b.Text != "" {
		if selected {
			a.epubSelStart, a.epubSelLen, a.epubSelQuote = 0, 0, ""
		} else {
			a.epubSelStart = b.CharStart
			a.epubSelLen = len(b.Text)
			a.epubSelQuote = b.Text
		}
	}
}

func (a *App) renderEPUBImage(c *ui.Context, chIdx int, b epub.Block, muted ui.Color) {
	key := fmt.Sprintf("%d:%s", chIdx, b.ImageHref)
	bmp, ok := a.epubImages[key]
	if !ok {
		data, err := a.epubBook.LoadImage(chIdx, b.ImageHref)
		if err != nil {
			ui.Text(c, "[Image: "+b.ImageAlt+"]").FontSize(12).TextColor(muted)
			return
		}
		bmp, err = ui.DecodeBitmapScaled(data, 1200)
		if err != nil {
			ui.Text(c, "[Image unreadable: "+b.ImageAlt+"]").FontSize(12).TextColor(muted)
			return
		}
		a.epubImages[key] = bmp
	}
	w, h := bmp.Size()
	dispW := min(float32(w), 640)
	dispH := float32(h) * (dispW / max(float32(w), 1))
	ui.Image(c, bmp).Size(dispW, dispH).Fit(ui.Contain).Radius(6)
}

func overlaps(aStart, aEnd, bStart, bEnd int) bool {
	return aStart < bEnd && bStart < aEnd
}

func (a *App) imageView(c *ui.Context, pal *palette) {
	if a.imgBmp == nil {
		return
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(headerH).Shrink(0).Padding(0, 12).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
			if len(a.imgSiblings) > 1 {
				iconButton(c, "img-prev", chevronLeftIcon, "Previous Image", pal, false, func() {
					a.defer_(func() { a.stepActiveImage(-1) })
				})
				ui.Textf(c, "%d / %d", a.imgIdx+1, len(a.imgSiblings)).FontSize(12).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
				iconButton(c, "img-next", chevronRightIcon, "Next Image", pal, false, func() {
					a.defer_(func() { a.stepActiveImage(1) })
				})
			}
			ui.Textf(c, "%dx%d · %s", a.imgW, a.imgH, a.imgFormat).FontSize(12).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
			ui.Spacer(c)
			iconButton(c, "img-zout", zoomOutIcon, "Zoom Out", pal, false, func() {
				a.imgFit = false
				a.imgZoom = max(a.imgZoom-0.25, 0.25)
			})
			fitLbl := "Fit"
			if !a.imgFit {
				fitLbl = fmt.Sprintf("%d%%", int(a.imgZoom*100+0.5))
			}
			if chipButton(c, "img-fit", fitLbl, a.imgFit, pal) {
				a.imgFit = !a.imgFit
				if !a.imgFit {
					a.imgZoom = 1.0
				}
			}
			iconButton(c, "img-zin", zoomInIcon, "Zoom In", pal, false, func() {
				a.imgFit = false
				a.imgZoom = min(a.imgZoom+0.25, 4.0)
			})
			iconButton(c, "img-rot", refreshIcon, "Rotate 90°", pal, false, a.rotateActiveImage)
			iconButton(c, "img-insp", sidebarRightIcon, "Toggle Inspector", pal, !a.cfg.RightHidden, a.toggleRightSidebar)
		})

		if a.imgFit {
			ui.Box(c).Grow(1).MinHeight(0).Padding(18).Center().Background(pal.sidebar).Children(func() {
				ui.Image(c, a.imgBmp).Fill().Fit(ui.Contain).Radius(6)
			})
		} else {
			dispW := max(float32(a.imgW)*float32(a.imgZoom), 32)
			dispH := max(float32(a.imgH)*float32(a.imgZoom), 32)
			ui.Scroll(c.Key("img-scroll")).TrackScroll(&a.imgScroll).Grow(1).MinHeight(0).Padding(18).Background(pal.sidebar).Children(func() {
				ui.Box(c).Center().Children(func() {
					ui.Image(c, a.imgBmp).Size(dispW, dispH).Fit(ui.Contain).Radius(6)
				})
			})
		}
	})
}

