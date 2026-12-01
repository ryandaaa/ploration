package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	mdview "github.com/egoist/mygo/ui/markdown"

	"ploration/internal/audioplayer"
	"ploration/internal/epub"
	"ploration/internal/explorer"
	"ploration/internal/model"
	"ploration/internal/textdoc"
)

//go:embed resources/default_album_art.png
var defaultAlbumArtPNG []byte

var (
	defaultAlbumOnce sync.Once
	defaultAlbumBmp  *ui.Bitmap
)

func defaultAlbumBitmap() *ui.Bitmap {
	defaultAlbumOnce.Do(func() {
		if len(defaultAlbumArtPNG) > 0 {
			if bmp, err := ui.DecodeBitmapScaled(defaultAlbumArtPNG, 320); err == nil {
				defaultAlbumBmp = bmp
			}
		}
	})
	return defaultAlbumBmp
}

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
								ui.Text(c, recentSubtitle(rec)+" - "+rec.Path).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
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

type scrubState struct {
	active bool
	pos    float64
}

// scrubSliderRow renders [elapsed] [slider] [duration], previewing the seek position
// while dragging and committing a single Seek on release or click.
func scrubSliderRow(c *ui.Context, key, label string, liveSec, durSec float64, minW, timeW float32, pal *palette, onCommit func(sec float64)) {
	sc := *ui.Local(c.Root(), "scrub-"+key, func() *scrubState { return &scrubState{} })
	dispPos := liveSec
	if sc.active {
		dispPos = sc.pos
	}
	ui.Text(c, formatSeconds(dispPos)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum").Width(timeW)
	val := dispPos
	s := ui.Slider(c.Key(key), &val, 0, max(durSec, 0.01)).Grow(1).MinWidth(minW).Label(label)
	if s.Pressed() {
		sc.active = true
		sc.pos = val
	} else if sc.active {
		sc.active = false
		if onCommit != nil {
			onCommit(sc.pos)
		}
	} else if s.Changed() {
		if onCommit != nil {
			onCommit(val)
		}
	}
	ui.Text(c, formatSeconds(durSec)).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum").Width(timeW)
}

func (a *App) cycleVideoSpeed(cur float64) {
	speeds := []float64{0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 2.5, 3.0}
	next := 1.0
	for i, sp := range speeds {
		if cur == sp {
			next = speeds[(i+1)%len(speeds)]
			break
		}
	}
	a.video.SetSpeed(next)
	a.showVideoOSD(fmt.Sprintf("Speed: %.2gx", next))
}

func (a *App) openVideoMenuAt(c *ui.Context, el ui.Element) {
	a.vidMenuOpen = true
	if lx, ly, ok := el.PointerPosition(); ok {
		b := el.Bounds()
		a.vidMenuX = b.X + lx
		a.vidMenuY = b.Y + ly
		return
	}
	if rx, ry, ok := c.Root().PointerPosition(); ok {
		a.vidMenuX = rx
		a.vidMenuY = ry
		return
	}
	b := el.Bounds()
	a.vidMenuX = b.X + b.W*0.5
	a.vidMenuY = b.Y + b.H*0.5
}

func isSubtitleExt(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".srt", ".ass", ".ssa", ".vtt", ".sub", ".idx":
		return true
	}
	return false
}

