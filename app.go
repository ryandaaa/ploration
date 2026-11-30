package main

import (
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	mdview "github.com/egoist/mygo/ui/markdown"

	"wannawave/internal/audioplayer"
	"wannawave/internal/epub"
	wwmd "wannawave/internal/markdown"
	"wannawave/internal/model"
	"wannawave/internal/pdf"
	"wannawave/internal/store"
	"wannawave/internal/videoplayer"
)

const (
	defaultSidebarW = 248
	minSidebarW     = 190
	maxSidebarW     = 360
	defaultRightW   = 320
	minRightW       = 240
	maxRightW       = 420
	mobileBreakpoint = 720
)

type App struct {
	win   *mygo.Window
	store *store.Store
	audio *audioplayer.Manager
	cfg   model.AppSettings

	// Headless / test hook overrides
	headlessAudio bool
	pendingToast  string

	// Layout & chrome
	sideDrag    float32
	rightDrag   float32
	rightTab    int // 0: Outline, 1: Bookmarks, 2: Notes, 3: Queue
	mobileLeft  bool
	mobileRight bool
	paletteOpen bool
	paletteQ    string
	settingsOpen bool
	zoomInput    string
	zoomErr      string
	aboutToQuit  bool

	// Navigation / Library
	recents     []model.RecentItem
	filterType  model.MediaType
	folderPath  string
	folderFiles []model.RecentItem

	// Active viewer state
	activeType  model.MediaType
	activePath  string
	activeTitle string
	loadErr     string

	// Video state
	video *videoplayer.Player

	// PDF state
	pdfDoc      *pdf.Document
	pdfPage     int
	pdfZoom     float64
	pdfBitmap   *ui.Bitmap
	pdfBmpPage  int
	pdfBmpWidth int
	pdfLoading  bool
	pdfScroll   ui.ScrollState
	pdfSelStart int
	pdfSelLen   int
	pdfSelQuote string
	pdfSelRects []model.HighlightRect

	// Markdown state
	mdDoc     *wwmd.Document
	mdOpts    mdview.Options
	mdScroll  ui.ScrollState
	mdImages  map[string]ui.ImageSource
	mdImgMu   sync.Mutex

	// EPUB state
	epubBook      *epub.Book
	epubChapter   int
	epubScroll    ui.ScrollState
	epubImages    map[string]*ui.Bitmap
	epubSelStart  int
	epubSelLen    int
	epubSelQuote  string

	// Image viewer state
	imgRaw      image.Image
	imgBmp      *ui.Bitmap
	imgW        int
	imgH        int
	imgFormat   string
	imgZoom     float64
	imgFit      bool
	imgRot      int
	imgScroll   ui.ScrollState
	imgSiblings []string
	imgIdx      int

	// Power Reader state (active file)
	toc           []model.TOCItem
	bookmarks     []model.Bookmark
	highlights    []model.Highlight
	notes         []model.Note
	hlColor       string
	noteTitleBuf     string
	noteBodyBuf      string
	noteEditingID    int64
	noteInputFocused bool

	// In-document search
	searchOpen    bool
	searchQ       string
	lastSearchQ   string
	searchMatches []model.SearchMatch
	searchIdx     int

	// File Explorer state
	exp *ExplorerState

	// Deferred callbacks executed after UI frame
	later     []func()
	pendingUI []func()
	mu        sync.Mutex
}

func newApp(dbPath string) (*App, error) {
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}
	cfg, err := st.LoadSettings()
	if err != nil {
		cfg = model.DefaultSettings()
	}
	setActiveWash(cfg.Wash)

	a := &App{
		store:      st,
		cfg:        cfg,
		zoomInput:  fmt.Sprintf("%d", int(max(cfg.UIZoom, 0.75)*100+0.5)),
		pdfZoom:    1.0,
		pdfBmpPage: -1,
		hlColor:    "yellow",
		mdImages:   map[string]ui.ImageSource{},
		epubImages: map[string]*ui.Bitmap{},
	}
	a.audio = audioplayer.NewManager(func() {
		a.runOnUI(func() {
			st := a.audio.State()
			if st.Track.Path != "" && st.Active {
				_ = a.store.UpsertRecent(model.RecentItem{
					Path:      st.Track.Path,
					Title:     st.Track.Title,
					MediaType: model.MediaMusic,
					Position:  st.Position.Seconds(),
					Duration:  st.Duration.Seconds(),
				})
				a.refreshRecents()
			}
		})
	})
	a.audio.SetVolume(cfg.MusicVolume)
	a.audio.SetSpeed(cfg.PlaybackSpeed)
	a.audio.SetShuffle(cfg.Shuffle)
	a.audio.SetRepeat(cfg.Repeat)

	if q, err := st.LoadQueue(); err == nil && len(q) > 0 {
		_ = a.audio.LoadQueue(q, 0, true)
	}
	a.refreshRecents()
	if cfg.LastFolder != "" {
		a.scanFolderFiles(cfg.LastFolder)
	}
	a.initExplorer()
	return a, nil
}

