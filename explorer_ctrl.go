package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ploration/internal/epub"
	"ploration/internal/explorer"
	"ploration/internal/model"
	"ploration/internal/pdf"
)

type TabLocation struct {
	Dir        string
	MediaPath  string
	RecentMode bool
}

type ExplorerTab struct {
	ID         int
	History    []TabLocation
	HistIdx    int
	Title      string
	View       explorer.ViewMode
	SortBy     explorer.SortField
	SortAsc    bool
	Entries    []explorer.Entry
	Loading    bool
	LoadErr    string
	SearchQ    string
	LastSearch string
	Searching  bool

	AddrEditing bool
	AddrBuf     string
	AddrFocus   bool

	Selected    map[string]bool
	Anchor      string
	LastClicked string

	RenPath        string
	RenBuf         string
	RenJustStarted bool
	RenErr         string

	ColWidths [4]float32
	Scroll    ui.ScrollState

	searchCancel context.CancelFunc
}

type ExplorerState struct {
	Tabs      []*ExplorerTab
	ActiveTab int
	NextTabID int

	Pins        []string
	QuickPlaces []explorer.QuickPlace
	Drives      []explorer.QuickPlace
	Tree        []*explorer.TreeNode

	ClipPaths []string
	ClipCut   bool

	Undo         *explorer.UndoManager
	Thumbs       *explorer.ThumbCache
	ThumbBitmaps map[string]*ui.Bitmap

	TrashFn        func(string) (string, error)
	OpenExternalFn func(string) error

	// Interactive dialogs & context menu state
	ConflictOpen     bool
	ConflictCh       chan explorer.ConflictReply
	Conflict         explorer.ConflictPrompt
	ConflictApplyAll bool

	ConfirmDelOpen      bool
	ConfirmDelPaths     []string
	ConfirmDelPermanent bool

	NewItemOpen bool
	NewItemDir  bool
	NewItemBuf  string
	NewItemErr  string

	ArchivePasswords map[string]string
	ArcPassOpen      bool
	ArcPassArchive   string
	ArcPassBuf       string
	ArcPassErr       string
	ArcPassRetry     func()

	PropsOpen    bool
	PropsLoading bool
	PropsData    explorer.Properties
	PropsErr     string
	PropsCancel  context.CancelFunc

	BatchActive   bool
	BatchProgress explorer.BatchProgress
	BatchCancel   context.CancelFunc

	CtxOpen   bool
	CtxTarget string // "" for empty folder canvas menu
	CtxX      float32
	CtxY      float32

	// Preview pane state
	PreviewKey     string
	PreviewEntry   *explorer.Entry
	PreviewLoading bool
	PreviewText    string
	PreviewMeta    []string
	PreviewBmp     *ui.Bitmap
	PreviewErr     string
	PreviewCancel  context.CancelFunc

	// Marquee drag selection box (relative to file scroll container)
	MarqueeActive bool
	MarqueeStart  ui.Point
	MarqueeCur    ui.Point

	// Internal drag-and-drop move state
	DragPaths      []string
	DragHoverDir   string
	DragPendingDst string
	DragSeenFrame  bool

	// Breadcrumb chevron subfolder dropdown state
	ChevOpen    bool
	ChevDir     string
	ChevSubdirs []explorer.Entry
	ChevX       float32
	ChevY       float32

	// Details column resize tracking
	ColDragCol    int
	ColDragStartW float32

	MultiSelectMobile bool
}

func (a *App) initExplorer() {
	home, _ := os.UserHomeDir()
	startDir := a.cfg.LastFolder
	if startDir == "" {
		startDir = home
	}
	if startDir == "" {
		startDir, _ = os.Getwd()
	}

	var pins []string
	if a.store != nil {
		if loaded, err := a.store.LoadPinnedFolders(); err == nil {
			pins = loaded
		}
	}

	trashFn := mygo.Shell.TrashItemResult
	if runtime.GOOS == "linux" {
		trashFn = explorer.TrashOS
	}

	exp := &ExplorerState{
		NextTabID:      1,
		Pins:           pins,
		QuickPlaces:    explorer.QuickPlaces(pins),
		Drives:         explorer.ListDrives(),
		Undo:           explorer.NewUndoManager(50),
		ThumbBitmaps:   make(map[string]*ui.Bitmap),
		TrashFn:        trashFn,
		OpenExternalFn: mygo.Shell.OpenPath,
	}
	exp.Thumbs = explorer.NewThumbCache(func() {
		a.runOnUI(func() {})
	})
	exp.buildTreeRoots()
	a.exp = exp
	if a.cfg.ShowPreview {
		a.rightTab = 4
	}

	a.NewTab(startDir)
}

func (e *ExplorerState) buildTreeRoots() {
	e.Tree = nil
	home, _ := os.UserHomeDir()
	if home != "" {
		node := &explorer.TreeNode{Name: filepath.Base(home), Path: home}
		e.Tree = append(e.Tree, node)
	}
	for _, d := range e.Drives {
		if d.Path == home {
			continue
		}
		e.Tree = append(e.Tree, &explorer.TreeNode{Name: d.Label, Path: d.Path})
	}
}

func (a *App) expTab() *ExplorerTab {
	if a.exp == nil || len(a.exp.Tabs) == 0 {
		return nil
	}
	idx := min(max(a.exp.ActiveTab, 0), len(a.exp.Tabs)-1)
	return a.exp.Tabs[idx]
}

func (t *ExplorerTab) location() TabLocation {
	if len(t.History) == 0 || t.HistIdx < 0 || t.HistIdx >= len(t.History) {
		return TabLocation{}
	}
	return t.History[t.HistIdx]
}

func (a *App) defaultExplorerView() explorer.ViewMode {
	switch explorer.ViewMode(a.cfg.ExplorerView) {
	case explorer.ViewList, explorer.ViewGrid:
		return explorer.ViewMode(a.cfg.ExplorerView)
	default:
		return explorer.ViewDetails
	}
}

func (a *App) NewTab(dir string) *ExplorerTab {
	if dir == "" {
		dir = "/"
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			dir = h
		}
	}
	id := a.exp.NextTabID
	a.exp.NextTabID++
	tab := &ExplorerTab{
		ID:        id,
		View:      a.defaultExplorerView(),
		SortBy:    explorer.SortName,
		SortAsc:   true,
		Selected:  make(map[string]bool),
		ColWidths: [4]float32{300, 148, 128, 86},
	}
	a.exp.Tabs = append(a.exp.Tabs, tab)
	a.exp.ActiveTab = len(a.exp.Tabs) - 1
	a.navigateTab(tab, TabLocation{Dir: dir}, true)
	return tab
}