func (a *App) videoView(c *ui.Context, pal *palette) {
	if a.video == nil {
		return
	}
	st := a.video.State()
	winW, winH := c.Size()
	compact := winW > 0 && winW < mobileBreakpoint

	if st.Ended && a.vidAutoNext && !a.vidAutoAdvanceFired && len(a.vidSiblings) > 1 && a.vidIdx+1 < len(a.vidSiblings) {
		a.vidAutoAdvanceFired = true
		a.defer_(func() { a.stepVideo(1) })
	}

	// Track pointer movement for Fullscreen auto-hide & manual hide/reveal.
	if rx, ry, ok := c.Root().PointerPosition(); ok {
		if rx != a.vidLastMouseX || ry != a.vidLastMouseY {
			a.vidLastMouseX = rx
			a.vidLastMouseY = ry
			a.vidLastMouseAt = time.Now()
			if a.vidManualHide {
				if winH > 0 && ry >= winH-72 {
					a.vidControlsHidden = false
					a.vidManualHide = false
				}
			} else if a.vidFullscreen {
				a.vidControlsHidden = false
			}
		}
	}
	if a.vidFullscreen && !a.vidControlsHidden && !a.vidMenuOpen && !a.vidManualHide {
		if a.vidLastMouseAt.IsZero() {
			a.vidLastMouseAt = time.Now()
		}
		if time.Since(a.vidLastMouseAt) >= 2500*time.Millisecond {
			a.vidControlsHidden = true
		} else {
			c.After(500 * time.Millisecond)
		}
	}

	renderTransportDeck := func(deckPal *palette, overlay bool) {
		padH := float32(14)
		if compact {
			padH = 10
		}
		deck := ui.Column(c.Key("vid-transport")).Padding(8, padH, 10, padH).Gap(8)
		if overlay {
			deck.Absolute().Left(0).Right(0).Bottom(0).
				Background(ui.RGBA(14, 15, 20, 0.86)).BorderWidth(1, 0, 0, 0).BorderColor(ui.RGBA(255, 255, 255, 0.12))
		} else {
			deck.Shrink(0).Background(deckPal.card).BorderWidth(1, 0, 0, 0).BorderColor(deckPal.divider)
		}
		deck.Children(func() {
			// Full-width seek bar with time readouts (commits seek on release)
			ui.Row(c).Fill().Gap(8).AlignItems(ui.Center).Children(func() {
				scrubSliderRow(c, "vid-seek", "Video Position", st.Position.Seconds(), st.Duration.Seconds(), 80, 42, deckPal, func(sec float64) {
					a.video.Seek(time.Duration(sec * float64(time.Second)))
				})
			})

			renderLeftTools := func() {
				abLbl := "A-B"
				abActive := st.ABLoopA >= 0
				if st.ABLoopA >= 0 && st.ABLoopB < 0 {
					abLbl = "Set B"
				} else if st.ABLoopB >= 0 {
					abLbl = "A-B On"
				}
				if chipButton(c, "vid-ab", abLbl, abActive, deckPal) {
					a.showVideoOSD(a.video.ToggleABLoop())
				}
				transportIconBtn(c, "vid-snap", cameraIcon, "Snapshot (S)", deckPal, false, 32, 16, a.captureVideoSnapshot)
				transportIconBtn(c, "vid-tracks-btn", captionsIcon, "Tracks & Subtitles", deckPal, !a.cfg.RightHidden && a.rightTab == 6, 32, 16, func() {
					if a.vidFullscreen {
						a.toggleVideoFullscreen()
					}
					a.cfg.RightHidden = false
					a.rightTab = 6
					a.saveSettings()
				})
				transportIconBtn(c, "vid-eq-btn", slidersIcon, "Video & Equalizer", deckPal, !a.cfg.RightHidden && a.rightTab == 7, 32, 16, func() {
					if a.vidFullscreen {
						a.toggleVideoFullscreen()
					}
					a.cfg.RightHidden = false
					a.rightTab = 7
					a.saveSettings()
				})
			}

			renderCenterTransport := func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
					if len(a.vidSiblings) > 1 {
						transportIconBtn(c, "vid-prev-file", prevIcon, "Previous Video", deckPal, false, 30, 15, func() {
							a.defer_(func() { a.stepVideo(-1) })
						})
					}
					if chipButton(c, "vid-rw5", "-5s", false, deckPal) {
						a.video.Seek(max(st.Position-5*time.Second, 0))
					}
					if !compact {
						transportIconBtn(c, "vid-fback", chevronLeftIcon, "Frame Back (,)", deckPal, false, 28, 14, func() {
							a.video.FrameBackStep()
							a.showVideoOSD("Frame Back")
						})
					}
					primaryPlayBtn(c, "vid-play", st.Playing, deckPal, 40, 18, a.video.TogglePlay)
					if !compact {
						transportIconBtn(c, "vid-ffwd", chevronRightIcon, "Frame Step (.)", deckPal, false, 28, 14, func() {
							a.video.FrameStep()
							a.showVideoOSD("Frame Step")
						})
					}
					if chipButton(c, "vid-ff5", "+5s", false, deckPal) {
						a.video.Seek(min(st.Position+5*time.Second, st.Duration))
					}
					if len(a.vidSiblings) > 1 {
						transportIconBtn(c, "vid-next-file", nextIcon, "Next Video", deckPal, false, 30, 15, func() {
							a.defer_(func() { a.stepVideo(1) })
						})
					}
				})
			}

			renderRightTools := func() {
				spdStr := fmt.Sprintf("%gx", st.Speed)
				if chipButton(c, "vid-spd-cycle", spdStr, st.Speed != 1.0, deckPal) {
					a.cycleVideoSpeed(st.Speed)
				}
				volIco := volumeIcon
				if st.Muted {
					volIco = muteIcon
				}
				transportIconBtn(c, "vid-mute", volIco, "Mute (M)", deckPal, st.Muted, 28, 15, func() {
					a.video.SetMuted(!st.Muted)
				})
				if !compact {
					vol := st.Volume
					if ui.Slider(c.Key("vid-vol"), &vol, 0, 1.5).Width(36).Label("Volume").Changed() {
						a.setVideoVolume(vol)
						a.showVideoOSD(fmt.Sprintf("Volume: %d%%", int(vol*100+0.5)))
					}
					if st.Volume > 1.01 {
						ui.Textf(c, "%d%%", int(st.Volume*100+0.5)).FontSize(10).FontWeight(600).TextColor(deckPal.accent).FontFeatures("tnum")
					}
				}
				transportIconBtn(c, "vid-hide", sortDescIcon, "Hide Controls", deckPal, false, 26, 13, func() {
					a.vidControlsHidden = true
					a.vidManualHide = true
				})
				transportIconBtn(c, "vid-full", fullscreenIcon, "Fullscreen (F)", deckPal, a.vidFullscreen, 28, 15, a.toggleVideoFullscreen)
			}

			if compact {
				ui.Column(c).Fill().Gap(6).AlignItems(ui.Center).Children(func() {
					renderCenterTransport()
					ui.Row(c).Gap(6).Wrap().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						renderLeftTools()
						renderRightTools()
					})
				})
			} else {
				ui.Row(c).Fill().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Grow(1).MinWidth(0).Gap(3).AlignItems(ui.Center).Children(renderLeftTools)
					renderCenterTransport()
					ui.Row(c).Grow(1).MinWidth(0).Gap(2).Justify(ui.End).AlignItems(ui.Center).Children(renderRightTools)
				})
			}
		})
	}

	ui.Column(c).Fill().Children(func() {
		stageBg := videoStageBackground(pal, a.vidFullscreen)
		stage := ui.Box(c.Key("vid-stage")).Grow(1).MinHeight(0).Background(stageBg).Center().Clip()
		if a.vidFullscreen && a.vidControlsHidden {
			stage.Cursor(ui.CursorNone)
		}
		stageBnd := stage.Bounds()
		stage.Children(func() {
			a.video.RenderIn(c, stageBnd.W, stageBnd.H)
			if st.Error != "" {
				ui.Text(c, st.Error).FontSize(13).TextColor(ui.Hex("#ff6961")).Padding(12).Radius(8).Background(ui.RGBA(0, 0, 0, 0.78)).Absolute()
			} else if !st.Ready {
				ui.Spinner(c).Absolute()
			}

			if a.vidOSD != "" {
				ui.Box(c.Key("vid-osd")).Absolute().Left(14).Top(14).Padding(6, 12).Radius(8).
					Background(ui.RGBA(12, 13, 18, 0.84)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
					ui.Text(c, a.vidOSD).FontSize(12).FontWeight(600).TextColor(ui.Hex("#F4F6FA")).SingleLine()
				})
			}

			if st.ABLoopA >= 0 {
				abText := fmt.Sprintf("Loop A: %s", formatSeconds(st.ABLoopA))
				if st.ABLoopB >= 0 {
					abText = fmt.Sprintf("A-B Loop: %s - %s", formatSeconds(st.ABLoopA), formatSeconds(st.ABLoopB))
				}
				ui.Box(c.Key("vid-ab-badge")).Absolute().Right(14).Top(14).Padding(5, 10).Radius(7).
					Background(ui.RGBA(12, 13, 18, 0.84)).Border(1, pal.accent.Alpha(0.65)).Children(func() {
					ui.Text(c, abText).FontSize(11).FontWeight(600).TextColor(ui.Hex("#F4F6FA")).FontFeatures("tnum").SingleLine()
				})
			}

			if a.vidControlsHidden && !a.vidFullscreen {
				showBtn := ui.ButtonBase(c.Key("vid-show-ctrls")).Absolute().Right(14).Bottom(14).
					Height(30).Padding(0, 12).Radius(8).Center().
					Background(ui.RGBA(12, 13, 18, 0.84)).Border(1, ui.RGBA(255, 255, 255, 0.18)).
					TextColor(ui.Hex("#F4F6FA")).Label("Show Controls")
				showBtn.Children(func() {
					ui.Text(c, "Show Controls").FontSize(11.5).FontWeight(600)
				})
				if showBtn.Clicked() {
					a.vidControlsHidden = false
					a.vidManualHide = false
					a.vidLastMouseAt = time.Now()
				}
			}

			if a.vidFullscreen && !a.vidControlsHidden {
				fsPal := darkPalette
				fsPal.accent = pal.accent
				fsPal.mono = pal.mono
				renderTransportDeck(&fsPal, true)
			}
		})

		if dropped := stage.DroppedFiles(); len(dropped) > 0 {
			paths := dropped
			a.defer_(func() {
				for _, p := range paths {
					if isSubtitleExt(p) {
						if err := a.video.AddSubtitle(p); err == nil {
							a.showVideoOSD("Subtitle loaded: " + filepath.Base(p))
						}
						return
					}
				}
				_ = a.OpenPath(paths[0])
			})
		}
		if stage.DoubleClicked() {
			a.toggleVideoFullscreen()
		} else if stage.RightClicked() {
			a.openVideoMenuAt(c, stage)
		} else if stage.Clicked() {
			if a.vidMenuOpen {
				a.vidMenuOpen = false
			} else {
				a.video.TogglePlay()
			}
		}

		if a.vidFullscreen || a.vidControlsHidden {
			return
		}
		renderTransportDeck(pal, false)
	})
}