func (a *App) Close() {
	a.saveProgress()
	a.saveSettings()
	a.closeActiveMedia()
	if a.audio != nil {
		q := a.audio.State().Queue
		if len(q) > 0 {
			_ = a.store.SaveQueue(q)
		}
		a.audio.Close()
	}
	if a.store != nil {
		_ = a.store.Close()
	}
}

func (a *App) runOnUI(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	a.mu.Lock()
	a.pendingUI = append(a.pendingUI, fn)
	a.mu.Unlock()
}

func (a *App) drainPendingUI() {
	a.mu.Lock()
	if len(a.pendingUI) == 0 {
		a.mu.Unlock()
		return
	}
	fns := a.pendingUI
	a.pendingUI = nil
	a.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (a *App) defer_(fn func()) {
	a.later = append(a.later, fn)
}

func (a *App) toast(msg string) {
	a.pendingToast = msg
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) saveSettings() {
	if a.store == nil {
		return
	}
	st := a.audio.State()
	a.cfg.MusicVolume = st.Volume
	a.cfg.PlaybackSpeed = st.Speed
	a.cfg.Shuffle = st.Shuffle
	a.cfg.Repeat = st.Repeat
	_ = a.store.SaveSettings(a.cfg)
}

func (a *App) refreshRecents() {
	if a.store == nil {
		return
	}
	items, err := a.store.ListRecents(a.filterType, "", 200)
	if err == nil {
		a.recents = items
	}
}

func (a *App) setWash(w string) {
	a.cfg.Wash = w
	setActiveWash(w)
	a.saveSettings()
}

func (a *App) setAppearance(mode string) {
	a.cfg.Appearance = mode
	if a.win != nil {
		mygo.Theme.SetSource(mygo.ThemeSource(mode))
	}
	a.saveSettings()
}

func (a *App) effectiveUIZoom() float32 {
	z := a.cfg.UIZoom
	if z <= 0 {
		return 1.0
	}
	return min(max(z, 0.75), 2.50)
}

func (a *App) setUIZoom(z float32) {
	clamped := min(max(z, 0.75), 2.50)
	// Snap cleanly to whole percentage points to avoid floating point noise in labels/JSON.
	pct := int(clamped*100 + 0.5)
	a.cfg.UIZoom = float32(pct) / 100.0
	a.zoomInput = fmt.Sprintf("%d", pct)
	a.zoomErr = ""
	a.saveSettings()
	a.toast(fmt.Sprintf("UI Zoom: %d%%", pct))
}

func (a *App) stepUIZoom(delta float32) {
	a.setUIZoom(a.effectiveUIZoom() + delta)
}

func (a *App) applyCustomZoomInput() {
	raw := strings.TrimSpace(strings.TrimSuffix(a.zoomInput, "%"))
	var pct int
	var tail string
	n, err := fmt.Sscanf(raw, "%d%s", &pct, &tail)
	if err != nil && n == 0 || n > 1 || pct < 75 || pct > 250 {
		a.zoomErr = "Enter a whole number between 75 and 250."
		return
	}
	a.setUIZoom(float32(pct) / 100.0)
}

func (a *App) setReaderTheme(rt model.ReaderTheme) {
	a.cfg.ReaderTheme = rt
	a.saveSettings()
}

func (a *App) adjustFontSize(delta float32) {
	a.cfg.ReaderFontSize = min(max(a.cfg.ReaderFontSize+delta, 12), 28)
	a.saveSettings()
}

func (a *App) toggleSidebar() {
	a.cfg.SidebarHidden = !a.cfg.SidebarHidden
	a.saveSettings()
}

func (a *App) toggleRightSidebar() {
	a.cfg.RightHidden = !a.cfg.RightHidden
	a.saveSettings()
}

func (a *App) closeActiveMedia() {
	if a.video != nil {
		a.video.Close()
		a.video = nil
	}
	if a.pdfDoc != nil {
		a.pdfDoc.Close()
		a.pdfDoc = nil
	}
	a.pdfBitmap = nil
	a.pdfBmpPage = -1
	a.pdfSelStart, a.pdfSelLen, a.pdfSelQuote, a.pdfSelRects = 0, 0, "", nil

	a.mdDoc = nil
	a.mdImgMu.Lock()
	a.mdImages = map[string]ui.ImageSource{}
	a.mdImgMu.Unlock()

	a.epubBook = nil
	a.epubImages = map[string]*ui.Bitmap{}
	a.epubSelStart, a.epubSelLen, a.epubSelQuote = 0, 0, ""

	a.imgRaw = nil
	a.imgBmp = nil
	a.imgW, a.imgH = 0, 0
	a.imgFormat = ""
	a.imgRot = 0
	a.imgSiblings = nil
	a.imgIdx = 0

	a.toc = nil
	a.searchMatches = nil
	a.searchQ = ""
	a.lastSearchQ = ""
	a.searchIdx = 0
}

func (a *App) saveProgress() {
	if a.store == nil || a.activePath == "" || a.loadErr != "" {
		return
	}
	switch a.activeType {
	case model.MediaVideo:
		if a.video != nil {
			st := a.video.State()
			if st.Duration > 0 {
				_ = a.store.UpdateProgress(a.activePath, st.Position.Seconds(), st.Duration.Seconds(), 0, 0, 0)
			}
		}
	case model.MediaMusic:
		st := a.audio.State()
		if st.Active && st.Track.Path != "" {
			_ = a.store.UpdateProgress(st.Track.Path, st.Position.Seconds(), st.Duration.Seconds(), 0, 0, 0)
		}
	case model.MediaPDF:
		if a.pdfDoc != nil {
			_ = a.store.UpdateProgress(a.activePath, 0, 0, a.pdfPage, a.pdfDoc.PageCount, 0)
		}
	case model.MediaMarkdown:
		ratio := float64(0)
		if a.mdScroll.MaxY > 0 {
			ratio = float64(a.mdScroll.Y / a.mdScroll.MaxY)
		}
		_ = a.store.UpdateProgress(a.activePath, ratio, 0, 0, 0, 0)
	case model.MediaEPUB:
		if a.epubBook != nil {
			ratio := float64(0)
			if a.epubScroll.MaxY > 0 {
				ratio = float64(a.epubScroll.Y / a.epubScroll.MaxY)
			}
			_ = a.store.UpdateProgress(a.activePath, ratio, 0, 0, len(a.epubBook.Chapters), a.epubChapter)
		}
	}
}

func (a *App) OpenPath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return model.ErrEmptyPath
	}
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		a.openFolder(path)
		if a.exp != nil {
			a.OpenExplorerDir(path)
		}
		return nil
	}
	if a.exp != nil {
		if tab := a.expTab(); tab != nil {
			cur := tab.location()
			if cur.MediaPath != path {
				tab.History = append(tab.History[:tab.HistIdx+1], TabLocation{
					Dir:       filepath.Dir(path),
					MediaPath: path,
				})
				tab.HistIdx = len(tab.History) - 1
			}
			tab.Title = filepath.Base(path)
		}
	}
	return a.openMediaFile(path)
}

