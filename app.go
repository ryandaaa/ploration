package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	mdview "github.com/egoist/mygo/ui/markdown"

	"ploration/internal/audioplayer"
	"ploration/internal/epub"
	"ploration/internal/explorer"
	wwmd "ploration/internal/markdown"
	"ploration/internal/model"
	"ploration/internal/pdf"
	"ploration/internal/store"
	"ploration/internal/textdoc"
	"ploration/internal/videoplayer"
	"ploration/internal/worddoc"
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
	suiteMode       model.SuiteMode
	modeMenuOpen    bool
	lastModeMedia   map[model.SuiteMode]string
	modeFolders     map[model.SuiteMode]string
	modeFolderFiles map[model.SuiteMode][]model.RecentItem
	sideDrag        float32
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
	video               *videoplayer.Player
	vidSiblings         []string
	vidIdx              int
	vidAutoNext         bool
	vidAutoAdvanceFired bool
	vidListFilter       string
	vidFullscreen       bool
	vidControlsHidden   bool
	vidManualHide       bool
	vidLastMouseX       float32
	vidLastMouseY       float32
	vidLastMouseAt      time.Time
	vidMenuOpen         bool
	vidMenuX            float32
	vidMenuY            float32
	vidOSD              string
	vidOSDSeq           atomic.Int64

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

	// Word (.docx/.doc/.odt/.rtf) on-demand preview state
	wordLoading     bool
	wordMissingCLI  bool
	wordCancel      context.CancelFunc
	wordTempPDF     string
	wordBinOverride string
	wordCacheDir    string

	// Markdown state
	mdDoc     *wwmd.Document
	mdOpts    mdview.Options
	mdScroll  ui.ScrollState
	mdImages  map[string]ui.ImageSource
	mdImgMu   sync.Mutex

	// Text / Code viewer state
	textDoc          *textdoc.Document
	textList         ui.ListState
	textWrap         bool
	textHideLineNo   bool
	textSelLine      int
	textMatchLines   map[int]bool
	textEditMode     bool
	textEditBuf      ui.TextBuffer
	textDirty        bool
	textReadOnly     bool
	textFocusPending bool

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

	// Music player UI state
	audioMiniShown    bool
	musicFilter       string
	musicCoverMu sync.Mutex
	musicCovers  map[string]*ui.Bitmap
	musicCoverPending map[string]bool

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
		mdImages:    map[string]ui.ImageSource{},
		epubImages:  map[string]*ui.Bitmap{},
		vidAutoNext: true,
	}
	var lastSavePath string
	var lastSaveAt time.Time
	a.audio = audioplayer.NewManager(func() {
		a.runOnUI(func() {
			st := a.audio.State()
			if st.Track.Path != "" && st.Active {
				now := time.Now()
				if st.Track.Path != lastSavePath || now.Sub(lastSaveAt) >= 2*time.Second {
					lastSavePath = st.Track.Path
					lastSaveAt = now
					_ = a.store.UpsertRecent(model.RecentItem{
						Path:      st.Track.Path,
						Title:     st.Track.Title,
						MediaType: model.MediaMusic,
						Position:  st.Position.Seconds(),
						Duration:  st.Duration.Seconds(),
					})
					a.refreshRecents()
				}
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
	savedMode := model.ParseSuiteMode(string(cfg.SuiteMode))
	a.lastModeMedia = make(map[model.SuiteMode]string)
	a.modeFolders = make(map[model.SuiteMode]string)
	a.modeFolderFiles = make(map[model.SuiteMode][]model.RecentItem)
	if cfg.LastFolder != "" {
		a.scanFolderFiles(cfg.LastFolder)
	}
	a.initExplorer()
	a.suiteMode = savedMode
	a.cfg.SuiteMode = savedMode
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
	if a.video != nil {
		a.cfg.VideoVolume = a.video.State().Volume
	}
	if a.suiteMode.Valid() {
		a.cfg.SuiteMode = a.suiteMode
	}
	_ = a.store.SaveSettings(a.cfg)
}

func (a *App) setVideoVolume(v float64) {
	v = min(max(v, 0), 1.5)
	a.cfg.VideoVolume = v
	if a.video != nil {
		a.video.SetVolume(v)
	}
	a.saveSettings()
}

// SwitchSuiteMode transitions the Ploration workspace between Files, Wave, Vids, Read, and Lens
// while keeping background audio playback alive across non-video modes.
func (a *App) SwitchSuiteMode(mode model.SuiteMode) {
	mode = model.ParseSuiteMode(string(mode))
	a.modeMenuOpen = false
	a.mobileLeft = false
	a.suiteMode = mode
	a.cfg.SuiteMode = mode

	switch mode {
	case model.ModeFiles:
		a.saveProgress()
		a.loadErr = ""
		a.activeType = model.MediaUnknown
		a.activePath = ""
		a.activeTitle = ""
		if tab := a.expTab(); tab != nil {
			loc := tab.location()
			if loc.MediaPath != "" {
				dir := loc.Dir
				if dir == "" {
					dir = filepath.Dir(loc.MediaPath)
				}
				a.navigateTab(tab, TabLocation{Dir: dir}, false)
			} else if loc.Dir != "" && !loc.RecentMode {
				lbl := filepath.Base(loc.Dir)
				if lbl == "/" || lbl == "." {
					lbl = loc.Dir
				}
				tab.Title = lbl
			}
		}
	case model.ModeWave:
		if a.activeType != model.MediaMusic {
			if st := a.audio.State(); st.Active && st.Track.Path != "" {
				_ = a.OpenPath(st.Track.Path)
			} else if p := a.lastModeMedia[model.ModeWave]; p != "" {
				if _, err := os.Stat(p); err == nil {
					_ = a.OpenPath(p)
				} else {
					a.clearActiveMediaForModeHome()
				}
			} else {
				a.clearActiveMediaForModeHome()
			}
		}
	default:
		if !mode.MatchesMediaType(a.activeType) {
			if p := a.lastModeMedia[mode]; p != "" {
				if _, err := os.Stat(p); err == nil {
					_ = a.OpenPath(p)
				} else {
					a.clearActiveMediaForModeHome()
				}
			} else {
				a.clearActiveMediaForModeHome()
			}
		}
	}
	a.saveSettings()
}

func (a *App) clearActiveMediaForModeHome() {
	a.saveProgress()
	a.closeActiveMedia()
	a.loadErr = ""
	a.activeType = model.MediaUnknown
	a.activePath = ""
	a.activeTitle = ""
	if tab := a.expTab(); tab != nil {
		loc := tab.location()
		if loc.MediaPath != "" {
			dir := loc.Dir
			if dir == "" {
				dir = filepath.Dir(loc.MediaPath)
			}
			tab.History[tab.HistIdx] = TabLocation{Dir: dir}
			tab.Title = a.suiteMode.FullTitle()
		}
	}
}

func (a *App) recentItemsForMode(mode model.SuiteMode) []model.RecentItem {
	if a.store == nil {
		return nil
	}
	all, err := a.store.ListRecents("", "", 200)
	if err != nil {
		return nil
	}
	if mode == model.ModeFiles {
		return all
	}
	out := make([]model.RecentItem, 0, len(all))
	for _, it := range all {
		if mode.MatchesMediaType(it.MediaType) {
			out = append(out, it)
		}
	}
	return out
}

func (a *App) quickPlacePath(kind string) string {
	if a.exp == nil {
		return ""
	}
	for _, qp := range a.exp.QuickPlaces {
		if qp.Kind == kind {
			return qp.Path
		}
	}
	return ""
}

// openFolderInCurrentMode scans a directory strictly for media matching the active
// Ploration Suite without leaving or switching suites.
func (a *App) openFolderInCurrentMode(dir string) {
	mode := a.suiteMode
	if mode == model.ModeFiles {
		a.openFolder(dir)
		if a.exp != nil {
			a.OpenExplorerDir(dir)
		}
		return
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		a.toast("Cannot open folder: " + err.Error())
		return
	}
	var items []model.RecentItem
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(abs, e.Name())
		mt := model.MediaTypeForExt(p)
		if !mode.MatchesMediaType(mt) {
			continue
		}
		title := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		var sz int64
		if info, err := e.Info(); err == nil && info != nil {
			sz = info.Size()
		}
		items = append(items, model.RecentItem{
			Path:      p,
			Title:     title,
			MediaType: mt,
			FileSize:  sz,
		})
	}
	a.modeFolders[mode] = abs
	a.modeFolderFiles[mode] = items
	a.clearActiveMediaForModeHome()
	a.toast(fmt.Sprintf("%s: %s (%d items)", mode.FullTitle(), filepath.Base(abs), len(items)))
}

func (a *App) modeDisplayItems(mode model.SuiteMode) []model.RecentItem {
	recents := a.recentItemsForMode(mode)
	folderItems := a.modeFolderFiles[mode]
	if len(folderItems) == 0 {
		return recents
	}
	byPath := make(map[string]model.RecentItem, len(recents))
	for _, r := range recents {
		byPath[filepath.Clean(r.Path)] = r
	}
	seen := make(map[string]bool, len(folderItems)+len(recents))
	out := make([]model.RecentItem, 0, len(folderItems)+len(recents))
	for _, fi := range folderItems {
		k := filepath.Clean(fi.Path)
		seen[k] = true
		if r, ok := byPath[k]; ok {
			out = append(out, r)
		} else {
			out = append(out, fi)
		}
	}
	for _, r := range recents {
		if !seen[filepath.Clean(r.Path)] {
			out = append(out, r)
		}
	}
	return out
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

func (a *App) openPDFBackingDoc(origPath, pdfPath string, mt model.MediaType, hasPrev bool, prev model.RecentItem) error {
	doc, err := pdf.Open(pdfPath, "")
	if err != nil {
		return err
	}
	a.pdfDoc = doc
	title := strings.TrimSuffix(filepath.Base(origPath), filepath.Ext(origPath))
	if mt == model.MediaPDF && doc.Title != "" {
		title = doc.Title
	}
	a.activeTitle = title
	a.toc = doc.TOC
	a.pdfPage = 0
	if hasPrev && prev.Page > 0 && prev.Page < doc.PageCount {
		a.pdfPage = prev.Page
	}
	a.pdfZoom = 1.0
	a.renderCurrentPDFPage(760)
	_ = a.store.UpsertRecent(model.RecentItem{
		Path:       origPath,
		Title:      title,
		MediaType:  mt,
		Page:       a.pdfPage,
		TotalPages: doc.PageCount,
	})
	a.refreshRecents()
	return nil
}

func (a *App) closeActiveMedia() {
	if a.video != nil {
		a.video.Close()
		a.video = nil
	}
	a.vidSiblings = nil
	a.vidIdx = 0
	a.vidAutoAdvanceFired = false
	a.vidMenuOpen = false
	if a.vidFullscreen {
		a.vidFullscreen = false
		if a.win != nil {
			a.win.SetFullScreen(false)
		}
	}
	a.vidControlsHidden = false
	a.vidManualHide = false
	if a.wordCancel != nil {
		a.wordCancel()
		a.wordCancel = nil
	}
	a.wordLoading = false
	a.wordMissingCLI = false
	if a.wordTempPDF != "" {
		_ = os.Remove(a.wordTempPDF)
		a.wordTempPDF = ""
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

	a.textDoc = nil
	a.textList = ui.ListState{}
	a.textSelLine = -1
	a.textMatchLines = nil
	a.textEditMode = false
	a.textDirty = false
	a.textReadOnly = false
	a.textFocusPending = false
	a.textEditBuf.Set("")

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
	case model.MediaPDF, model.MediaWord:
		if a.pdfDoc != nil {
			_ = a.store.UpdateProgress(a.activePath, 0, 0, a.pdfPage, a.pdfDoc.PageCount, 0)
		}
	case model.MediaText:
		if a.textDoc != nil && len(a.textDoc.Lines) > 0 {
			topLine, _ := a.textList.Visible()
			_ = a.store.UpdateProgress(a.activePath, 0, 0, topLine, len(a.textDoc.Lines), 0)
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
		if a.suiteMode != model.ModeFiles {
			a.openFolderInCurrentMode(path)
			return nil
		}
		a.openFolder(path)
		if a.exp != nil {
			a.OpenExplorerDir(path)
		}
		return nil
	}
	if err == nil && a.exp != nil && a.suiteMode == model.ModeFiles && explorer.IsArchiveExt(path) {
		a.OpenExplorerDir(explorer.JoinArchivePath(path, ""))
		return nil
	}
	if a.exp != nil && a.suiteMode == model.ModeFiles {
		if tab := a.expTab(); tab != nil {
			cur := tab.location()
			if cur.MediaPath != path {
				tabDir := filepath.Dir(path)
				if _, _, isArc := explorer.SplitArchivePath(path); isArc {
					if parent, ok := explorer.ParentDir(path); ok {
						tabDir = parent
					}
				}
				tab.History = append(tab.History[:tab.HistIdx+1], TabLocation{
					Dir:       tabDir,
					MediaPath: path,
				})
				tab.HistIdx = len(tab.History) - 1
			}
			tab.Title = explorer.DisplayDirTitle(path)
		}
	}
	return a.openMediaFile(path)
}

func (a *App) openMediaFile(path string) error {
	a.saveProgress()

	origPath := path
	isVirtualArc := false
	if arcFile, _, isArc := explorer.SplitArchivePath(path); isArc {
		isVirtualArc = true
		mat, err := explorer.MaterializeArchiveEntryWithPassword(path, "", a.archivePasswordFor(arcFile))
		if err != nil {
			a.loadErr = err.Error()
			a.activePath = origPath
			a.activeTitle = explorer.DisplayDirTitle(origPath)
			a.activeType = model.MediaTypeForExt(origPath)
			if errors.Is(err, explorer.ErrArchivePasswordRequired) || errors.Is(err, explorer.ErrWrongArchivePassword) {
				if errors.Is(err, explorer.ErrWrongArchivePassword) {
					a.clearArchivePassword(arcFile)
				}
				retryPath := origPath
				a.promptArchivePassword(arcFile, func() { _ = a.OpenPath(retryPath) })
			}
			a.toast(err.Error())
			return err
		}
		path = mat
	}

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
		cur := a.audio.State()
		alreadyLoaded := cur.Active && cur.Track.Path != "" && filepath.Clean(cur.Track.Path) == filepath.Clean(abs)
		if !alreadyLoaded {
			if err := a.audio.OpenTrack(abs, true, false); err != nil {
				a.loadErr = err.Error()
				a.toast(err.Error())
				return err
			}
			if hasPrev && prev.Position > 2 && prev.Position < prev.Duration-2 {
				a.audio.Seek(time.Duration(prev.Position * float64(time.Second)))
			}
		}
		a.audioMiniShown = true
		a.closeActiveMedia()
		a.loadErr = ""
		a.activeType = model.MediaMusic
		a.activePath = abs
		a.lastModeMedia[model.ModeWave] = abs
		st := a.audio.State()
		a.activeTitle = st.Track.Title
		if !alreadyLoaded {
			_ = a.store.SaveQueue(st.Queue)
			_ = a.store.UpsertRecent(model.RecentItem{
				Path:      abs,
				Title:     a.activeTitle,
				MediaType: model.MediaMusic,
				Duration:  st.Duration.Seconds(),
			})
			a.refreshRecents()
		}
		a.loadAnnotations(abs)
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
	a.lastModeMedia[model.SuiteModeForMediaType(mt)] = abs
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
		a.video.SetVolume(a.cfg.VideoVolume)
		a.video.SetSpeed(a.cfg.PlaybackSpeed)
		if hasPrev && prev.Position > 3 && (prev.Duration == 0 || prev.Position < prev.Duration-3) {
			a.video.Seek(time.Duration(prev.Position * float64(time.Second)))
		}
		a.scanVideoSiblings(abs)
		a.vidAutoAdvanceFired = false
		a.vidMenuOpen = false
		if a.rightTab != 5 && a.rightTab != 6 && a.rightTab != 7 && a.rightTab != 1 && a.rightTab != 2 {
			if len(a.vidSiblings) > 1 {
				a.rightTab = 5
			} else {
				a.rightTab = 6
			}
		}
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:      abs,
			Title:     a.activeTitle,
			MediaType: model.MediaVideo,
		})

	case model.MediaPDF:
		if err := a.openPDFBackingDoc(abs, abs, model.MediaPDF, hasPrev, prev); err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}

	case model.MediaWord:
		a.activeTitle = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
		if cached, ok := worddoc.CachedPDF(abs, a.wordCacheDir, false); ok {
			if err := a.openPDFBackingDoc(abs, cached, model.MediaWord, hasPrev, prev); err == nil {
				return nil
			}
		}
		bin, err := worddoc.FindBinary(a.wordBinOverride)
		if err != nil {
			a.wordMissingCLI = true
			return nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		a.wordCancel = cancel
		a.wordLoading = true
		cacheDir := a.wordCacheDir
		go func(srcPath, cliBin, cDir string, hasP bool, p model.RecentItem) {
			res, convErr := worddoc.ConvertToPDF(ctx, worddoc.ConvertOptions{
				SrcPath:  srcPath,
				BinPath:  cliBin,
				CacheDir: cDir,
			})
			a.runOnUI(func() {
				if a.activePath != srcPath || a.activeType != model.MediaWord {
					if res.Temporary && res.PDFPath != "" {
						_ = os.Remove(res.PDFPath)
					}
					return
				}
				a.wordLoading = false
				a.wordCancel = nil
				if convErr != nil {
					if errors.Is(convErr, worddoc.ErrCLIMissing) {
						a.wordMissingCLI = true
						return
					}
					a.loadErr = convErr.Error()
					a.toast(convErr.Error())
					return
				}
				if res.Temporary {
					a.wordTempPDF = res.PDFPath
				}
				if err := a.openPDFBackingDoc(srcPath, res.PDFPath, model.MediaWord, hasP, p); err != nil {
					a.loadErr = err.Error()
					a.toast(err.Error())
				}
			})
		}(abs, bin, cacheDir, hasPrev, prev)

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

	case model.MediaText:
		doc, err := textdoc.Load(abs)
		if err != nil {
			a.loadErr = err.Error()
			a.toast(err.Error())
			return err
		}
		a.textDoc = doc
		a.textList = ui.ListState{}
		a.textSelLine = -1
		a.textMatchLines = nil
		a.textEditMode = false
		a.textDirty = false
		a.textReadOnly = isVirtualArc
		a.textFocusPending = false
		a.textEditBuf.Set(doc.Raw)
		a.activeTitle = doc.Title
		a.toc = doc.TOC
		resumeLine := 0
		if hasPrev && prev.Page > 0 && prev.Page < len(doc.Lines) {
			resumeLine = prev.Page
			a.textSelLine = resumeLine
			a.textList.ScrollTo(resumeLine, ui.Start)
		}
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:       abs,
			Title:      doc.Title,
			MediaType:  model.MediaText,
			Page:       resumeLine,
			TotalPages: len(doc.Lines),
			FileSize:   doc.TotalBytes,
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
	case model.MediaPDF, model.MediaWord:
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
	case model.MediaText:
		line := max(a.textSelLine, 0)
		if a.textDoc != nil && len(a.textDoc.Lines) > 0 && a.textSelLine < 0 {
			top, _ := a.textList.Visible()
			line = top
		}
		bm.Page = line
		bm.Title = fmt.Sprintf("Line %d", line+1)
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
	case model.MediaPDF, model.MediaWord:
		if a.pdfSelLen <= 0 || len(a.pdfSelRects) == 0 {
			return
		}
		_, err := a.store.AddHighlight(model.Highlight{
			FilePath:  a.activePath,
			MediaType: a.activeType,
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
	pageVal := a.pdfPage
	if a.activeType == model.MediaText {
		pageVal = max(a.textSelLine, 0)
		if a.textDoc != nil && a.textSelLine < 0 {
			pageVal, _ = a.textList.Visible()
		}
	}
	title := strings.TrimSpace(a.noteTitleBuf)
	if title == "" {
		switch a.activeType {
		case model.MediaPDF, model.MediaWord:
			title = fmt.Sprintf("Page %d Note", a.pdfPage+1)
		case model.MediaEPUB:
			title = fmt.Sprintf("Chapter %d Note", a.epubChapter+1)
		case model.MediaText:
			title = fmt.Sprintf("Line %d Note", pageVal+1)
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
		Page:     pageVal,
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
		a.textMatchLines = nil
		a.lastSearchQ = ""
		a.searchIdx = 0
		return
	}
	if q == a.lastSearchQ {
		return
	}
	a.lastSearchQ = q
	a.searchIdx = 0
	a.textMatchLines = nil
	switch a.activeType {
	case model.MediaPDF, model.MediaWord:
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
	case model.MediaText:
		if a.textDoc != nil {
			a.searchMatches = a.textDoc.Search(q)
			a.textMatchLines = make(map[int]bool, len(a.searchMatches))
			for _, m := range a.searchMatches {
				a.textMatchLines[m.Page] = true
			}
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
	case model.MediaPDF, model.MediaWord:
		a.setPDFPage(m.Page)
	case model.MediaEPUB:
		a.setEPUBChapter(m.Chapter)
	case model.MediaMarkdown:
		a.mdOpts.Anchor = "#" + wwmd.BlockAnchorName(m.Page)
		a.mdOpts.AnchorVersion++
	case model.MediaText:
		a.setTextLine(m.Page)
	}
}

func (a *App) setTextLine(line int) {
	if a.textDoc == nil || len(a.textDoc.Lines) == 0 {
		return
	}
	line = min(max(line, 0), len(a.textDoc.Lines)-1)
	a.textSelLine = line
	a.textList.ScrollTo(line, ui.Center)
	_ = a.store.UpdateProgress(a.activePath, 0, 0, line, len(a.textDoc.Lines), 0)
}

func (a *App) toggleTextEditMode() {
	if a.textDoc == nil {
		return
	}
	if a.textReadOnly {
		a.toast("Archived files are read-only; extract to edit")
		return
	}
	a.textEditMode = !a.textEditMode
	if a.textEditMode {
		if !a.textDirty {
			a.textEditBuf.Set(a.textDoc.Raw)
		}
		a.textFocusPending = true
	}
}

func (a *App) revertTextEdits() {
	if a.textDoc == nil {
		return
	}
	a.textEditBuf.Set(a.textDoc.Raw)
	a.textDirty = false
	a.toast("Reverted unsaved changes")
}

func (a *App) saveTextFile() error {
	if a.textDoc == nil || a.activePath == "" {
		return nil
	}
	if a.textReadOnly {
		err := errors.New("cannot overwrite read-only archive entry")
		a.toast(err.Error())
		return err
	}
	content := a.textEditBuf.String()
	if a.textDoc.CRLF {
		content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\n", "\r\n")
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(a.activePath); err == nil {
		perm = info.Mode().Perm()
	}
	dir := filepath.Dir(a.activePath)
	tmpFile, err := os.CreateTemp(dir, ".ploration-save-*")
	if err != nil {
		a.toast("Save failed: " + err.Error())
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.WriteString(content); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		a.toast("Save failed: " + err.Error())
		return err
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		a.toast("Save failed: " + err.Error())
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		a.toast("Save failed: " + err.Error())
		return err
	}
	if err := os.Rename(tmpPath, a.activePath); err != nil {
		_ = os.Remove(tmpPath)
		a.toast("Save failed: " + err.Error())
		return err
	}

	reloaded, err := textdoc.Load(a.activePath)
	if err == nil {
		a.textDoc = reloaded
		a.toc = reloaded.TOC
		a.textEditBuf.Set(reloaded.Raw)
		_ = a.store.UpsertRecent(model.RecentItem{
			Path:       a.activePath,
			Title:      reloaded.Title,
			MediaType:  model.MediaText,
			Page:       max(a.textSelLine, 0),
			TotalPages: len(reloaded.Lines),
			FileSize:   reloaded.TotalBytes,
		})
	}
	a.textDirty = false
	a.toast("Saved " + filepath.Base(a.activePath))
	return nil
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

func (a *App) musicCoverFor(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	a.musicCoverMu.Lock()
	if a.musicCovers == nil {
		a.musicCovers = make(map[string]*ui.Bitmap)
		a.musicCoverPending = make(map[string]bool)
	}
	if bmp, ok := a.musicCovers[path]; ok {
		a.musicCoverMu.Unlock()
		return bmp
	}
	if a.musicCoverPending[path] {
		a.musicCoverMu.Unlock()
		return nil
	}
	a.musicCoverPending[path] = true
	a.musicCoverMu.Unlock()

	go func(p string) {
		var bmp *ui.Bitmap
		if data, err := audioplayer.ExtractCoverArt(p); err == nil && len(data) > 0 {
			if decoded, err := ui.DecodeBitmapScaled(data, 320); err == nil {
				bmp = decoded
			}
		}
		a.musicCoverMu.Lock()
		a.musicCovers[p] = bmp
		delete(a.musicCoverPending, p)
		a.musicCoverMu.Unlock()
		a.runOnUI(func() {})
	}(path)
	return nil
}

func (a *App) showVideoOSD(msg string) {
	seq := a.vidOSDSeq.Add(1)
	a.vidOSD = msg
	go func(s int64) {
		time.Sleep(1300 * time.Millisecond)
		a.runOnUI(func() {
			if a.vidOSDSeq.Load() == s {
				a.vidOSD = ""
			}
		})
	}(seq)
}

func (a *App) toggleVideoFullscreen() {
	a.vidFullscreen = !a.vidFullscreen
	a.vidControlsHidden = false
	a.vidManualHide = false
	a.vidLastMouseAt = time.Now()
	if a.win != nil {
		a.win.SetFullScreen(a.vidFullscreen)
	}
	if a.vidFullscreen {
		a.showVideoOSD("Fullscreen Theater (Esc to exit)")
	} else {
		a.showVideoOSD("Windowed Mode")
	}
}

func (a *App) scanVideoSiblings(abs string) {
	dir := filepath.Dir(abs)
	entries, err := os.ReadDir(dir)
	if err != nil {
		a.vidSiblings = []string{abs}
		a.vidIdx = 0
		return
	}
	var vids []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if model.MediaTypeForExt(p) == model.MediaVideo {
			vids = append(vids, p)
		}
	}
	slices.SortFunc(vids, func(x, y string) int {
		return strings.Compare(strings.ToLower(x), strings.ToLower(y))
	})
	idx := 0
	clean := filepath.Clean(abs)
	for i, p := range vids {
		if filepath.Clean(p) == clean {
			idx = i
			break
		}
	}
	if len(vids) == 0 {
		vids = []string{abs}
	}
	a.vidSiblings = vids
	a.vidIdx = idx
}

func (a *App) stepVideo(delta int) {
	if len(a.vidSiblings) <= 1 {
		return
	}
	n := len(a.vidSiblings)
	next := (a.vidIdx + delta%n + n) % n
	target := a.vidSiblings[next]
	if target != "" {
		_ = a.OpenPath(target)
	}
}

func (a *App) loadSubtitleDialog() {
	if a.video == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  "Load Subtitle File",
			Filters: []mygo.FileFilter{
				{Name: "Subtitles", Extensions: []string{"srt", "ass", "ssa", "vtt", "sub", "idx"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.runOnUI(func() {
			if a.video == nil {
				return
			}
			if err := a.video.AddSubtitle(paths[0]); err != nil {
				a.toast("Subtitle load failed: " + err.Error())
				return
			}
			a.showVideoOSD("Subtitle loaded: " + filepath.Base(paths[0]))
		})
	}()
}

func (a *App) captureVideoSnapshot() {
	if a.video == nil {
		return
	}
	dir := filepath.Dir(a.activePath)
	if home, err := os.UserHomeDir(); err == nil {
		pics := filepath.Join(home, "Pictures")
		if info, err := os.Stat(pics); err == nil && info.IsDir() {
			dir = pics
		}
	}
	base := strings.TrimSuffix(filepath.Base(a.activePath), filepath.Ext(a.activePath))
	if base == "" {
		base = "ploration-video"
	}
	dst := filepath.Join(dir, fmt.Sprintf("%s_%s.png", base, time.Now().Format("20060102_150405")))
	if err := a.video.Screenshot(dst); err != nil {
		a.toast("Snapshot failed: " + err.Error())
		return
	}
	a.showVideoOSD("Snapshot saved: " + filepath.Base(dst))
	a.toast("Saved snapshot to " + dst)
}

func (a *App) openDialogFile() {
	mode := a.suiteMode
	var filters []mygo.FileFilter
	switch mode {
	case model.ModeWave:
		filters = []mygo.FileFilter{{Name: "Music", Extensions: []string{"mp3", "flac", "ogg", "oga", "wav", "m4a", "aac", "opus"}}}
	case model.ModeVids:
		filters = []mygo.FileFilter{{Name: "Video", Extensions: []string{"mp4", "mkv", "webm", "mov", "avi", "m4v", "ts"}}}
	case model.ModeRead:
		filters = []mygo.FileFilter{{Name: "Documents & Code", Extensions: []string{"pdf", "docx", "doc", "odt", "rtf", "epub", "md", "markdown", "txt", "log", "json", "yaml", "yml", "toml", "go", "py", "js", "ts", "tsx", "rs", "c", "cpp", "h", "sql", "sh"}}}
	case model.ModeLens:
		filters = []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "webp", "gif", "bmp", "tif", "tiff"}}}
	default:
		filters = []mygo.FileFilter{
			{Name: "All Supported", Extensions: []string{"mp4", "mkv", "webm", "mov", "avi", "mp3", "flac", "ogg", "wav", "m4a", "aac", "pdf", "docx", "doc", "odt", "rtf", "md", "markdown", "epub", "txt", "log", "json", "yaml", "yml", "toml", "go", "py", "js", "ts", "tsx", "rs", "c", "cpp", "h", "sql", "sh", "png", "jpg", "jpeg", "webp", "gif", "zip", "tar", "gz", "tgz"}},
			{Name: "Video", Extensions: []string{"mp4", "mkv", "webm", "mov", "avi", "m4v"}},
			{Name: "Music", Extensions: []string{"mp3", "flac", "ogg", "wav", "m4a", "aac"}},
			{Name: "Documents & Code", Extensions: []string{"pdf", "docx", "doc", "odt", "rtf", "epub", "md", "markdown", "txt", "log", "json", "yaml", "yml", "toml", "go", "py", "js", "ts", "tsx", "rs", "c", "cpp", "h", "sql", "sh"}},
			{Name: "Archives", Extensions: []string{"zip", "tar", "gz", "tgz"}},
			{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"}},
		}
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  a.win,
			Title:   "Open File",
			Filters: filters,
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
			if a.suiteMode != model.ModeFiles {
				a.openFolderInCurrentMode(paths[0])
				return
			}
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