func videoStageBackground(pal *palette, fullscreen bool) ui.Color {
	if fullscreen || pal == nil || pal.dark {
		return ui.Hex("#0e0e12")
	}
	return pal.sidebar
}

func (a *App) videoContextMenu(c *ui.Context, pal *palette) {
	if a.video == nil || a.activeType != model.MediaVideo {
		return
	}
	st := a.video.State()
	t := c.Root().AnimateTo("vid-menu-anim", b2f(a.vidMenuOpen), popupMotion)
	if !a.vidMenuOpen && t <= 0.02 {
		return
	}
	bg := ui.Box(c.Key("vid-ctx-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.Transparent)
	if !a.vidMenuOpen {
		bg.PassThrough()
	} else if bg.Clicked() || bg.RightClicked() {
		a.vidMenuOpen = false
	}

	winW, winH := c.Size()
	const menuW = float32(252)
	const estH = float32(530)
	mx := a.vidMenuX
	my := a.vidMenuY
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
		menu := ui.Column(c.Key("vid-ctx-menu")).Absolute().Left(mx).Top(my).Width(menuW).Padding(6).Gap(2).Radius(10).Background(pal.popover)
		floating(menu, pal)
		animatePopup(menu, t, -4)
		menu.Children(func() {
			playLbl := "Play"
			if st.Playing {
				playLbl = "Pause"
			}
			if ctxMenuItem(c, "vctx-play", playLbl, "Space", pal) {
				a.vidMenuOpen = false
				a.video.TogglePlay()
			}
			if ctxMenuItem(c, "vctx-fstep", "Frame Step Forward", "Period (.)", pal) {
				a.vidMenuOpen = false
				a.video.FrameStep()
				a.showVideoOSD("Frame Step")
			}
			if ctxMenuItem(c, "vctx-fback", "Frame Step Back", "Comma (,)", pal) {
				a.vidMenuOpen = false
				a.video.FrameBackStep()
				a.showVideoOSD("Frame Back")
			}
			abMenuLbl := "Set A-B Loop Point A"
			if st.ABLoopA >= 0 && st.ABLoopB < 0 {
				abMenuLbl = "Set A-B Loop Point B"
			} else if st.ABLoopB >= 0 {
				abMenuLbl = "Clear A-B Loop"
			}
			if ctxMenuItem(c, "vctx-ab", abMenuLbl, "", pal) {
				a.vidMenuOpen = false
				a.showVideoOSD(a.video.ToggleABLoop())
			}

			ui.Box(c).Height(1).Background(pal.divider).Margin(4, 0)

			var audioCnt, subCnt int
			var curAudioLbl, curSubLbl string
			for _, tr := range st.Tracks {
				switch tr.Type {
				case "audio":
					audioCnt++
					if tr.ID == st.AudioID {
						curAudioLbl = tr.Title
						if curAudioLbl == "" {
							curAudioLbl = strings.ToUpper(tr.Lang)
						}
						if curAudioLbl == "" {
							curAudioLbl = fmt.Sprintf("Track %d", tr.ID)
						}
					}
				case "sub":
					subCnt++
					if tr.ID == st.SubID {
						curSubLbl = tr.Title
						if curSubLbl == "" {
							curSubLbl = strings.ToUpper(tr.Lang)
						}
						if curSubLbl == "" {
							curSubLbl = fmt.Sprintf("Track %d", tr.ID)
						}
					}
				}
			}

			audLbl := "Audio: Default"
			if audioCnt > 1 {
				audLbl = "Switch Audio (" + curAudioLbl + ")"
			} else if curAudioLbl != "" {
				audLbl = "Audio: " + curAudioLbl + " (Only 1)"
			}
			if ctxMenuItem(c, "vctx-aud", audLbl, "B", pal) {
				a.vidMenuOpen = false
				if audioCnt > 1 {
					a.showVideoOSD(a.video.CycleAudioTrack())
				} else {
					a.showVideoOSD("Only 1 audio track in file")
				}
			}

			subLbl := "Subtitles: None (Load…)"
			if subCnt > 0 {
				if curSubLbl == "" {
					curSubLbl = "Off"
				}
				subLbl = "Cycle Subtitle (" + curSubLbl + ")"
			}
			if ctxMenuItem(c, "vctx-sub", subLbl, "V", pal) {
				a.vidMenuOpen = false
				if subCnt == 0 {
					a.loadSubtitleDialog()
				} else {
					a.showVideoOSD(a.video.CycleSubtitleTrack())
				}
			}
			if ctxMenuItem(c, "vctx-subload", "Load Subtitle File…", "", pal) {
				a.vidMenuOpen = false
				a.loadSubtitleDialog()
			}

			ui.Box(c).Height(1).Background(pal.divider).Margin(4, 0)

			aspCur := st.Aspect
			if aspCur == "" {
				aspCur = "Auto"
			}
			if ctxMenuItem(c, "vctx-asp", "Aspect Ratio ("+aspCur+")", "A", pal) {
				a.vidMenuOpen = false
				a.showVideoOSD(a.video.CycleAspect())
			}
			if ctxMenuItem(c, "vctx-rot", "Rotate 90°", "R", pal) {
				a.vidMenuOpen = false
				deg := a.video.Rotate90()
				a.showVideoOSD(fmt.Sprintf("Rotate: %d°", deg))
			}
			fitLbl := "Fill Screen (Crop)"
			if st.Panscan > 0.5 {
				fitLbl = "Fit to Screen"
			}
			if ctxMenuItem(c, "vctx-fit", fitLbl, "", pal) {
				a.vidMenuOpen = false
				if st.Panscan > 0.5 {
					a.video.SetPanscan(0)
					a.showVideoOSD("Fit to Screen")
				} else {
					a.video.SetPanscan(1.0)
					a.showVideoOSD("Fill Screen")
				}
			}
			if ctxMenuItem(c, "vctx-snap", "Take Snapshot", "S", pal) {
				a.vidMenuOpen = false
				a.captureVideoSnapshot()
			}

			ui.Box(c).Height(1).Background(pal.divider).Margin(4, 0)

			if ctxMenuItem(c, "vctx-panel", "Tracks, Playlist & EQ", "", pal) {
				a.vidMenuOpen = false
				a.vidFullscreen = false
				if a.win != nil {
					a.win.SetFullScreen(false)
				}
				a.cfg.RightHidden = false
				a.rightTab = 6
				a.saveSettings()
			}
			hideLbl := "Hide Controls"
			if a.vidControlsHidden {
				hideLbl = "Show Controls"
			}
			if ctxMenuItem(c, "vctx-hide", hideLbl, "", pal) {
				a.vidMenuOpen = false
				a.vidControlsHidden = !a.vidControlsHidden
				a.vidManualHide = a.vidControlsHidden
				if !a.vidControlsHidden {
					a.vidLastMouseAt = time.Now()
				}
			}
			fsLbl := "Fullscreen Theater"
			if a.vidFullscreen {
				fsLbl = "Exit Fullscreen"
			}
			if ctxMenuItem(c, "vctx-full", fsLbl, "F", pal) {
				a.vidMenuOpen = false
				a.toggleVideoFullscreen()
			}
		})
	})
}