func (a *App) CloseTab(idx int) {
	if a.exp == nil || idx < 0 || idx >= len(a.exp.Tabs) {
		return
	}
	tab := a.exp.Tabs[idx]
	if tab.searchCancel != nil {
		tab.searchCancel()
	}
	if len(a.exp.Tabs) == 1 {
		a.navigateTab(tab, TabLocation{RecentMode: false, Dir: homeOrRoot()}, true)
		return
	}
	a.exp.Tabs = append(a.exp.Tabs[:idx], a.exp.Tabs[idx+1:]...)
	if a.exp.ActiveTab >= len(a.exp.Tabs) {
		a.exp.ActiveTab = len(a.exp.Tabs) - 1
	}
	a.syncActiveTabMedia()
}

func (a *App) SwitchTab(idx int) {
	if a.exp == nil || idx < 0 || idx >= len(a.exp.Tabs) {
		return
	}
	a.exp.ActiveTab = idx
	a.exp.CtxOpen = false
	a.syncActiveTabMedia()
}

func (a *App) NextTab() {
	if a.exp == nil || len(a.exp.Tabs) <= 1 {
		return
	}
	a.SwitchTab((a.exp.ActiveTab + 1) % len(a.exp.Tabs))
}

func (a *App) navigateTab(tab *ExplorerTab, loc TabLocation, push bool) {
	if tab == nil {
		return
	}
	if loc.Dir != "" && !loc.RecentMode {
		loc.Dir = explorer.NormalizeDirPath(loc.Dir)
	}
	if push {
		if tab.HistIdx >= 0 && tab.HistIdx+1 < len(tab.History) {
			tab.History = append([]TabLocation(nil), tab.History[:tab.HistIdx+1]...)
		}
		tab.History = append(tab.History, loc)
		tab.HistIdx = len(tab.History) - 1
	}
	tab.AddrEditing = false
	tab.RenPath = ""
	tab.Selected = make(map[string]bool)
	tab.Anchor = ""
	tab.SearchQ = ""
	tab.LastSearch = ""
	if tab.searchCancel != nil {
		tab.searchCancel()
		tab.searchCancel = nil
	}
	a.exp.CtxOpen = false

	if loc.RecentMode {
		tab.Title = "Recent Media"
		tab.LoadErr = ""
		tab.Loading = false
		if tab == a.expTab() {
			a.clearActiveViewerState()
			a.updateWindowTitle("Recent Media")
		}
		return
	}
	if loc.MediaPath != "" {
		tab.Title = filepath.Base(loc.MediaPath)
		if tab == a.expTab() {
			_ = a.openMediaFile(loc.MediaPath)
		}
		return
	}

	if tab == a.expTab() {
		a.clearActiveViewerState()
	}
	a.cfg.LastFolder = loc.Dir
	a.saveSettings()
	a.loadTabDirectory(tab, loc.Dir)
	a.scanFolderFiles(loc.Dir)
	if tab == a.expTab() {
		a.updateWindowTitle(tab.Title)
	}
}

func (a *App) clearActiveViewerState() {
	a.saveProgress()
	a.closeActiveMedia()
	a.activePath = ""
	a.activeTitle = ""
	a.activeType = ""
	a.loadErr = ""
	if a.cfg.ShowPreview {
		a.rightTab = 4
	}
}

func (a *App) updateWindowTitle(title string) {
	if a.win == nil {
		return
	}
	if title == "" {
		a.win.SetTitle("Ploration")
		return
	}
	a.win.SetTitle(title + " - Ploration")
}

func (a *App) syncActiveTabMedia() {
	tab := a.expTab()
	if tab == nil {
		return
	}
	loc := tab.location()
	if loc.RecentMode {
		a.clearActiveViewerState()
		a.updateWindowTitle("Recent Media")
		return
	}
	if loc.MediaPath != "" {
		if a.activePath != loc.MediaPath {
			_ = a.openMediaFile(loc.MediaPath)
		} else {
			a.updateWindowTitle(a.activeTitle)
		}
		return
	}
	a.clearActiveViewerState()
	a.loadTabDirectory(tab, loc.Dir)
	a.updateWindowTitle(tab.Title)
}

func (a *App) loadTabDirectory(tab *ExplorerTab, dir string) {
	if tab == nil || dir == "" {
		return
	}
	tab.Title = explorer.DisplayDirTitle(dir)
	tab.AddrBuf = dir
	tab.LoadErr = ""
	ents, err := explorer.ListDir(dir, a.cfg.ShowHidden, tab.SortBy, tab.SortAsc)
	if err != nil {
		tab.Entries = nil
		tab.LoadErr = err.Error()
		return
	}
	tab.Entries = ents
	a.syncPreviewForSelection(tab)
}

func (a *App) RefreshActiveTab() {
	tab := a.expTab()
	if tab == nil {
		return
	}
	loc := tab.location()
	if loc.MediaPath != "" || loc.RecentMode {
		return
	}
	if strings.TrimSpace(tab.SearchQ) != "" {
		a.runTabSearch(tab, tab.SearchQ)
		return
	}
	a.loadTabDirectory(tab, loc.Dir)
}

func (a *App) GoBack() {
	tab := a.expTab()
	if tab == nil || tab.HistIdx <= 0 {
		return
	}
	tab.HistIdx--
	a.navigateTab(tab, tab.History[tab.HistIdx], false)
}

func (a *App) GoForward() {
	tab := a.expTab()
	if tab == nil || tab.HistIdx+1 >= len(tab.History) {
		return
	}
	tab.HistIdx++
	a.navigateTab(tab, tab.History[tab.HistIdx], false)
}

func (a *App) GoUp() {
	tab := a.expTab()
	if tab == nil {
		return
	}
	loc := tab.location()
	if loc.MediaPath != "" {
		parent := filepath.Dir(loc.MediaPath)
		if _, _, isArc := explorer.SplitArchivePath(loc.MediaPath); isArc {
			if p, ok := explorer.ParentDir(loc.MediaPath); ok {
				parent = p
			}
		}
		a.navigateTab(tab, TabLocation{Dir: parent}, true)
		return
	}
	if loc.RecentMode {
		return
	}
	if parent, ok := explorer.ParentDir(loc.Dir); ok {
		a.navigateTab(tab, TabLocation{Dir: parent}, true)
	}
}