func (a *App) openMediaFile(path string) error {
	a.saveProgress()

	mt, err := model.DetectMediaType(path)
	if err != nil {
		a.loadErr = err.Error()
		a.activePath = path
		a.activeTitle = filepath.Base(path)
		a.activeType = model.MediaTypeForExt(path)
		a.toast(err.Error())
		return err
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}

	// Look up resume info before opening
	prev, hasPrev, _ := a.store.GetRecent(abs)

	// Music plays in the persistent manager; opening a music track switches view to Music without tearing down other state unnecessarily,
	// while opening Video auto-pauses Music.
	if mt == model.MediaMusic {
		if err := a.audio.OpenTrack(abs, true, false); err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		a.closeActiveMedia()
		a.loadErr = ""
		a.activeType = model.MediaMusic
		a.activePath = abs
		st := a.audio.State()
		a.activeTitle = st.Track.Title
		if hasPrev && prev.Position > 2 && prev.Position < prev.Duration-2 {
			a.audio.Seek(time.Duration(prev.Position * float64(time.Second)))
		}
		_ = a.store.SaveQueue(st.Queue)
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:      abs,
			Title:     a.activeTitle,
			MediaType: model.MediaMusic,
			Duration:  st.Duration.Seconds(),
		})
		a.loadAnnotations(abs)
		a.refreshRecents()
		a.mobileLeft = false
		if a.rightTab == 4 {
			a.rightTab = 3
		}
		return nil
	}

	a.closeActiveMedia()
	a.loadErr = ""
	a.activeType = mt
	a.activePath = abs
	a.activeTitle = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))

	switch mt {
	case model.MediaVideo:
		a.audio.PauseForVideo()
		vp, err := videoplayer.Open(abs, videoplayer.OpenOptions{
			HeadlessAudio: a.headlessAudio,
			OnChange: func() {
				a.runOnUI(func() {})
			},
		})
		if err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		a.video = vp
		a.video.SetVolume(a.cfg.MusicVolume)
		a.video.SetSpeed(a.cfg.PlaybackSpeed)
		if hasPrev && prev.Position > 3 && (prev.Duration == 0 || prev.Position < prev.Duration-3) {
			a.video.Seek(time.Duration(prev.Position * float64(time.Second)))
		}
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:      abs,
			Title:     a.activeTitle,
			MediaType: model.MediaVideo,
		})

	case model.MediaPDF:
		doc, err := pdf.Open(abs, "")
		if err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		a.pdfDoc = doc
		a.activeTitle = doc.Title
		a.toc = doc.TOC
		a.pdfPage = 0
		if hasPrev && prev.Page > 0 && prev.Page < doc.PageCount {
			a.pdfPage = prev.Page
		}
		a.pdfZoom = 1.0
		a.renderCurrentPDFPage(760)
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:       abs,
			Title:      doc.Title,
			MediaType:  model.MediaPDF,
			Page:       a.pdfPage,
			TotalPages: doc.PageCount,
		})

	case model.MediaMarkdown:
		doc, err := wwmd.Load(abs)
		if err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		a.mdDoc = doc
		a.activeTitle = doc.Title
		a.toc = doc.TOC
		a.mdScroll = ui.ScrollState{}
		a.mdOpts = mdview.Options{
			LoadImage:   mdview.FileImages(doc.Dir),
			AnchorBlock: wwmd.AnchorBlock,
			OnLink: func(dest string) {
				res := wwmd.ResolveLink(a.activePath, dest)
				switch res.Kind {
				case wwmd.LinkExternal:
					_ = mygo.Shell.OpenExternal(res.Target)
				case wwmd.LinkAnchor:
					a.mdOpts.Anchor = "#" + res.Target
					a.mdOpts.AnchorVersion++
				case wwmd.LinkLocalFile:
					a.defer_(func() {
						if err := a.OpenPath(res.Target); err == nil && res.Anchor != "" && a.activeType == model.MediaMarkdown {
							a.mdOpts.Anchor = "#" + res.Anchor
							a.mdOpts.AnchorVersion++
						}
					})
				case wwmd.LinkMissingFile:
					a.toast("File not found: " + filepath.Base(res.Target))
				}
			},
		}
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:      abs,
			Title:     doc.Title,
			MediaType: model.MediaMarkdown,
		})

	case model.MediaEPUB:
		book, err := epub.Open(abs)
		if err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		a.epubBook = book
		a.activeTitle = book.Title
		a.toc = book.TOC
		a.epubChapter = 0
		if hasPrev && prev.Chapter >= 0 && prev.Chapter < len(book.Chapters) {
			a.epubChapter = prev.Chapter
		}
		a.epubScroll = ui.ScrollState{}
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:       abs,
			Title:      book.Title,
			MediaType:  model.MediaEPUB,
			Chapter:    a.epubChapter,
			TotalPages: len(book.Chapters),
		})

	case model.MediaImage:
		if err := a.loadActiveImage(abs); err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:      abs,
			Title:     a.activeTitle,
			MediaType: model.MediaImage,
		})
	}

	a.loadAnnotations(abs)
	a.refreshRecents()
	a.mobileLeft = false
	if mt != model.MediaImage && a.rightTab == 4 {
		a.rightTab = 0
	}
	if a.win != nil {
		a.win.SetTitle(a.activeTitle + " - Ploration")
	}
	return nil
}