func transportIconBtn(c *ui.Context, key string, svg *ui.SVG, label string, pal *palette, active bool, sz, icoSz float32, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Size(sz, sz).Radius(8).Center().TextColor(pal.textMuted).Label(label).Tooltip(label)
	if active {
		b.Background(pal.accent.Alpha(0.14)).TextColor(pal.accent)
	} else if b.Pressed() {
		b.Background(pal.rowHover.Alpha(0.16))
	} else if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() { ui.Icon(c, svg).Size(icoSz, icoSz) })
	if b.Clicked() {
		fn()
	}
}

func primaryPlayBtn(c *ui.Context, key string, playing bool, pal *palette, sz, icoSz float32, fn func()) {
	ico := playIcon
	if playing {
		ico = pauseIcon
	}
	pb := ui.ButtonBase(c.Key(key)).Size(sz, sz).Radius(sz/2).Center().
		Background(pal.accent).TextColor(onAccent(pal)).Label("Play/Pause").Tooltip("Play/Pause")
	if pb.Hovered() {
		pb.Background(pal.accent.Mix(onAccent(pal), 0.12))
	}
	pb.Children(func() { ui.Icon(c, ico).Size(icoSz, icoSz) })
	if pb.Clicked() {
		fn()
	}
}

func (a *App) musicView(c *ui.Context, pal *palette) {
	st := a.audio.State()
	winW, _ := c.Size()
	compact := winW > 0 && winW < mobileBreakpoint

	if len(st.Queue) == 0 && !st.Active {
		ui.Box(c).Fill().Center().Padding(24).Children(func() {
			ui.Column(c).MaxWidth(360).Gap(12).AlignItems(ui.Center).Children(func() {
				a.musicCoverBox(c, "", 88, 10, pal)
				ui.Text(c, "No Music Loaded").FontSize(16).FontWeight(600).TextColor(pal.text)
				ui.Text(c, "Open an audio file or browse a folder of tracks to start listening.").
					FontSize(12.5).TextColor(pal.textMuted)
				ui.Row(c).Gap(8).Padding(4, 0, 0, 0).Children(func() {
					if actionButton(c, "mus-empty-file", "Open File…", true, pal) {
						a.openDialogFile()
					}
					if actionButton(c, "mus-empty-dir", "Open Folder…", false, pal) {
						a.openDialogFolder()
					}
				})
			})
		})
		return
	}

	title := st.Track.Title
	if title == "" {
		title = "No Track Loaded"
	}
	extLabel := strings.ToUpper(strings.TrimPrefix(filepath.Ext(st.Track.Path), "."))
	if extLabel == "" {
		extLabel = "AUDIO"
	}
	folderName := filepath.Base(filepath.Dir(st.Track.Path))
	var metaParts []string
	metaParts = append(metaParts, extLabel)
	if st.Track.Artist != "" {
		metaParts = append(metaParts, st.Track.Artist)
	} else if folderName != "" && folderName != "." {
		metaParts = append(metaParts, folderName)
	}
	if st.Track.Album != "" {
		metaParts = append(metaParts, st.Track.Album)
	}
	if st.Duration > 0 {
		metaParts = append(metaParts, formatDuration(st.Duration))
	}
	subLine := strings.Join(metaParts, ", ")

	ui.Column(c).Fill().Children(func() {
		if st.LastError != "" {
			ui.Text(c, st.LastError).FontSize(12.5).TextColor(pal.danger).Padding(10, 16).Background(pal.dangerSoft)
		}

		// Full-bleed Now Playing Control Deck (native to Ploration edge-to-edge workspace)
		hdrPad := float32(16)
		artSz := float32(76)
		if compact {
			hdrPad = 12
			artSz = 60
		}
		ui.Column(c).Shrink(0).Padding(14, hdrPad, 12, hdrPad).Gap(10).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
			ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
				a.musicCoverBox(c, st.Track.Path, artSz, 8, pal)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, title).FontSize(16).FontWeight(700).TextColor(pal.text).SingleLine().Ellipsis("…")
					ui.Text(c, subLine).FontSize(12).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
				})
			})

			// Full-width seek bar (commits seek on release to avoid audio stutter)
			ui.Row(c).Fill().Gap(8).AlignItems(ui.Center).Children(func() {
				scrubSliderRow(c, "mus-seek", "Track Position", st.Position.Seconds(), st.Duration.Seconds(), 80, 38, pal, func(sec float64) {
					a.audio.Seek(time.Duration(sec * float64(time.Second)))
				})
			})

			// Unified centered transport row (enlarged buttons, geometrically centered)
			renderMainControls := func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
					if len(st.Queue) > 1 {
						transportIconBtn(c, "mus-shuf", shuffleIcon, "Shuffle", pal, st.Shuffle, 34, 17, func() {
							a.audio.SetShuffle(!st.Shuffle)
							a.saveSettings()
						})
						transportIconBtn(c, "mus-prev", prevIcon, "Previous", pal, false, 34, 17, func() { _ = a.audio.Prev() })
					}

					primaryPlayBtn(c, "mus-play", st.Playing, pal, 42, 19, a.audio.TogglePlay)

					if len(st.Queue) > 1 {
						transportIconBtn(c, "mus-next", nextIcon, "Next", pal, false, 34, 17, func() { _ = a.audio.Next() })
					} else {
						if chipButton(c, "mus-rw10", "-10s", false, pal) {
							a.audio.Seek(max(st.Position-10*time.Second, 0))
						}
						if chipButton(c, "mus-ff10", "+10s", false, pal) {
							a.audio.Seek(min(st.Position+10*time.Second, st.Duration))
						}
					}

					transportIconBtn(c, "mus-rep", repeatIcon, "Repeat: "+string(st.Repeat), pal, st.Repeat != model.RepeatOff, 34, 17, func() {
						a.audio.CycleRepeat()
						a.saveSettings()
					})
					if st.Repeat == model.RepeatOne {
						ui.Text(c, "1").FontSize(11).FontWeight(700).TextColor(pal.accent)
					}
				})
			}

			renderRightControls := func() {
				if chipButton(c, "mus-spd-cycle", fmt.Sprintf("%.2gx", st.Speed), st.Speed != 1.0, pal) {
					a.cycleAudioSpeed(st.Speed)
				}
				volIco := volumeIcon
				if st.Muted {
					volIco = muteIcon
				}
				transportIconBtn(c, "mus-mute", volIco, "Mute", pal, st.Muted, 32, 16, func() { a.audio.SetMuted(!st.Muted) })
				if !compact {
					vol := st.Volume
					if ui.Slider(c.Key("mus-vol"), &vol, 0, 1).Width(78).Label("Music Volume").Changed() {
						a.audio.SetVolume(vol)
						a.saveSettings()
					}
				}
			}

			if compact {
				ui.Column(c).Fill().Gap(6).AlignItems(ui.Center).Children(func() {
					renderMainControls()
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(renderRightControls)
				})
			} else {
				ui.Row(c).Fill().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Grow(1).MinWidth(0)
					renderMainControls()
					ui.Row(c).Grow(1).MinWidth(0).Gap(6).Justify(ui.End).AlignItems(ui.Center).Children(renderRightControls)
				})
			}
		})

		// Single-track file details vs Multi-track folder list
		if len(st.Queue) <= 1 {
			ui.Scroll(c.Key("music-scroll")).Grow(1).MinHeight(0).Padding(16, hdrPad).Children(func() {
				ui.Column(c).MaxWidth(560).Gap(2).Children(func() {
					ui.Text(c, "UP NEXT (1)").FontSize(11).FontWeight(600).TextColor(pal.textFaint).Padding(0, 0, 8, 0)
					propRow(c, "File", filepath.Base(st.Track.Path), pal)
					propRow(c, "Folder", filepath.Dir(st.Track.Path), pal)
					propRow(c, "Format", extLabel+" Audio", pal)
					if st.Track.Artist != "" {
						propRow(c, "Artist", st.Track.Artist, pal)
					}
					if st.Track.Album != "" {
						propRow(c, "Album", st.Track.Album, pal)
					}
					if info, err := os.Stat(st.Track.Path); err == nil {
						propRow(c, "Size", explorer.FormatSize(info.Size()), pal)
					}
				})
			})
			return
		}

		// Multi-track folder toolbar + full-bleed tracklist table
		qFilter := strings.ToLower(strings.TrimSpace(a.musicFilter))
		type filteredTrack struct {
			idx  int
			item model.QueueItem
		}
		var tracks []filteredTrack
		for i, q := range st.Queue {
			if qFilter == "" ||
				strings.Contains(strings.ToLower(q.Title), qFilter) ||
				strings.Contains(strings.ToLower(q.Artist), qFilter) ||
				strings.Contains(strings.ToLower(q.Album), qFilter) {
				tracks = append(tracks, filteredTrack{idx: i, item: q})
			}
		}

		ui.Row(c).Height(40).Shrink(0).Padding(0, hdrPad).Gap(10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
			ui.Textf(c, "UP NEXT (%d)", len(st.Queue)).FontSize(11).FontWeight(600).TextColor(pal.textFaint)
			if qFilter != "" {
				ui.Textf(c, "(%d shown)", len(tracks)).FontSize(11).TextColor(pal.textMuted)
			}
			ui.Spacer(c)
			filterW := float32(210)
			if compact {
				filterW = 150
			}
			ui.Row(c).Width(filterW).Height(28).Padding(0, 8).Gap(6).Radius(7).AlignItems(ui.Center).
				Background(pal.controlHover).Border(1, pal.divider).Children(func() {
				ui.Icon(c, searchIcon).Size(13, 13).TextColor(pal.textMuted).Shrink(0)
				ui.TextInputBase(c.Key("mus-filter"), &a.musicFilter).Placeholder("Filter tracks…").
					Label("Filter tracks").Grow(1).MinWidth(0).FontSize(12)
			})
		})

		if !compact {
			ui.Row(c).Height(28).Shrink(0).Padding(0, hdrPad).Gap(10).AlignItems(ui.Center).
				Background(pal.controlHover).BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
				ui.Text(c, "#").Width(24).FontSize(11).FontWeight(600).TextColor(pal.textFaint)
				ui.Text(c, "TITLE").Grow(1).MinWidth(0).FontSize(11).FontWeight(600).TextColor(pal.textFaint)
				ui.Text(c, "ARTIST").Width(160).Shrink(0).FontSize(11).FontWeight(600).TextColor(pal.textFaint)
				ui.Text(c, "DURATION").Width(60).Shrink(0).FontSize(11).FontWeight(600).TextColor(pal.textFaint)
			})
		}

		ui.Scroll(c.Key("music-scroll")).Grow(1).MinHeight(0).Padding(4, hdrPad).Children(func() {
			if len(tracks) == 0 {
				ui.Row(c).Padding(18, 4).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Textf(c, "No tracks match %q", a.musicFilter).FontSize(12.5).TextColor(pal.textMuted)
					if actionButton(c, "mus-filter-clr", "Clear", false, pal) {
						a.musicFilter = ""
					}
				})
				return
			}

			rowH := float32(42)
			if compact {
				rowH = 48
			}
			for _, ft := range tracks {
				idx := ft.idx
				q := ft.item
				cur := idx == st.Index
				r := ui.Row(c.Key(fmt.Sprintf("mus-q-%d", idx))).Height(rowH).Padding(0, 8).Gap(10).Radius(6).AlignItems(ui.Center)
				if cur {
					r.Background(pal.accent.Alpha(0.12))
				} else if r.Hovered() {
					r.Background(pal.rowHover)
				}
				r.Children(func() {
					ui.Box(c).Width(24).Shrink(0).Center().Children(func() {
						if cur {
							ui.Icon(c, playIcon).Size(12, 12).TextColor(pal.accent)
						} else {
							ui.Textf(c, "%d", idx+1).FontSize(11.5).TextColor(pal.textFaint).FontFeatures("tnum")
						}
					})
					a.musicCoverBox(c, q.Path, 28, 5, pal)
					titleCol := pal.text
					if cur {
						titleCol = pal.accent
					}
					if compact {
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, q.Title).FontSize(12.5).FontWeight(500).TextColor(titleCol).SingleLine().Ellipsis("…")
							ui.Text(c, a.trackArtistOrFolder(q)).FontSize(11).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
						})
					} else {
						ui.Text(c, q.Title).FontSize(12.5).FontWeight(500).TextColor(titleCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						ui.Text(c, a.trackArtistOrFolder(q)).Width(160).Shrink(0).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
					}
					durStr := "-"
					if q.Duration > 0 {
						durStr = formatSeconds(q.Duration)
					}
					ui.Text(c, durStr).Width(60).Shrink(0).FontSize(11.5).TextColor(pal.textMuted).FontFeatures("tnum")
				})
				if r.Clicked() {
					a.defer_(func() { _ = a.audio.PlayIndex(idx, false) })
				}
			}
		})
	})
}