func (a *App) OpenExplorerDir(dir string) {
	if a.suiteMode != model.ModeFiles {
		a.openFolderInCurrentMode(dir)
		return
	}
	tab := a.expTab()
	if tab == nil {
		a.NewTab(dir)
		return
	}
	a.navigateTab(tab, TabLocation{Dir: dir}, true)
}

func (a *App) OpenRecentMediaView() {
	if a.suiteMode != model.ModeFiles {
		a.clearActiveMediaForModeHome()
		return
	}
	tab := a.expTab()
	if tab == nil {
		tab = a.NewTab("")
	}
	a.navigateTab(tab, TabLocation{RecentMode: true}, true)
}

func (a *App) OpenEntry(e explorer.Entry) {
	if e.IsDir {
		a.OpenExplorerDir(e.Path)
		return
	}
	if e.IsArchive {
		a.OpenExplorerDir(explorer.JoinArchivePath(e.Path, ""))
		return
	}
	if e.MediaType != model.MediaUnknown {
		tabDir := filepath.Dir(e.Path)
		if _, _, isArc := explorer.SplitArchivePath(e.Path); isArc {
			if p, ok := explorer.ParentDir(e.Path); ok {
				tabDir = p
			}
		}
		tab := a.expTab()
		if tab == nil {
			tab = a.NewTab(tabDir)
		}
		a.navigateTab(tab, TabLocation{Dir: tabDir, MediaPath: e.Path}, true)
		return
	}
	if a.exp.OpenExternalFn != nil {
		openTarget := e.Path
		if arcFile, _, isArc := explorer.SplitArchivePath(e.Path); isArc {
			mat, err := explorer.MaterializeArchiveEntryWithPassword(e.Path, "", a.archivePasswordFor(arcFile))
			if err != nil {
				if errors.Is(err, explorer.ErrArchivePasswordRequired) || errors.Is(err, explorer.ErrWrongArchivePassword) {
					if errors.Is(err, explorer.ErrWrongArchivePassword) {
						a.clearArchivePassword(arcFile)
					}
					entCopy := e
					a.promptArchivePassword(arcFile, func() { a.OpenEntry(entCopy) })
					return
				}
				a.toast("Could not extract archive entry: " + err.Error())
				return
			}
			openTarget = mat
		}
		if err := a.exp.OpenExternalFn(openTarget); err != nil {
			a.toast("Could not open with OS app: " + err.Error())
		} else {
			a.toast("Opened " + e.Name + " in external app")
		}
	}
}

func (a *App) OpenPathInNewTab(path string) {
	if path == "" || a.exp == nil {
		return
	}
	if isDirPath(path) {
		a.NewTab(path)
		return
	}
	if explorer.IsArchiveExt(path) {
		a.NewTab(explorer.JoinArchivePath(path, ""))
		return
	}
	if _, _, isArc := explorer.SplitArchivePath(path); isArc && a.isEntryDir(path) {
		a.NewTab(path)
		return
	}
	if model.MediaTypeForExt(path) != model.MediaUnknown {
		dir := filepath.Dir(path)
		if _, _, isArc := explorer.SplitArchivePath(path); isArc {
			if p, ok := explorer.ParentDir(path); ok {
				dir = p
			}
		}
		id := a.exp.NextTabID
		a.exp.NextTabID++
		tab := &ExplorerTab{
			ID:        id,
			View:      a.defaultExplorerView(),
			SortBy:    explorer.SortName,
			SortAsc:   true,
			Selected:  make(map[string]bool),
			ColWidths: [4]float32{300, 148, 128, 86},
			History:   []TabLocation{{Dir: dir}},
			HistIdx:   0,
		}
		a.exp.Tabs = append(a.exp.Tabs, tab)
		a.exp.ActiveTab = len(a.exp.Tabs) - 1
		a.navigateTab(tab, TabLocation{Dir: dir, MediaPath: path}, true)
		return
	}
	if a.exp.OpenExternalFn != nil {
		openTarget := path
		if _, _, isArc := explorer.SplitArchivePath(path); isArc {
			mat, err := explorer.MaterializeArchiveEntry(path, "")
			if err != nil {
				a.toast("Could not extract archive entry: " + err.Error())
				return
			}
			openTarget = mat
		}
		if err := a.exp.OpenExternalFn(openTarget); err != nil {
			a.toast("Could not open with OS app: " + err.Error())
		}
	}
}

func (a *App) OpenBreadcrumbChevron(dir string, x, y float32) {
	if a.exp == nil || dir == "" {
		return
	}
	if a.exp.ChevOpen && a.exp.ChevDir == dir {
		a.exp.ChevOpen = false
		return
	}
	subs, err := explorer.ListSubdirs(dir, a.cfg.ShowHidden)
	if err != nil {
		a.toast("Could not list subfolders: " + err.Error())
		return
	}
	a.exp.ChevDir = dir
	a.exp.ChevSubdirs = subs
	a.exp.ChevX = x
	a.exp.ChevY = y
	a.exp.ChevOpen = true
}

func (a *App) SetTabViewMode(mode explorer.ViewMode) {
	tab := a.expTab()
	if tab != nil {
		tab.View = mode
	}
	a.cfg.ExplorerView = string(mode)
	a.saveSettings()
}

func (a *App) ToggleTabSort(field explorer.SortField) {
	tab := a.expTab()
	if tab == nil {
		return
	}
	if tab.SortBy == field {
		tab.SortAsc = !tab.SortAsc
	} else {
		tab.SortBy = field
		tab.SortAsc = true
	}
	explorer.SortEntries(tab.Entries, tab.SortBy, tab.SortAsc)
}