func (a *App) loadActiveImage(abs string) error {
	f, err := os.Open(abs)
	if err != nil {
		return err
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		return err
	}
	a.imgRaw = img
	a.imgFormat = strings.ToUpper(format)
	b := img.Bounds()
	a.imgW = b.Dx()
	a.imgH = b.Dy()
	a.imgZoom = 1.0
	a.imgFit = true
	a.imgRot = 0
	a.imgScroll = ui.ScrollState{}
	a.rebuildImageBitmap()

	dir := filepath.Dir(abs)
	var sibs []string
	if ents, err := os.ReadDir(dir); err == nil {
		for _, de := range ents {
			if de.IsDir() {
				continue
			}
			p := filepath.Join(dir, de.Name())
			if model.MediaTypeForExt(p) == model.MediaImage {
				sibs = append(sibs, p)
			}
		}
	}
	slices.SortFunc(sibs, func(x, y string) int {
		return strings.Compare(strings.ToLower(filepath.Base(x)), strings.ToLower(filepath.Base(y)))
	})
	a.imgSiblings = sibs
	a.imgIdx = max(0, slices.Index(sibs, abs))
	return nil
}

func (a *App) rebuildImageBitmap() {
	if a.imgRaw == nil {
		a.imgBmp = nil
		return
	}
	rgba := imageToRGBA(a.imgRaw)
	for r := 0; r < (a.imgRot%360)/90; r++ {
		rgba = rotateRGBA90(rgba)
	}
	a.imgW = rgba.Bounds().Dx()
	a.imgH = rgba.Bounds().Dy()
	if a.imgBmp == nil {
		a.imgBmp = ui.NewBitmap(rgba)
	} else {
		a.imgBmp.Update(rgba)
	}
}