func (a *App) musicCoverBox(c *ui.Context, path string, size, radius float32, pal *palette) {
	box := ui.Box(c).Size(size, size).Radius(radius).Shrink(0).Center().
		Background(pal.chip).Border(1, pal.divider).Clip()
	box.Children(func() {
		if bmp := a.musicCoverFor(path); bmp != nil {
			ui.Image(c, bmp).Fill().Fit(ui.Cover)
			return
		}
		if fallback := defaultAlbumBitmap(); fallback != nil {
			ui.Image(c, fallback).Fill().Fit(ui.Cover)
			return
		}
		icoSz := max(size*0.42, 14)
		ui.Icon(c, musicIcon).Size(icoSz, icoSz).TextColor(mediaAccent(model.MediaMusic, pal))
	})
}

func (a *App) trackArtistOrFolder(t model.QueueItem) string {
	if t.Artist != "" {
		return t.Artist
	}
	if t.Path != "" {
		return filepath.Base(filepath.Dir(t.Path))
	}
	return "Unknown Artist"
}

func (a *App) cycleAudioSpeed(cur float64) {
	speeds := []float64{0.75, 1.0, 1.25, 1.5, 2.0}
	next := 1.0
	for i, sp := range speeds {
		if cur == sp {
			next = speeds[(i+1)%len(speeds)]
			break
		}
	}
	a.audio.SetSpeed(next)
	a.saveSettings()
}