func (a *App) runTabSearch(tab *ExplorerTab, query string) {
	if tab == nil {
		return
	}
	loc := tab.location()
	if loc.Dir == "" || loc.RecentMode || loc.MediaPath != "" {
		return
	}
	if tab.searchCancel != nil {
		tab.searchCancel()
		tab.searchCancel = nil
	}
	q := strings.TrimSpace(query)
	tab.LastSearch = q
	if q == "" {
		tab.Searching = false
		a.loadTabDirectory(tab, loc.Dir)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	tab.searchCancel = cancel
	tab.Searching = true
	dir := loc.Dir
	showHidden := a.cfg.ShowHidden
	go func() {
		found, err := explorer.SearchDir(ctx, dir, q, showHidden, 300)
		a.runOnUI(func() {
			if ctx.Err() != nil {
				return
			}
			tab.Searching = false
			if err != nil {
				tab.LoadErr = err.Error()
				return
			}
			tab.Entries = found
			tab.LoadErr = ""
		})
	}()
}

// Selection helpers matching Windows File Explorer semantics.
func (a *App) SelectEntry(tab *ExplorerTab, path string, ctrl, shift bool) {
	if tab == nil {
		return
	}
	if tab.Selected == nil {
		tab.Selected = make(map[string]bool)
	}
	if shift && tab.Anchor != "" {
		iAnchor, iTarget := -1, -1
		for i, ent := range tab.Entries {
			if ent.Path == tab.Anchor {
				iAnchor = i
			}
			if ent.Path == path {
				iTarget = i
			}
		}
		if iAnchor >= 0 && iTarget >= 0 {
			if !ctrl {
				clear(tab.Selected)
			}
			lo, hi := min(iAnchor, iTarget), max(iAnchor, iTarget)
			for i := lo; i <= hi; i++ {
				tab.Selected[tab.Entries[i].Path] = true
			}
			tab.LastClicked = path
			a.syncPreviewForSelection(tab)
			return
		}
	}
	if ctrl {
		if tab.Selected[path] {
			delete(tab.Selected, path)
		} else {
			tab.Selected[path] = true
			tab.Anchor = path
		}
	} else {
		clear(tab.Selected)
		tab.Selected[path] = true
		tab.Anchor = path
	}
	tab.LastClicked = path
	a.syncPreviewForSelection(tab)
}

func (a *App) SelectAll(tab *ExplorerTab) {
	if tab == nil {
		return
	}
	if tab.Selected == nil {
		tab.Selected = make(map[string]bool)
	}
	for _, ent := range tab.Entries {
		tab.Selected[ent.Path] = true
	}
	a.syncPreviewForSelection(tab)
}

func (a *App) ClearSelection(tab *ExplorerTab) {
	if tab == nil {
		return
	}
	clear(tab.Selected)
	tab.Anchor = ""
	a.syncPreviewForSelection(tab)
}

func (a *App) SelectedPaths(tab *ExplorerTab) []string {
	if tab == nil {
		return nil
	}
	var out []string
	for _, ent := range tab.Entries {
		if tab.Selected[ent.Path] {
			out = append(out, ent.Path)
		}
	}
	return out
}

func (a *App) SelectionSummary(tab *ExplorerTab) (total int, selCount int, selBytes int64) {
	if tab == nil {
		return 0, 0, 0
	}
	total = len(tab.Entries)
	for _, ent := range tab.Entries {
		if tab.Selected[ent.Path] {
			selCount++
			if !ent.IsDir {
				selBytes += ent.Size
			}
		}
	}
	return total, selCount, selBytes
}

func (a *App) StartInlineRename(tab *ExplorerTab, path string) {
	if tab == nil || path == "" {
		return
	}
	if _, _, isArc := explorer.SplitArchivePath(path); isArc {
		a.toast("Archives are read-only")
		return
	}
	tab.RenPath = path
	tab.RenBuf = filepath.Base(path)
	tab.RenErr = ""
	tab.RenJustStarted = true
}

func (a *App) CommitInlineRename(tab *ExplorerTab) {
	if tab == nil || tab.RenPath == "" {
		return
	}
	oldPath := tab.RenPath
	newName := strings.TrimSpace(tab.RenBuf)
	if newName == filepath.Base(oldPath) {
		tab.RenPath = ""
		tab.RenErr = ""
		return
	}
	newPath, err := explorer.Rename(oldPath, newName)
	if err != nil {
		tab.RenErr = err.Error()
		a.toast("Rename failed: " + err.Error())
		return
	}
	a.exp.Undo.Push("Rename", explorer.UndoAction{
		Kind:  explorer.UndoRename,
		Src:   oldPath,
		Dst:   newPath,
		IsDir: isDirPath(newPath),
	})
	a.exp.Thumbs.Invalidate(oldPath)
	tab.RenPath = ""
	tab.RenErr = ""
	a.RefreshActiveTab()
	clear(tab.Selected)
	tab.Selected[newPath] = true
	tab.Anchor = newPath
	a.toast("Renamed to " + filepath.Base(newPath))
}

func (a *App) CancelInlineRename(tab *ExplorerTab) {
	if tab != nil {
		tab.RenPath = ""
		tab.RenErr = ""
	}
}

func (a *App) OpenNewItemDialog(isDir bool) {
	tab := a.expTab()
	if tab != nil {
		if _, _, isArc := explorer.SplitArchivePath(tab.location().Dir); isArc {
			a.toast("Archives are read-only")
			return
		}
	}
	a.exp.NewItemOpen = true
	a.exp.NewItemDir = isDir
	base := "New Folder"
	if !isDir {
		base = "New Document.txt"
	}
	if tab != nil && tab.location().Dir != "" {
		base = explorer.UniqueName(tab.location().Dir, base, isDir)
	}
	a.exp.NewItemBuf = base
	a.exp.NewItemErr = ""
}

func (a *App) SubmitNewItem() {
	tab := a.expTab()
	if tab == nil {
		return
	}
	dir := tab.location().Dir
	if dir == "" {
		return
	}
	name := strings.TrimSpace(a.exp.NewItemBuf)
	var created string
	var err error
	var kind explorer.UndoKind
	var lbl string
	if a.exp.NewItemDir {
		created, err = explorer.CreateFolder(dir, name)
		kind = explorer.UndoCreateFolder
		lbl = "New Folder"
	} else {
		created, err = explorer.CreateFile(dir, name)
		kind = explorer.UndoCreateFile
		lbl = "New File"
	}
	if err != nil {
		a.exp.NewItemErr = err.Error()
		return
	}
	a.exp.NewItemOpen = false
	a.exp.Undo.Push(lbl, explorer.UndoAction{Kind: kind, Dst: created, IsDir: a.exp.NewItemDir})
	a.RefreshActiveTab()
	clear(tab.Selected)
	tab.Selected[created] = true
	tab.Anchor = created
	a.toast("Created " + filepath.Base(created))
}

func (a *App) CopySelection(cut bool) {
	tab := a.expTab()
	paths := a.SelectedPaths(tab)
	if len(paths) == 0 {
		a.toast("Select one or more items first")
		return
	}
	hasVirtual := false
	for _, p := range paths {
		if _, _, ok := explorer.SplitArchivePath(p); ok {
			hasVirtual = true
			break
		}
	}
	if cut && hasVirtual {
		a.toast("Archives are read-only; use Copy or Extract")
		return
	}
	a.exp.ClipPaths = append([]string(nil), paths...)
	a.exp.ClipCut = cut
	if a.win != nil && !hasVirtual {
		_ = mygo.Clipboard.WriteFiles(paths...)
	}
	if cut {
		a.toast(fmt.Sprintf("Cut %d item(s) to clipboard", len(paths)))
	} else {
		a.toast(fmt.Sprintf("Copied %d item(s) to clipboard", len(paths)))
	}
}

func (a *App) CopyAsPath() {
	paths := a.SelectedPaths(a.expTab())
	if len(paths) == 0 {
		a.toast("No items selected")
		return
	}
	joined := strings.Join(paths, "\n")
	if a.win != nil {
		mygo.Clipboard.WriteText(joined)
	}
	a.toast(fmt.Sprintf("Copied %d path(s)", len(paths)))
}

func (a *App) PasteIntoActiveDir() {
	tab := a.expTab()
	if tab == nil {
		return
	}
	dir := tab.location().Dir
	if dir == "" || tab.location().RecentMode || tab.location().MediaPath != "" {
		return
	}
	a.PasteIntoDir(dir)
}

func (a *App) PasteIntoDir(dstDir string) {
	if _, _, inArc := explorer.SplitArchivePath(dstDir); inArc {
		a.toast("Archives are read-only")
		return
	}
	srcs := append([]string(nil), a.exp.ClipPaths...)
	move := a.exp.ClipCut
	if len(srcs) == 0 && a.win != nil {
		if sysFiles, err := mygo.Clipboard.ReadFiles(); err == nil && len(sysFiles) > 0 {
			srcs = sysFiles
			move = false
		}
	}
	if len(srcs) == 0 {
		a.toast("Clipboard has no files to paste")
		return
	}
	var virtualSrcs []string
	for _, s := range srcs {
		if _, _, ok := explorer.SplitArchivePath(s); ok {
			virtualSrcs = append(virtualSrcs, s)
		}
	}
	if len(virtualSrcs) > 0 && len(virtualSrcs) == len(srcs) {
		a.ExtractVirtualEntries(virtualSrcs, dstDir, nil)
		return
	}
	a.RunCopyOrMove(srcs, dstDir, move, func() {
		if move {
			a.exp.ClipPaths = nil
			a.exp.ClipCut = false
		}
	})
}

func (a *App) RunCopyOrMove(srcs []string, dstDir string, move bool, onSuccess func()) {
	if a.exp.BatchActive {
		a.toast("Another file operation is already running")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.exp.BatchActive = true
	a.exp.BatchCancel = cancel
	opLabel := "Copy"
	if move {
		opLabel = "Move"
	}
	a.exp.BatchProgress = explorer.BatchProgress{Op: opLabel, Total: len(srcs)}

	go func() {
		defer cancel()
		resolve := func(prompt explorer.ConflictPrompt) explorer.ConflictReply {
			ch := make(chan explorer.ConflictReply, 1)
			a.runOnUI(func() {
				a.exp.Conflict = prompt
				a.exp.ConflictCh = ch
				a.exp.ConflictApplyAll = false
				a.exp.ConflictOpen = true
			})
			select {
			case rep := <-ch:
				return rep
			case <-ctx.Done():
				return explorer.ConflictReply{Cancel: true}
			}
		}
		progress := func(p explorer.BatchProgress) {
			a.runOnUI(func() {
				a.exp.BatchProgress = p
			})
		}
		res, err := explorer.CopyOrMove(ctx, srcs, dstDir, move, resolve, progress)
		a.runOnUI(func() {
			a.exp.BatchActive = false
			a.exp.BatchCancel = nil
			a.exp.ConflictOpen = false
			a.exp.ConflictCh = nil
			if res.Canceled {
				a.toast(opLabel + " canceled")
				a.RefreshActiveTab()
				return
			}
			if err != nil {
				a.toast(opLabel + " failed: " + err.Error())
				a.RefreshActiveTab()
				return
			}
			if len(res.Undos) > 0 {
				a.exp.Undo.Push(opLabel, res.Undos...)
			}
			if onSuccess != nil {
				onSuccess()
			}
			a.RefreshActiveTab()
			if len(res.Created) > 0 {
				if tab := a.expTab(); tab != nil && tab.location().Dir == dstDir {
					clear(tab.Selected)
					for _, c := range res.Created {
						tab.Selected[c] = true
					}
				}
			}
			a.toast(fmt.Sprintf("%s finished (%d completed, %d skipped)", opLabel, res.Completed, res.Skipped))
		})
	}()
}

func (a *App) ReplyConflict(choice explorer.ConflictChoice, cancel bool) {
	ch := a.exp.ConflictCh
	applyAll := a.exp.ConflictApplyAll
	a.exp.ConflictOpen = false
	a.exp.ConflictCh = nil
	if ch != nil {
		ch <- explorer.ConflictReply{Choice: choice, ApplyAll: applyAll, Cancel: cancel}
	}
}

func (a *App) DeleteSelection(permanent bool) {
	paths := a.SelectedPaths(a.expTab())
	if len(paths) == 0 {
		a.toast("Select items to delete")
		return
	}
	for _, p := range paths {
		if _, _, ok := explorer.SplitArchivePath(p); ok {
			a.toast("Archives are read-only")
			return
		}
	}
	if permanent {
		a.exp.ConfirmDelPaths = paths
		a.exp.ConfirmDelPermanent = true
		a.exp.ConfirmDelOpen = true
		return
	}
	undos, err := explorer.TrashItems(paths, a.exp.TrashFn)
	if len(undos) > 0 {
		a.exp.Undo.Push("Move to Trash", undos...)
	}
	a.RefreshActiveTab()
	if err != nil {
		a.toast("Trash partial failure: " + err.Error())
		return
	}
	a.toast(fmt.Sprintf("Moved %d item(s) to Trash", len(paths)))
}

func (a *App) ConfirmPermanentDelete() {
	paths := a.exp.ConfirmDelPaths
	a.exp.ConfirmDelOpen = false
	a.exp.ConfirmDelPaths = nil
	if len(paths) == 0 {
		return
	}
	if err := explorer.PermanentDelete(paths); err != nil {
		a.toast("Delete failed: " + err.Error())
		a.RefreshActiveTab()
		return
	}
	a.RefreshActiveTab()
	a.toast(fmt.Sprintf("Permanently deleted %d item(s)", len(paths)))
}

func (a *App) UndoLast() {
	if !a.exp.Undo.CanUndo() {
		a.toast("Nothing to undo")
		return
	}
	msg, err := a.exp.Undo.Undo(a.exp.TrashFn)
	a.RefreshActiveTab()
	if err != nil {
		a.toast("Undo failed: " + err.Error())
		return
	}
	a.toast(msg)
}

func (a *App) RedoLast() {
	if !a.exp.Undo.CanRedo() {
		a.toast("Nothing to redo")
		return
	}
	msg, err := a.exp.Undo.Redo(a.exp.TrashFn)
	a.RefreshActiveTab()
	if err != nil {
		a.toast("Redo failed: " + err.Error())
		return
	}
	a.toast(msg)
}

func (a *App) CompressSelectionZIP() {
	tab := a.expTab()
	paths := a.SelectedPaths(tab)
	if tab == nil || len(paths) == 0 {
		a.toast("Select items to compress")
		return
	}
	dir := tab.location().Dir
	if _, _, inArc := explorer.SplitArchivePath(dir); inArc {
		a.toast("Archives are read-only")
		return
	}
	base := "archive.zip"
	if len(paths) == 1 {
		stem, _ := explorer.SplitStemExt(filepath.Base(paths[0]), isDirPath(paths[0]))
		base = stem + ".zip"
	}
	name := explorer.UniqueName(dir, base, false)
	destZip := filepath.Join(dir, name)
	if a.exp.BatchActive {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.exp.BatchActive = true
	a.exp.BatchCancel = cancel
	a.exp.BatchProgress = explorer.BatchProgress{Op: "Compress", Total: len(paths)}
	go func() {
		defer cancel()
		err := explorer.CompressZIP(ctx, paths, destZip, func(p explorer.BatchProgress) {
			a.runOnUI(func() { a.exp.BatchProgress = p })
		})
		a.runOnUI(func() {
			a.exp.BatchActive = false
			a.exp.BatchCancel = nil
			if err != nil {
				a.toast("Compress failed: " + err.Error())
				return
			}
			a.RefreshActiveTab()
			a.toast("Created " + name)
		})
	}()
}

func (a *App) ExtractSelectedZIP() {
	a.ExtractArchiveAction(false)
}

func (a *App) ExtractArchiveAction(onlySelected bool) {
	tab := a.expTab()
	if tab == nil {
		return
	}
	loc := tab.location()
	paths := a.SelectedPaths(tab)
	var arcFile string
	var targets []string

	if af, _, inArc := explorer.SplitArchivePath(loc.Dir); inArc {
		arcFile = af
		if onlySelected {
			for _, p := range paths {
				if paf, inner, ok := explorer.SplitArchivePath(p); ok && paf == arcFile && inner != "" {
					targets = append(targets, inner)
				}
			}
			if len(targets) == 0 {
				a.toast("Select items inside the archive to extract")
				return
			}
		}
	} else {
		if len(paths) != 1 || !explorer.IsArchiveExt(paths[0]) {
			a.toast("Select a single archive (.zip, .tar, .tar.gz, .tgz) to extract")
			return
		}
		arcFile = paths[0]
	}

	stem, _ := explorer.SplitStemExt(filepath.Base(arcFile), false)
	if stem == "" {
		stem = "extracted"
	}
	outName := explorer.UniqueName(filepath.Dir(arcFile), stem, true)
	outDir := filepath.Join(filepath.Dir(arcFile), outName)
	a.runExtractArchive(arcFile, targets, outDir, "Extracted to "+outName, func(err error) {
		if errors.Is(err, explorer.ErrArchivePasswordRequired) || errors.Is(err, explorer.ErrWrongArchivePassword) {
			if errors.Is(err, explorer.ErrWrongArchivePassword) {
				a.clearArchivePassword(arcFile)
			}
			a.promptArchivePassword(arcFile, func() { a.ExtractArchiveAction(onlySelected) })
		}
	})
}

func (a *App) ExtractVirtualEntries(virtualPaths []string, destDir string, onDone func(error)) {
	if len(virtualPaths) == 0 || destDir == "" {
		return
	}
	// Group by source archive preserving order
	groups := make(map[string][]string)
	var archives []string
	for _, vp := range virtualPaths {
		af, inner, ok := explorer.SplitArchivePath(vp)
		if !ok {
			continue
		}
		if _, exists := groups[af]; !exists {
			archives = append(archives, af)
		}
		if inner != "" {
			groups[af] = append(groups[af], inner)
		}
	}
	if len(archives) == 0 {
		return
	}
	if a.exp.BatchActive {
		a.toast("Another file operation is already running")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.exp.BatchActive = true
	a.exp.BatchCancel = cancel
	a.exp.BatchProgress = explorer.BatchProgress{Op: "Extract", Total: len(virtualPaths)}
	go func() {
		defer cancel()
		var firstErr error
		var lockedArc string
		for _, af := range archives {
			pw := a.archivePasswordFor(af)
			if err := explorer.ExtractArchiveWithPassword(ctx, af, groups[af], destDir, pw, func(p explorer.BatchProgress) {
				a.runOnUI(func() { a.exp.BatchProgress = p })
			}); err != nil && firstErr == nil {
				firstErr = err
				lockedArc = af
			}
		}
		a.runOnUI(func() {
			a.exp.BatchActive = false
			a.exp.BatchCancel = nil
			if firstErr != nil {
				if (errors.Is(firstErr, explorer.ErrArchivePasswordRequired) || errors.Is(firstErr, explorer.ErrWrongArchivePassword)) && lockedArc != "" {
					if errors.Is(firstErr, explorer.ErrWrongArchivePassword) {
						a.clearArchivePassword(lockedArc)
					}
					vpCopy := append([]string(nil), virtualPaths...)
					a.promptArchivePassword(lockedArc, func() { a.ExtractVirtualEntries(vpCopy, destDir, onDone) })
					return
				}
				a.toast("Extract failed: " + firstErr.Error())
			} else {
				a.RefreshActiveTab()
				a.toast(fmt.Sprintf("Extracted %d item(s)", len(virtualPaths)))
			}
			if onDone != nil {
				onDone(firstErr)
			}
		})
	}()
}

func (a *App) runExtractArchive(arcFile string, targets []string, outDir, okMsg string, onDone func(error)) {
	if a.exp.BatchActive {
		a.toast("Another file operation is already running")
		return
	}
	pw := a.archivePasswordFor(arcFile)
	ctx, cancel := context.WithCancel(context.Background())
	a.exp.BatchActive = true
	a.exp.BatchCancel = cancel
	a.exp.BatchProgress = explorer.BatchProgress{Op: "Extract", Total: max(len(targets), 1)}
	go func() {
		defer cancel()
		err := explorer.ExtractArchiveWithPassword(ctx, arcFile, targets, outDir, pw, func(p explorer.BatchProgress) {
			a.runOnUI(func() { a.exp.BatchProgress = p })
		})
		a.runOnUI(func() {
			a.exp.BatchActive = false
			a.exp.BatchCancel = nil
			if err != nil {
				if !(errors.Is(err, explorer.ErrArchivePasswordRequired) || errors.Is(err, explorer.ErrWrongArchivePassword)) {
					a.toast("Extract failed: " + err.Error())
				}
			} else {
				a.RefreshActiveTab()
				if okMsg != "" {
					a.toast(okMsg)
				}
			}
			if onDone != nil {
				onDone(err)
			}
		})
	}()
}

func (a *App) archivePasswordFor(arcFile string) string {
	if a.exp == nil || arcFile == "" || a.exp.ArchivePasswords == nil {
		return ""
	}
	return a.exp.ArchivePasswords[filepath.Clean(arcFile)]
}

func (a *App) clearArchivePassword(arcFile string) {
	if a.exp != nil && a.exp.ArchivePasswords != nil && arcFile != "" {
		delete(a.exp.ArchivePasswords, filepath.Clean(arcFile))
	}
}

func (a *App) promptArchivePassword(arcFile string, retryFn func()) {
	if a.exp == nil || arcFile == "" {
		return
	}
	a.exp.ArcPassArchive = filepath.Clean(arcFile)
	a.exp.ArcPassBuf = ""
	a.exp.ArcPassErr = ""
	a.exp.ArcPassRetry = retryFn
	a.exp.ArcPassOpen = true
}

func (a *App) SubmitArchivePassword() {
	if a.exp == nil || a.exp.ArcPassArchive == "" {
		return
	}
	pw := a.exp.ArcPassBuf
	if pw == "" {
		a.exp.ArcPassErr = "Enter a password to unlock"
		return
	}
	if err := explorer.VerifyArchivePassword(a.exp.ArcPassArchive, pw); err != nil {
		if errors.Is(err, explorer.ErrWrongArchivePassword) {
			a.exp.ArcPassErr = "Incorrect archive password"
		} else {
			a.exp.ArcPassErr = err.Error()
		}
		return
	}
	if a.exp.ArchivePasswords == nil {
		a.exp.ArchivePasswords = make(map[string]string)
	}
	a.exp.ArchivePasswords[a.exp.ArcPassArchive] = pw
	retry := a.exp.ArcPassRetry
	a.exp.ArcPassOpen = false
	a.exp.ArcPassBuf = ""
	a.exp.ArcPassErr = ""
	a.exp.ArcPassRetry = nil
	a.toast("Unlocked " + filepath.Base(a.exp.ArcPassArchive))
	a.syncPreviewForSelection(a.expTab())
	if retry != nil {
		retry()
	}
}

func (a *App) OpenProperties(paths []string) {
	if len(paths) == 0 {
		tab := a.expTab()
		if tab != nil && tab.location().Dir != "" {
			paths = []string{tab.location().Dir}
		}
	}
	if len(paths) == 0 {
		return
	}
	if a.exp.PropsCancel != nil {
		a.exp.PropsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.exp.PropsCancel = cancel
	a.exp.PropsOpen = true
	a.exp.PropsLoading = true
	a.exp.PropsErr = ""
	go func() {
		prop, err := explorer.ComputeProperties(ctx, paths)
		a.runOnUI(func() {
			if ctx.Err() != nil {
				return
			}
			a.exp.PropsLoading = false
			if err != nil {
				a.exp.PropsErr = err.Error()
				return
			}
			a.exp.PropsData = prop
		})
	}()
}

func (a *App) TogglePinFolder(dir string) {
	clean := filepath.Clean(dir)
	idx := slices.Index(a.exp.Pins, clean)
	if idx >= 0 {
		a.exp.Pins = append(a.exp.Pins[:idx], a.exp.Pins[idx+1:]...)
		a.toast("Unpinned " + filepath.Base(clean) + " from Quick Access")
	} else {
		a.exp.Pins = append(a.exp.Pins, clean)
		a.toast("Pinned " + filepath.Base(clean) + " to Quick Access")
	}
	a.exp.QuickPlaces = explorer.QuickPlaces(a.exp.Pins)
	if a.store != nil {
		_ = a.store.SavePinnedFolders(a.exp.Pins)
	}
}

func (a *App) IsPinnedFolder(dir string) bool {
	return slices.Contains(a.exp.Pins, filepath.Clean(dir))
}

func (a *App) ToggleTreeNode(node *explorer.TreeNode) {
	if node == nil {
		return
	}
	node.Expanded = !node.Expanded
	if node.Expanded && !node.Loaded {
		dirs, err := explorer.ListSubdirs(node.Path, a.cfg.ShowHidden)
		node.Loaded = true
		if err != nil {
			node.Err = err.Error()
			return
		}
		node.Children = make([]*explorer.TreeNode, 0, len(dirs))
		for _, d := range dirs {
			node.Children = append(node.Children, &explorer.TreeNode{
				Name: d.Name,
				Path: d.Path,
			})
		}
	}
}

func (a *App) ToggleShowHidden() {
	a.cfg.ShowHidden = !a.cfg.ShowHidden
	a.saveSettings()
	a.exp.buildTreeRoots()
	a.RefreshActiveTab()
}

func (a *App) TogglePreviewPane() {
	if a.cfg.RightHidden || a.rightTab != 4 {
		a.cfg.RightHidden = false
		a.cfg.ShowPreview = true
		a.rightTab = 4
	} else {
		a.cfg.ShowPreview = false
		a.cfg.RightHidden = true
	}
	a.saveSettings()
}

func (a *App) thumbBitmapFor(path string, maxSize int) *ui.Bitmap {
	rgba := a.exp.Thumbs.Get(path, maxSize)
	if rgba == nil {
		return nil
	}
	key := fmt.Sprintf("%s#%d", path, maxSize)
	if bmp, ok := a.exp.ThumbBitmaps[key]; ok {
		return bmp
	}
	bmp := ui.NewBitmap(rgba)
	a.exp.ThumbBitmaps[key] = bmp
	return bmp
}

func (a *App) syncPreviewForSelection(tab *ExplorerTab) {
	if a.exp == nil || tab == nil {
		return
	}
	paths := a.SelectedPaths(tab)
	if len(paths) != 1 {
		a.exp.PreviewKey = ""
		a.exp.PreviewEntry = nil
		a.exp.PreviewText = ""
		a.exp.PreviewMeta = nil
		a.exp.PreviewBmp = nil
		a.exp.PreviewErr = ""
		return
	}
	var sel explorer.Entry
	found := false
	for _, e := range tab.Entries {
		if e.Path == paths[0] {
			sel = e
			found = true
			break
		}
	}
	if !found || a.exp.PreviewKey == sel.Path {
		return
	}
	if a.exp.PreviewCancel != nil {
		a.exp.PreviewCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.exp.PreviewCancel = cancel
	a.exp.PreviewKey = sel.Path
	a.exp.PreviewEntry = &sel
	a.exp.PreviewLoading = true
	a.exp.PreviewText = ""
	a.exp.PreviewMeta = nil
	a.exp.PreviewBmp = nil
	a.exp.PreviewErr = ""

	go func(ent explorer.Entry) {
		var text string
		var meta []string
		var img *image.RGBA
		var loadErr string

		meta = append(meta, "Type: "+ent.TypeLabel)
		if !ent.IsDir {
			meta = append(meta, "Size: "+explorer.FormatSize(ent.Size))
		}
		if !ent.ModTime.IsZero() {
			meta = append(meta, "Modified: "+ent.ModTime.Format("2006-01-02 15:04"))
		}

		switch {
		case ent.IsDir:
			subs, err := explorer.ListDir(ent.Path, a.cfg.ShowHidden, explorer.SortName, true)
			if err != nil {
				loadErr = err.Error()
			} else {
				dirs, files := 0, 0
				for _, s := range subs {
					if s.IsDir {
						dirs++
					} else {
						files++
					}
				}
				meta = append(meta, fmt.Sprintf("Contains: %d folders, %d files", dirs, files))
			}
		case ent.MediaType == model.MediaPDF:
			if doc, err := pdf.Open(ent.Path, ""); err == nil {
				meta = append(meta, fmt.Sprintf("Pages: %d", doc.PageCount))
				if rgba, rerr := doc.RenderPage(0, 240); rerr == nil {
					img = rgba
				}
				doc.Close()
			} else {
				loadErr = err.Error()
			}
		case ent.MediaType == model.MediaEPUB:
			if book, err := epub.Open(ent.Path); err == nil {
				if book.Author != "" {
					meta = append(meta, "Author: "+book.Author)
				}
				meta = append(meta, fmt.Sprintf("Chapters: %d", len(book.Chapters)))
				if len(book.Chapters) > 0 && len(book.Chapters[0].PlainText) > 0 {
					text = truncatePreviewText(book.Chapters[0].PlainText, 600)
				}
			} else {
				loadErr = err.Error()
			}
		case ent.IsImage:
			// Rendered from ThumbCache directly via thumbBitmapFor on UI thread.
		case ent.IsArchive:
			if needs, nerr := explorer.ArchiveNeedsPassword(ent.Path); nerr == nil && needs {
				meta = append(meta, "Protection: Password-protected ZIP")
			}
			if ents, err := explorer.ListArchiveDir(explorer.JoinArchivePath(ent.Path, ""), a.cfg.ShowHidden, explorer.SortName, true); err == nil {
				dirs, files := 0, 0
				for _, s := range ents {
					if s.IsDir {
						dirs++
					} else {
						files++
					}
				}
				meta = append(meta, fmt.Sprintf("Archive entries: %d folders, %d files", dirs, files))
			} else {
				loadErr = err.Error()
			}
		case ent.Size <= 256*1024 && (ent.MediaType == model.MediaText || ent.MediaType == model.MediaMarkdown || isTextPreviewExt(ent.Ext)):
			if arcFile, _, isArc := explorer.SplitArchivePath(ent.Path); isArc {
				if ent.Encrypted {
					meta = append(meta, "Protection: Password-protected")
				}
				if b, err := explorer.ReadArchiveEntryWithPassword(ent.Path, 256*1024, a.archivePasswordFor(arcFile)); err == nil {
					text = truncatePreviewText(string(b), 900)
				} else if errors.Is(err, explorer.ErrArchivePasswordRequired) {
					loadErr = "Password required to preview"
				} else {
					loadErr = err.Error()
				}
			} else if b, err := os.ReadFile(ent.Path); err == nil {
				text = truncatePreviewText(string(b), 900)
			}
		}

		a.runOnUI(func() {
			if ctx.Err() != nil || a.exp.PreviewKey != ent.Path {
				return
			}
			a.exp.PreviewLoading = false
			a.exp.PreviewMeta = meta
			a.exp.PreviewText = text
			a.exp.PreviewErr = loadErr
			if img != nil {
				a.exp.PreviewBmp = ui.NewBitmap(img)
			}
		})
	}(sel)
}

func truncatePreviewText(s string, maxChars int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxChars {
		return string(r)
	}
	return string(r[:maxChars]) + "..."
}

func isTextPreviewExt(ext string) bool {
	switch ext {
	case ".md", ".markdown", ".mdx", ".txt", ".log", ".json", ".yaml", ".yml", ".toml", ".csv",
		".go", ".py", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".rs", ".c", ".h", ".cpp", ".hpp",
		".java", ".kt", ".rb", ".php", ".sql", ".html", ".htm", ".css", ".scss", ".xml", ".sh", ".ps1", ".bat":
		return true
	default:
		return false
	}
}

func (a *App) isEntryDir(p string) bool {
	if isDirPath(p) {
		return true
	}
	if _, inner, isArc := explorer.SplitArchivePath(p); isArc {
		if inner == "" {
			return true
		}
		if tab := a.expTab(); tab != nil {
			for _, e := range tab.Entries {
				if e.Path == p {
					return e.IsDir
				}
			}
		}
		if parent, ok := explorer.ParentDir(p); ok {
			if ents, err := explorer.ListArchiveDir(parent, true, explorer.SortName, true); err == nil {
				for _, e := range ents {
					if e.Path == p {
						return e.IsDir
					}
				}
			}
		}
	}
	return false
}

func isDirPath(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func homeOrRoot() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "/"
}