func (a *App) rotateActiveImage() {
	if a.imgRaw == nil {
		return
	}
	a.imgRot = (a.imgRot + 90) % 360
	a.rebuildImageBitmap()
}

func (a *App) stepActiveImage(delta int) {
	if len(a.imgSiblings) <= 1 {
		return
	}
	idx := (a.imgIdx + delta + len(a.imgSiblings)) % len(a.imgSiblings)
	_ = a.OpenPath(a.imgSiblings[idx])
}

func imageToRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func rotateRGBA90(src *image.RGBA) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			offS := y*src.Stride + x*4
			nx := h - 1 - y
			ny := x
			offD := ny*dst.Stride + nx*4
			copy(dst.Pix[offD:offD+4], src.Pix[offS:offS+4])
		}
	}
	return dst
}

func (a *App) openFolder(dir string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	a.folderPath = abs
	a.cfg.LastFolder = abs
	a.saveSettings()
	a.scanFolderFiles(abs)
	a.toast(fmt.Sprintf("Opened folder %s (%d items)", filepath.Base(abs), len(a.folderFiles)))
}

func (a *App) scanFolderFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		a.folderFiles = nil
		return
	}
	var items []model.RecentItem
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		mt := model.MediaTypeForExt(p)
		if mt == model.MediaUnknown {
			continue
		}
		info, _ := e.Info()
		var sz int64
		if info != nil {
			sz = info.Size()
		}
		items = append(items, model.RecentItem{
			Path:      p,
			Title:     strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())),
			MediaType: mt,
			FileSize:  sz,
		})
	}
	slices.SortFunc(items, func(x, y model.RecentItem) int {
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	a.folderFiles = items
}

func (a *App) loadAnnotations(path string) {
	if a.store == nil || path == "" {
		a.bookmarks, a.highlights, a.notes = nil, nil, nil
		return
	}
	a.bookmarks, _ = a.store.ListBookmarks(path)
	a.highlights, _ = a.store.ListHighlights(path)
	a.notes, _ = a.store.ListNotes(path)
}

func (a *App) addCurrentBookmark() {
	if a.activePath == "" || a.loadErr != "" {
		return
	}
	bm := model.Bookmark{
		FilePath:  a.activePath,
		MediaType: a.activeType,
	}
	switch a.activeType {
	case model.MediaPDF:
		bm.Page = a.pdfPage
		bm.Title = fmt.Sprintf("Page %d", a.pdfPage+1)
	case model.MediaEPUB:
		bm.Chapter = a.epubChapter
		chTitle := fmt.Sprintf("Chapter %d", a.epubChapter+1)
		if a.epubBook != nil && a.epubChapter < len(a.epubBook.Chapters) && a.epubBook.Chapters[a.epubChapter].Title != "" {
			chTitle = a.epubBook.Chapters[a.epubChapter].Title
		}
		bm.Title = chTitle
		if a.epubScroll.MaxY > 0 {
			bm.Position = float64(a.epubScroll.Y / a.epubScroll.MaxY)
		}
	case model.MediaMarkdown:
		if a.mdScroll.MaxY > 0 {
			bm.Position = float64(a.mdScroll.Y / a.mdScroll.MaxY)
		}
		bm.Title = fmt.Sprintf("Position %d%%", int(bm.Position*100))
	case model.MediaVideo:
		if a.video != nil {
			pos := a.video.State().Position
			bm.Position = pos.Seconds()
			bm.Title = "Timestamp " + formatDuration(pos)
		}
	case model.MediaMusic:
		st := a.audio.State()
		bm.FilePath = st.Track.Path
		bm.Position = st.Position.Seconds()
		bm.Title = st.Track.Title + " @ " + formatDuration(st.Position)
	}
	if _, err := a.store.AddBookmark(bm); err != nil {
		a.toast("Bookmark failed: " + err.Error())
		return
	}
	a.loadAnnotations(bm.FilePath)
	a.rightTab = 1
	a.cfg.RightHidden = false
	a.toast("Bookmarked: " + bm.Title)
}

func (a *App) saveSelectionHighlight(note string) {
	if a.activePath == "" {
		return
	}
	switch a.activeType {
	case model.MediaPDF:
		if a.pdfSelLen <= 0 || len(a.pdfSelRects) == 0 {
			return
		}
		_, err := a.store.AddHighlight(model.Highlight{
			FilePath:  a.activePath,
			MediaType: model.MediaPDF,
			Page:      a.pdfPage,
			CharStart: a.pdfSelStart,
			CharLen:   a.pdfSelLen,
			Quote:     a.pdfSelQuote,
			Color:     a.hlColor,
			Note:      note,
			Rects:     a.pdfSelRects,
		})
		if err == nil {
			a.pdfSelStart, a.pdfSelLen, a.pdfSelQuote, a.pdfSelRects = 0, 0, "", nil
			a.loadAnnotations(a.activePath)
			a.toast("Saved PDF highlight")
		}
	case model.MediaEPUB:
		if a.epubSelLen <= 0 {
			return
		}
		_, err := a.store.AddHighlight(model.Highlight{
			FilePath:  a.activePath,
			MediaType: model.MediaEPUB,
			Chapter:   a.epubChapter,
			CharStart: a.epubSelStart,
			CharLen:   a.epubSelLen,
			Quote:     a.epubSelQuote,
			Color:     a.hlColor,
			Note:      note,
		})
		if err == nil {
			a.epubSelStart, a.epubSelLen, a.epubSelQuote = 0, 0, ""
			a.loadAnnotations(a.activePath)
			a.toast("Saved EPUB highlight")
		}
	}
}

func (a *App) saveDraftNote() {
	if a.activePath == "" || strings.TrimSpace(a.noteBodyBuf) == "" {
		return
	}
	title := strings.TrimSpace(a.noteTitleBuf)
	if title == "" {
		switch a.activeType {
		case model.MediaPDF:
			title = fmt.Sprintf("Page %d Note", a.pdfPage+1)
		case model.MediaEPUB:
			title = fmt.Sprintf("Chapter %d Note", a.epubChapter+1)
		default:
			title = "Note"
		}
	}
	pos := float64(0)
	if a.activeType == model.MediaVideo && a.video != nil {
		pos = a.video.State().Position.Seconds()
	} else if a.activeType == model.MediaMusic {
		pos = a.audio.State().Position.Seconds()
	}
	_, err := a.store.SaveNote(model.Note{
		ID:       a.noteEditingID,
		FilePath: a.activePath,
		Title:    title,
		Body:     strings.TrimSpace(a.noteBodyBuf),
		Page:     a.pdfPage,
		Chapter:  a.epubChapter,
		Position: pos,
	})
	if err != nil {
		a.toast("Note error: " + err.Error())
		return
	}
	a.noteEditingID = 0
	a.noteTitleBuf = ""
	a.noteBodyBuf = ""
	a.loadAnnotations(a.activePath)
}

func (a *App) runSearch() {
	q := strings.TrimSpace(a.searchQ)
	if q == "" {
		a.searchMatches = nil
		a.lastSearchQ = ""
		a.searchIdx = 0
		return
	}
	if q == a.lastSearchQ {
		return
	}
	a.lastSearchQ = q
	a.searchIdx = 0
	switch a.activeType {
	case model.MediaPDF:
		if a.pdfDoc != nil {
			matches, err := a.pdfDoc.Search(q)
			if err == nil {
				a.searchMatches = matches
			}
		}
	case model.MediaEPUB:
		if a.epubBook != nil {
			a.searchMatches = a.epubBook.Search(q)
		}
	case model.MediaMarkdown:
		if a.mdDoc != nil {
			a.searchMatches = a.mdDoc.Search(q)
		}
	default:
		a.searchMatches = nil
	}
	if len(a.searchMatches) > 0 {
		a.jumpToSearchMatch(0)
	}
}

func (a *App) jumpToSearchMatch(idx int) {
	if len(a.searchMatches) == 0 {
		return
	}
	idx = ((idx % len(a.searchMatches)) + len(a.searchMatches)) % len(a.searchMatches)
	a.searchIdx = idx
	m := a.searchMatches[idx]
	switch a.activeType {
	case model.MediaPDF:
		a.setPDFPage(m.Page)
	case model.MediaEPUB:
		a.setEPUBChapter(m.Chapter)
	case model.MediaMarkdown:
		a.mdOpts.Anchor = "#" + wwmd.BlockAnchorName(m.Page)
		a.mdOpts.AnchorVersion++
	}
}

func (a *App) setPDFPage(page int) {
	if a.pdfDoc == nil {
		return
	}
	page = min(max(page, 0), a.pdfDoc.PageCount-1)
	if page != a.pdfPage {
		a.pdfPage = page
		a.pdfScroll.Y = 0
		a.pdfSelStart, a.pdfSelLen, a.pdfSelQuote, a.pdfSelRects = 0, 0, "", nil
	}
	a.renderCurrentPDFPage(int(760 * a.pdfZoom))
	_ = a.store.UpdateProgress(a.activePath, 0, 0, a.pdfPage, a.pdfDoc.PageCount, 0)
}

func (a *App) renderCurrentPDFPage(widthPx int) {
	if a.pdfDoc == nil {
		return
	}
	if widthPx < 320 {
		widthPx = 320
	}
	if widthPx > 2200 {
		widthPx = 2200
	}
	if a.pdfBmpPage == a.pdfPage && a.pdfBmpWidth == widthPx && a.pdfBitmap != nil {
		return
	}
	doc := a.pdfDoc
	page := a.pdfPage
	a.pdfLoading = true
	// Render synchronously in tests when win == nil, async when windowed
	if a.win == nil {
		img, err := doc.RenderPage(page, widthPx)
		a.pdfLoading = false
		if err == nil {
			a.applyPDFImage(page, widthPx, img)
		}
		return
	}
	go func() {
		img, err := doc.RenderPage(page, widthPx)
		a.runOnUI(func() {
			if a.pdfDoc != doc || a.pdfPage != page {
				return
			}
			a.pdfLoading = false
			if err == nil {
				a.applyPDFImage(page, widthPx, img)
			}
		})
	}()
}

func (a *App) applyPDFImage(page, width int, img *image.RGBA) {
	if a.pdfBitmap == nil {
		a.pdfBitmap = ui.NewBitmap(img)
	} else {
		a.pdfBitmap.Update(img)
	}
	a.pdfBmpPage = page
	a.pdfBmpWidth = width
}

func (a *App) setEPUBChapter(ch int) {
	if a.epubBook == nil || len(a.epubBook.Chapters) == 0 {
		return
	}
	ch = min(max(ch, 0), len(a.epubBook.Chapters)-1)
	if ch != a.epubChapter {
		a.epubChapter = ch
		a.epubScroll.Y = 0
		a.epubSelStart, a.epubSelLen, a.epubSelQuote = 0, 0, ""
		_ = a.store.UpdateProgress(a.activePath, 0, 0, 0, len(a.epubBook.Chapters), ch)
	}
}

func (a *App) openDialogFile() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  "Open Media or Document",
			Filters: []mygo.FileFilter{
				{Name: "All Supported", Extensions: []string{"mp4", "mkv", "webm", "mov", "avi", "mp3", "flac", "ogg", "wav", "m4a", "aac", "pdf", "md", "markdown", "epub"}},
				{Name: "Video", Extensions: []string{"mp4", "mkv", "webm", "mov", "avi", "m4v"}},
				{Name: "Music", Extensions: []string{"mp3", "flac", "ogg", "wav", "m4a", "aac"}},
				{Name: "Documents & Books", Extensions: []string{"pdf", "epub", "md", "markdown"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.runOnUI(func() {
			_ = a.OpenPath(paths[0])
		})
	}()
}

func (a *App) openDialogFolder() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    a.win,
			Title:     "Open Media Folder",
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.runOnUI(func() {
			a.openFolder(paths[0])
		})
	}()
}