func (a *App) miniPlayerBar(c *ui.Context, pal *palette, st audioplayer.State) {
	winW, _ := c.Size()
	compact := winW > 0 && winW < mobileBreakpoint

	if compact {
		ui.Row(c.Key("mini-player")).Height(56).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
			Background(pal.card).BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
			a.musicCoverBox(c, st.Track.Path, 38, 6, pal)
			titleBtn := ui.ButtonBase(c.Key("mini-jump")).Grow(1).MinWidth(0).Justify(ui.Start).AlignItems(ui.Center).Label("Open Music Player")
			titleBtn.Children(func() {
				ui.Column(c).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, st.Track.Title).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…")
					ui.Text(c, a.trackArtistOrFolder(st.Track)).FontSize(11).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
				})
			})
			if titleBtn.Clicked() && a.activeType != model.MediaMusic {
				a.defer_(func() {
					a.SwitchSuiteMode(model.ModeWave)
				})
			}
			iconButton(c, "mini-prev", prevIcon, "Previous", pal, false, func() { _ = a.audio.Prev() })
			ico := playIcon
			if st.Playing {
				ico = pauseIcon
			}
			iconButton(c, "mini-play", ico, "Play/Pause", pal, st.Playing, a.audio.TogglePlay)
			iconButton(c, "mini-next", nextIcon, "Next", pal, false, func() { _ = a.audio.Next() })
			iconButton(c, "mini-close", closeIcon, "Close Mini Player", pal, false, func() {
				a.audio.Stop()
				a.audioMiniShown = false
			})
		})
		return
	}

	ui.Row(c.Key("mini-player")).Height(68).Shrink(0).Padding(0, 12).Gap(10).AlignItems(ui.Center).
		Background(pal.card).BorderWidth(1, 0, 0, 0).BorderColor(pal.divider).Children(func() {
		// Left: Cover + Track Title/Artist
		ui.Row(c).Grow(1).MinWidth(120).MaxWidth(210).Gap(8).AlignItems(ui.Center).Children(func() {
			a.musicCoverBox(c, st.Track.Path, 42, 7, pal)
			titleBtn := ui.ButtonBase(c.Key("mini-jump")).Grow(1).MinWidth(0).Justify(ui.Start).AlignItems(ui.Center).Label("Open Music Player")
			titleBtn.Children(func() {
				ui.Column(c).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, st.Track.Title).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…")
					ui.Text(c, a.trackArtistOrFolder(st.Track)).FontSize(11).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
				})
			})
			if titleBtn.Clicked() && a.activeType != model.MediaMusic {
				a.defer_(func() {
					a.SwitchSuiteMode(model.ModeWave)
				})
			}
		})

		// Center: Transport Controls + Interactive Seek Bar
		ui.Column(c).Grow(2).MinWidth(180).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				iconButton(c, "mus-shuf", shuffleIcon, "Shuffle", pal, st.Shuffle, func() {
					a.audio.SetShuffle(!st.Shuffle)
					a.saveSettings()
				})
				iconButton(c, "mus-prev", prevIcon, "Previous", pal, false, func() { _ = a.audio.Prev() })

				playIco := playIcon
				if st.Playing {
					playIco = pauseIcon
				}
				pb := ui.ButtonBase(c.Key("mus-play")).Size(32, 32).Radius(16).Center().
					Background(pal.accent).TextColor(onAccent(pal)).Label("Play/Pause").Tooltip("Play/Pause")
				if pb.Hovered() {
					pb.Background(pal.accent.Mix(onAccent(pal), 0.12))
				}
				pb.Children(func() { ui.Icon(c, playIco).Size(15, 15) })
				if pb.Clicked() {
					a.audio.TogglePlay()
				}

				iconButton(c, "mus-next", nextIcon, "Next", pal, false, func() { _ = a.audio.Next() })
				repLbl := "Repeat: " + string(st.Repeat)
				iconButton(c, "mus-rep", repeatIcon, repLbl, pal, st.Repeat != model.RepeatOff, func() {
					a.audio.CycleRepeat()
					a.saveSettings()
				})
				if st.Repeat == model.RepeatOne {
					ui.Text(c, "1").FontSize(10).FontWeight(700).TextColor(pal.accent)
				}
			})
			ui.Row(c).Fill().MaxWidth(480).Gap(6).AlignItems(ui.Center).Children(func() {
				scrubSliderRow(c, "mini-seek", "Track Position", st.Position.Seconds(), st.Duration.Seconds(), 60, 36, pal, func(sec float64) {
					a.audio.Seek(time.Duration(sec * float64(time.Second)))
				})
			})
		})

		// Right: Speed + Volume + Queue Toggle
		ui.Row(c).Shrink(0).Gap(4).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if chipButton(c, "mus-spd-cycle", fmt.Sprintf("%.2gx", st.Speed), st.Speed != 1.0, pal) {
				a.cycleAudioSpeed(st.Speed)
			}
			volIco := volumeIcon
			if st.Muted {
				volIco = muteIcon
			}
			iconButton(c, "mus-mute", volIco, "Mute", pal, st.Muted, func() { a.audio.SetMuted(!st.Muted) })
			vol := st.Volume
			if ui.Slider(c.Key("mus-vol"), &vol, 0, 1).Width(56).Label("Music Volume").Changed() {
				a.audio.SetVolume(vol)
				a.saveSettings()
			}
			iconButton(c, "mus-qbtn", listViewIcon, "Toggle Queue Panel", pal, !a.cfg.RightHidden && a.rightTab == 3, func() {
				if a.cfg.RightHidden {
					a.cfg.RightHidden = false
				}
				a.rightTab = 3
				a.saveSettings()
			})
			iconButton(c, "mini-close", closeIcon, "Close Mini Player", pal, false, func() {
				a.audio.Stop()
				a.audioMiniShown = false
			})
		})
	})
}

func (a *App) wordView(c *ui.Context, pal *palette) {
	if a.wordLoading {
		ui.Column(c).Fill().Center().Gap(10).Padding(24).Children(func() {
			ui.Spinner(c)
			ui.Text(c, "Preparing Word preview…").FontSize(13).TextColor(pal.textMuted)
		})
		return
	}
	if a.wordMissingCLI {
		ui.Column(c).Fill().Center().Padding(24).Children(func() {
			ui.Column(c).MaxWidth(440).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, wordIcon).Size(32, 32).TextColor(pal.textFaint)
				ui.Text(c, "Word preview engine not installed").FontSize(15.5).FontWeight(600).TextColor(pal.text)
				ui.Text(c, "Ploration uses wordcraft-cli on demand to render .docx, .doc, .odt, and .rtf previews cleanly without bundling an office suite. Install wordcraft-cli in your PATH, then retry.").
					FontSize(12.5).TextColor(pal.textMuted)
				ui.Row(c).Gap(12).Padding(6, 0, 0, 0).Children(func() {
					if actionButton(c, "word-retry", "Retry", true, pal) {
						p := a.activePath
						a.defer_(func() { _ = a.openMediaFile(p) })
					}
					if a.suiteMode != model.ModeFiles {
						if actionButton(c, "word-back-lib", "Back to Library", false, pal) {
							a.defer_(func() { a.clearActiveMediaForModeHome() })
						}
					}
				})
			})
		})
		return
	}
	a.pdfView(c, pal)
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
				ui.Text(c, "- "+ch.Title).FontSize(12).TextColor(fg).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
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
			ui.Textf(c, "%dx%d, %s", a.imgW, a.imgH, a.imgFormat).FontSize(12).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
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