func (a *App) appMenu() *mygo.Menu {
	fileItems := []*mygo.MenuItem{
		{Label: "New Tab", Accelerator: "CmdOrCtrl+T", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.NewTab(homeOrRoot()) }) }},
		{Label: "Close Tab", Accelerator: "CmdOrCtrl+W", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.CloseTab(a.exp.ActiveTab) }) }},
		mygo.Separator(),
		{Label: "New Folder…", Accelerator: "CmdOrCtrl+Shift+N", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.OpenNewItemDialog(true) }) }},
		{Label: "Open File…", Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) { a.openDialogFile() }},
		{Label: "Open Folder…", Accelerator: "CmdOrCtrl+Shift+O", Click: func(*mygo.MenuItem, *mygo.Window) { a.openDialogFolder() }},
		mygo.Separator(),
		{Label: "Quick Switcher", Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.paletteOpen = true }) }},
	}
	if runtime.GOOS != "darwin" {
		fileItems = append(fileItems, mygo.Separator(), &mygo.MenuItem{
			Label: "Quit", Accelerator: "CmdOrCtrl+Q", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() },
		})
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "File", Submenu: fileItems},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Label: "Zoom In", Accelerator: "CmdOrCtrl+=", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.stepUIZoom(0.10) }) }},
			{Label: "Zoom Out", Accelerator: "CmdOrCtrl+-", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.stepUIZoom(-0.10) }) }},
			{Label: "Reset UI Zoom", Accelerator: "CmdOrCtrl+0", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.setUIZoom(1.0) }) }},
			mygo.Separator(),
			{Label: "Toggle Left Sidebar", Accelerator: "CmdOrCtrl+\\", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(a.toggleSidebar) }},
			{Label: "Toggle Inspector", Accelerator: "CmdOrCtrl+Shift+\\", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(a.toggleRightSidebar) }},
			{Label: "Find in Document", Accelerator: "CmdOrCtrl+F", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(func() { a.searchOpen = !a.searchOpen }) }},
			{Label: "Add Bookmark", Accelerator: "CmdOrCtrl+D", Click: func(*mygo.MenuItem, *mygo.Window) { a.runOnUI(a.addCurrentBookmark) }},
		}},
	})
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second) / time.Second)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatSeconds(sec float64) string {
	return formatDuration(time.Duration(sec * float64(time.Second)))
}

func formatSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