func (a *App) textView(c *ui.Context, pal *palette) {
	if a.textDoc == nil {
		return
	}
	doc := a.textDoc
	bg, fg, muted := readerSurfaceColors(a.cfg.ReaderTheme, pal)
	isDarkSurface := a.cfg.ReaderTheme == model.ReaderDark || (a.cfg.ReaderTheme != model.ReaderLight && a.cfg.ReaderTheme != model.ReaderSepia && pal.dark)
	fs := min(max(a.cfg.ReaderFontSize-2, 11.5), 22)
	lineCount := len(doc.Lines)
	digits := len(fmt.Sprintf("%d", max(lineCount, 1)))
	gutterW := max(34, float32(digits)*8.5+14)

	activeMatchLine := -1
	if len(a.searchMatches) > 0 && a.searchIdx >= 0 && a.searchIdx < len(a.searchMatches) {
		activeMatchLine = a.searchMatches[a.searchIdx].Page
	}

	ui.Column(c).Fill().Background(bg).Children(func() {
		// Compact toolbar strip
		ui.Row(c).Height(38).Shrink(0).Padding(0, 12).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.divider).Children(func() {
			ui.Box(c).Padding(2, 7).Radius(4).Background(pal.chip).Children(func() {
				ui.Text(c, strings.ToUpper(doc.Language)).FontSize(10.5).FontWeight(700).TextColor(pal.accent).SingleLine()
			})
			meta := fmt.Sprintf("%d lines, %s", lineCount, formatSize(doc.TotalBytes))
			if doc.Truncated {
				meta += " (preview capped at 8 MB)"
			}
			ui.Text(c, meta).FontSize(11.5).TextColor(muted).FontFeatures("tnum").SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			if a.textReadOnly {
				ui.Box(c).Padding(2, 6).Radius(4).Background(pal.chip).Children(func() {
					ui.Text(c, "Read-only").FontSize(10.5).FontWeight(600).TextColor(muted).SingleLine()
				})
			} else if a.textDirty {
				ui.Box(c).Padding(2, 6).Radius(4).Background(pal.accent.Alpha(0.14)).Children(func() {
					ui.Text(c, "Modified").FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine()
				})
			}
			ui.Spacer(c)
			if !a.textReadOnly {
				editLbl := "Edit"
				if a.textEditMode {
					editLbl = "View"
				}
				if chipButton(c, "txt-edit", editLbl, a.textEditMode, pal) {
					a.toggleTextEditMode()
				}
				if a.textEditMode || a.textDirty {
					if chipButton(c, "txt-save", "Save", a.textDirty, pal) {
						_ = a.saveTextFile()
					}
				}
				if a.textDirty {
					if chipButton(c, "txt-revert", "Revert", false, pal) {
						a.revertTextEdits()
					}
				}
			}
			if !a.textEditMode {
				if chipButton(c, "txt-lineno", "Line #", !a.textHideLineNo, pal) {
					a.textHideLineNo = !a.textHideLineNo
				}
			}
			if chipButton(c, "txt-wrap", "Wrap", a.textWrap, pal) {
				a.textWrap = !a.textWrap
			}
			if chipButton(c, "txt-copy", "Copy", false, pal) {
				if a.textEditMode {
					mygo.Clipboard.WriteText(a.textEditBuf.String())
				} else {
					mygo.Clipboard.WriteText(doc.Raw)
				}
				a.toast("Copied source text")
			}
		})

		if a.textEditMode {
			ed := ui.TextAreaBufferBase(c.Key("txt-editor"), &a.textEditBuf).
				Font("monospace").FontSize(fs).LineHeight(1.45).TextColor(fg).
				FillWidth().Grow(1).MinHeight(0).Padding(12, 16).Background(bg)
			if a.textWrap {
				ed.Wrap()
			} else {
				ed.NoWrap()
			}
			if a.textFocusPending {
				ed.AutoFocus()
				a.textFocusPending = false
			}
			if ed.Changed() {
				a.textDirty = a.textEditBuf.String() != doc.Raw
			}
			return
		}

		if lineCount == 0 {
			ui.Box(c).Grow(1).Center().Children(func() {
				ui.Text(c, "This file is empty.").FontSize(13).TextColor(muted)
			})
			return
		}

		// Keep ListState.Selected nil so mygo does not paint opaque blue behind syntax-highlighted text.
		a.textList.Selected = nil
		ui.List(c.Key("txt-lines"), &a.textList, lineCount).Grow(1).MinHeight(0).FillWidth().Padding(8, 12).
			Rows(func(row ui.ListRow) {
				rc := row.Context
				idx := row.Index
				line := doc.Lines[idx]
				isSelected := a.textSelLine == idx
				isActiveMatch := idx == activeMatchLine
				isSearchMatch := a.textMatchLines != nil && a.textMatchLines[idx]

				r := ui.Row(rc).FillWidth().Padding(2, 8).Gap(10).Radius(4).AlignItems(ui.Start)
				switch {
				case isSelected:
					r.Background(pal.accent.Alpha(0.14))
				case isActiveMatch:
					r.Background(ui.RGBA(249, 115, 22, 0.22))
				case isSearchMatch:
					r.Background(ui.RGBA(251, 146, 60, 0.12))
				case row.Hovered():
					r.Background(pal.rowHover.Alpha(0.55))
				}
				r.Children(func() {
					if !a.textHideLineNo {
						ui.Row(rc).Width(gutterW).Shrink(0).Justify(ui.End).Padding(0, 6, 0, 0).
							BorderWidth(0, 1, 0, 0).BorderColor(pal.divider.Alpha(0.45)).Children(func() {
							numCol := muted.Alpha(0.75)
							if isSelected || isActiveMatch {
								numCol = pal.accent
							}
							ui.Textf(rc, "%d", idx+1).Font("monospace").FontSize(fs - 1).FontFeatures("tnum").
								TextColor(numCol).SingleLine()
						})
					}
					if line == "" {
						ui.Text(rc, " ").Font("monospace").FontSize(fs).Grow(1).MinWidth(0)
						return
					}
					toks := textdoc.TokenizeLine(doc.Language, line)
					spans := make([]ui.Span, len(toks))
					for ti, tok := range toks {
						spans[ti] = ui.Span{
							Text:   tok.Text,
							Color:  textTokenColor(tok.Kind, fg, muted, isDarkSurface, pal),
							Italic: tok.Kind == textdoc.SpanComment,
						}
					}
					rt := ui.RichText(rc, spans...).Font("monospace").FontSize(fs).Grow(1).MinWidth(0)
					if !a.textWrap {
						rt.SingleLine()
					}
				})
				if r.Clicked() {
					a.textSelLine = idx
				}
			})
	})
}

func textTokenColor(kind textdoc.SpanKind, fg, muted ui.Color, dark bool, pal *palette) ui.Color {
	switch kind {
	case textdoc.SpanKeyword:
		if dark {
			return ui.Hex("#c084fc")
		}
		return ui.Hex("#7c3aed")
	case textdoc.SpanType:
		if dark {
			return ui.Hex("#38bdf8")
		}
		return ui.Hex("#0369a1")
	case textdoc.SpanString:
		if dark {
			return ui.Hex("#4ade80")
		}
		return ui.Hex("#15803d")
	case textdoc.SpanNumber:
		if dark {
			return ui.Hex("#fbbf24")
		}
		return ui.Hex("#b45309")
	case textdoc.SpanComment:
		return muted.Alpha(0.85)
	default:
		return fg
	}
}


