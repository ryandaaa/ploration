package main

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ploration/internal/explorer"
)

func createExplorerFixture(t *testing.T) (workspace string, subA string, subB string, trashDir string) {
	t.Helper()
	root := t.TempDir()
	workspace = filepath.Join(root, "Workspace")
	subA = filepath.Join(workspace, "Docs")
	subB = filepath.Join(workspace, "Backup")
	trashDir = filepath.Join(root, "Trash")
	for _, d := range []string{subA, subB, trashDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	_ = os.WriteFile(filepath.Join(workspace, ".env.secret"), []byte("SECRET=1"), 0o644)
	_ = os.WriteFile(filepath.Join(workspace, "notes.md"), []byte("# Explorer Spec\n\nPreview snippet text for Ploration."), 0o644)
	_ = os.WriteFile(filepath.Join(workspace, "plain.txt"), []byte("plain ascii text"), 0o644)
	_ = os.WriteFile(filepath.Join(subA, "manual.txt"), []byte("inside docs subfolder"), 0o644)

	// Valid PNG image for grid thumbnail and Preview Pane verification
	im := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := range 120 {
		for x := range 160 {
			c := color.RGBA{R: 37, G: 83, B: 214, A: 255}
			if (x/20+y/20)%2 == 0 {
				c = color.RGBA{R: 235, G: 240, B: 250, A: 255}
			}
			im.Set(x, y, c)
		}
	}
	f, err := os.Create(filepath.Join(workspace, "cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, im)
	_ = f.Close()

	// Valid EPUB in workspace for thumbnail + integrated reader test
	writeEPUBFixture(t, filepath.Join(workspace, "guide.epub"))
	return workspace, subA, subB, trashDir
}

func waitUntil(t *testing.T, timeout time.Duration, tt *ui.Tester, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%q", msg, tt.Texts())
}

func TestExplorerViewsTabsPreviewAndMediaBack(t *testing.T) {
	workspace, subA, _, trashDir := createExplorerFixture(t)
	a := testAppInstance(t)
	var openedExternal []string
	var externalErr error
	a.exp.TrashFn = func(p string) (string, error) {
		dst := filepath.Join(trashDir, filepath.Base(p))
		return dst, os.Rename(p, dst)
	}
	a.exp.OpenExternalFn = func(p string) error {
		if externalErr != nil {
			return externalErr
		}
		openedExternal = append(openedExternal, p)
		return nil
	}

	tt := ui.NewTester(a.view, 1220, 780)
	a.OpenExplorerDir(workspace)
	tt.Frame()

	// Hidden file should be excluded by default; visible items present
	if tt.HasText(".env.secret") {
		t.Fatal("hidden file shown before Show Hidden Files enabled")
	}
	if !tt.HasText("Docs") || !tt.HasText("notes.md") || !tt.HasText("cover.png") {
		t.Fatalf("missing workspace entries; texts=%q", tt.Texts())
	}

	// Select notes.md and verify Preview Pane shows metadata + Markdown text snippet
	if err := tt.Click("notes.md"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, tt, func() bool {
		return tt.HasText("Markdown Document") && tt.HasText("Explorer Spec") && !a.exp.PreviewLoading
	}, "preview metadata load")
	saveShot(t, tt, "11_explorer_details_preview")

	// Toggle Preview Pane off then back on via toolbar button
	if err := tt.Click("Preview Pane (Alt+P)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.cfg.RightHidden {
		t.Fatal("Preview Pane toggle did not hide right sidebar")
	}
	if err := tt.Click("Preview Pane (Alt+P)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cfg.RightHidden {
		t.Fatal("Preview Pane toggle did not reopen right sidebar")
	}

	// Toggle Show Hidden Files -> .env.secret appears, toggle off again
	if err := tt.Click("Show Hidden Files"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(".env.secret") {
		t.Fatal("hidden file did not appear")
	}
	_ = tt.Click("Show Hidden Files")
	tt.Frame()

	// Sort by Size & Type
	if err := tt.Click("Sort by Size"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Sort by Type"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Switch to Grid Icons View and wait for async PNG thumbnail
	if err := tt.Click("Grid Icons View"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, tt, func() bool {
		return a.exp.Thumbs.Get(filepath.Join(workspace, "cover.png"), 128) != nil
	}, "grid thumbnail decode")
	tt.Frame()
	saveShot(t, tt, "12_explorer_grid_thumbnails")

	// Switch to List View then back to Details View
	if err := tt.Click("List View"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Details View"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Tab management: Open Docs in New Tab, verify tab bar, switch back
	a.NewTab(subA)
	tt.Frame()
	if len(a.exp.Tabs) != 2 || !tt.HasText("manual.txt") {
		t.Fatalf("second tab failed; tabs=%d, texts=%q", len(a.exp.Tabs), tt.Texts())
	}
	a.CloseTab(1)
	tt.Frame()
	if len(a.exp.Tabs) != 1 || a.expTab().location().Dir != workspace {
		t.Fatalf("close tab failed; active dir=%s", a.expTab().location().Dir)
	}

	// Pin Quick Access & persist via store
	if err := tt.Click("Pin Folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.IsPinnedFolder(workspace) {
		t.Fatal("workspace was not pinned to Quick Access")
	}
	if err := tt.Click("Unpin Folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Folder Tree expand
	if err := tt.Click("Toggle " + a.exp.Tree[0].Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.exp.Tree[0].Expanded {
		t.Fatal("tree node did not expand")
	}

	// Open supported media entry inside Explorer tab -> opens Viewer -> Back returns to folder!
	for _, ent := range a.expTab().Entries {
		if ent.Name == "notes.md" {
			a.OpenEntry(ent)
			break
		}
	}
	tt.Frame()
	if a.activePath != filepath.Join(workspace, "notes.md") || !tt.HasText("Show Folder") {
		t.Fatalf("opening markdown from explorer failed; active=%s", a.activePath)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if a.activePath != "" || !tt.HasText("cover.png") {
		t.Fatalf("Alt+Left did not return from viewer to folder; active=%s", a.activePath)
	}

	// .txt now opens natively in built-in Text/Code viewer, while unknown binary files invoke external OS handler
	for _, ent := range a.expTab().Entries {
		if ent.Name == "plain.txt" {
			a.OpenEntry(ent)
			break
		}
	}
	tt.Frame()
	if a.activePath != filepath.Join(workspace, "plain.txt") || !tt.HasText("PLAIN") {
		t.Fatalf("opening plain.txt inside explorer failed; active=%s", a.activePath)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()

	binPath := filepath.Join(workspace, "raw.bin")
	_ = os.WriteFile(binPath, []byte{0x00, 0x01, 0x02, 0x03}, 0o644)
	a.RefreshActiveTab()
	tt.Frame()
	for _, ent := range a.expTab().Entries {
		if ent.Name == "raw.bin" {
			a.OpenEntry(ent)
			externalErr = fmt.Errorf("no default app")
			a.OpenEntry(ent)
			externalErr = nil
			break
		}
	}
	tt.Frame()
	if len(openedExternal) != 1 || openedExternal[0] != binPath {
		t.Fatalf("external open = %+v", openedExternal)
	}
	_ = os.Remove(binPath)
}

func TestExplorerOperationsConflictsUndoZipPropertiesAndMobile(t *testing.T) {
	workspace, subA, subB, trashDir := createExplorerFixture(t)
	a := testAppInstance(t)
	a.exp.TrashFn = func(p string) (string, error) {
		dst := filepath.Join(trashDir, filepath.Base(p))
		return dst, os.Rename(p, dst)
	}
	tt := ui.NewTester(a.view, 1220, 780)
	a.OpenExplorerDir(workspace)
	tt.Frame()

	// 1. New Folder modal (happy path + duplicate sad path)
	if err := tt.Click("New Folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.exp.NewItemBuf = "Docs"
	if err := tt.Click("Create"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.exp.NewItemErr == "" || !a.exp.NewItemOpen {
		t.Fatal("expected duplicate folder validation error")
	}
	a.exp.NewItemBuf = "Projects"
	if err := tt.Click("Create"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Projects") {
		t.Fatal("created Projects folder missing")
	}

	// 2. Inline Rename via F2 + Undo + Redo
	if err := tt.Click("plain.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if a.expTab().RenPath != filepath.Join(workspace, "plain.txt") {
		t.Fatalf("F2 did not start inline rename: %+v", a.expTab().RenPath)
	}
	// Sad path: invalid slash name stays in rename mode with error
	a.expTab().RenBuf = "bad/name.txt"
	a.CommitInlineRename(a.expTab())
	tt.Frame()
	if a.expTab().RenErr == "" {
		t.Fatal("expected invalid rename error")
	}
	// Valid rename
	a.expTab().RenBuf = "renamed.txt"
	a.CommitInlineRename(a.expTab())
	tt.Frame()
	if !tt.HasText("renamed.txt") {
		t.Fatal("renamed.txt missing")
	}
	// Ctrl+Z Undo & Ctrl+Y Redo
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if !tt.HasText("plain.txt") {
		t.Fatal("Undo did not restore plain.txt")
	}
	tt.Key(ui.Cmd, ui.KeyY)
	tt.Frame()
	if !tt.HasText("renamed.txt") {
		t.Fatal("Redo did not restore renamed.txt")
	}

	// 3. Copy & Paste with Conflict Resolution Dialog ("Keep Both")
	a.CopySelection(false)
	// Seed conflicting renamed.txt in subB
	_ = os.WriteFile(filepath.Join(subB, "renamed.txt"), []byte("existing"), 0o644)
	a.OpenExplorerDir(subB)
	tt.Frame()
	a.PasteIntoActiveDir()
	waitUntil(t, 2*time.Second, tt, func() bool {
		return a.exp.ConflictOpen && tt.HasText("Replace or Skip Files")
	}, "conflict dialog open")
	saveShot(t, tt, "13_explorer_conflict_dialog")
	if err := tt.Click("Keep Both"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, tt, func() bool {
		return !a.exp.BatchActive && tt.HasText("renamed (2).txt")
	}, "keep both completion")

	// 4. ZIP Compress & Extract All...
	if err := tt.Click("renamed (2).txt"); err != nil {
		t.Fatal(err)
	}
	a.CompressSelectionZIP()
	waitUntil(t, 2*time.Second, tt, func() bool {
		return !a.exp.BatchActive && tt.HasText("renamed (2).zip")
	}, "zip compression")
	if err := tt.Click("renamed (2).zip"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Extract All"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, tt, func() bool {
		return !a.exp.BatchActive && tt.HasText("renamed (2)")
	}, "zip extraction")

	// 5. Properties modal on Workspace folder
	a.OpenExplorerDir(workspace)
	tt.Frame()
	a.OpenProperties([]string{subA})
	waitUntil(t, 2*time.Second, tt, func() bool {
		return a.exp.PropsOpen && !a.exp.PropsLoading && tt.HasText("1 Files, 0 Folders")
	}, "properties modal")
	saveShot(t, tt, "14_explorer_properties_modal")
	_ = tt.Click("Close")
	tt.Frame()

	// 6. Search Box + Clear Search empty state + Dark Mode screenshot
	a.expTab().SearchQ = "zzzz_nothing_matches"
	a.runTabSearch(a.expTab(), "zzzz_nothing_matches")
	waitUntil(t, 2*time.Second, tt, func() bool {
		return !a.expTab().Searching && tt.HasText("Clear Search")
	}, "empty search state")
	_ = tt.Click("Clear Search")
	waitUntil(t, 2*time.Second, tt, func() bool {
		return tt.HasText("notes.md")
	}, "clear search restore")

	// Missing directory sad path recovery via Go Up
	a.OpenExplorerDir(filepath.Join(workspace, "nonexistent_subdir"))
	tt.Frame()
	if !tt.HasText("Cannot open this folder") {
		t.Fatal("expected error card for missing directory")
	}
	if err := tt.Click("Go Up"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("notes.md") {
		t.Fatal("Go Up did not recover from missing dir error")
	}

	// Trash & Permanent Delete confirm dialog
	_ = tt.Click("renamed.txt")
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if tt.HasText("renamed.txt") {
		t.Fatal("Delete did not move renamed.txt to trash")
	}
	_ = tt.Click("notes.md")
	tt.Key(ui.Shift, ui.KeyDelete)
	tt.Frame()
	if !tt.HasText("Delete Permanently") {
		t.Fatal("Shift+Delete did not open permanent confirm modal")
	}
	_ = tt.Click("Delete Permanently")
	tt.Frame()
	if _, err := os.Stat(filepath.Join(workspace, "notes.md")); err == nil {
		t.Fatal("notes.md still exists after permanent delete")
	}

	// Dark Mode Explorer + Preview screenshot
	_ = tt.Click("cover.png")
	if err := tt.Click("Preview"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, tt, func() bool {
		return a.thumbBitmapFor(filepath.Join(workspace, "cover.png"), 240) != nil
	}, "dark mode cover preview")
	tt.SetDark(true)
	a.setAppearance("dark")
	tt.Frame()
	saveShot(t, tt, "15_explorer_dark_mode")

	// Mobile 390x844 Explorer + Multi-select bottom action bar
	a.setAppearance("light")
	ttMob := ui.NewTester(a.view, 390, 844)
	a.OpenExplorerDir(workspace)
	a.exp.MultiSelectMobile = true
	a.SelectEntry(a.expTab(), filepath.Join(workspace, "cover.png"), false, false)
	ttMob.Frame()
	if !ttMob.HasText("Copy") || !ttMob.HasText("Move") || !ttMob.HasText("Trash") {
		t.Fatalf("mobile bottom action bar missing; texts=%q", ttMob.Texts())
	}
	saveShot(t, ttMob, "16_explorer_mobile")
}

func TestUIZoomCustomAndHiDPI(t *testing.T) {
	workspace, _, _, _ := createExplorerFixture(t)
	dbPath := filepath.Join(t.TempDir(), "zoom.db")
	a, err := newApp(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	a.headlessAudio = true
	a.OpenExplorerDir(workspace)

	tt := ui.NewTester(a.view, 1920, 1080)
	tt.Frame()
	if !tt.HasText("100%") {
		t.Fatalf("expected status bar zoom 100%%; texts=%q", tt.Texts())
	}

	// Keyboard shortcuts: Ctrl+= zoom in, Ctrl+- zoom out, Ctrl+0 reset
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	if !tt.HasText("110%") {
		t.Fatalf("Ctrl+= did not zoom to 110%%; texts=%q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Frame()
	if !tt.HasText("100%") {
		t.Fatalf("Ctrl+- did not zoom back to 100%%; texts=%q", tt.Texts())
	}

	// Open Settings -> pick 150% preset and capture HiDPI screenshot
	if err := tt.Click("Themes & Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("150%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame() // second frame after SetZoom rebuild
	if a.effectiveUIZoom() != 1.50 || !tt.HasText("150%") {
		t.Fatalf("150%% preset failed: zoom=%v", a.effectiveUIZoom())
	}
	saveShot(t, tt, "17_explorer_hidpi_150")

	// Sad path: invalid custom zoom preserves 1.50 and displays error
	a.zoomInput = "abc"
	if err := tt.Click("Apply Zoom"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Enter a whole number between 75 and 250.") || a.effectiveUIZoom() != 1.50 {
		t.Fatalf("invalid custom zoom was not rejected cleanly: zoom=%v err=%s", a.effectiveUIZoom(), a.zoomErr)
	}
	a.zoomInput = "400"
	a.applyCustomZoomInput()
	tt.Frame()
	if a.zoomErr == "" || a.effectiveUIZoom() != 1.50 {
		t.Fatalf("out-of-range zoom was not rejected")
	}

	// Happy path: custom zoom 135% persists across reopen
	a.zoomInput = "135"
	if err := tt.Click("Apply Zoom"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.zoomErr != "" || int(a.effectiveUIZoom()*100+0.5) != 135 {
		t.Fatalf("custom zoom 135 failed: zoom=%v err=%s", a.effectiveUIZoom(), a.zoomErr)
	}
	a.Close()

	a2, err := newApp(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	a2.headlessAudio = true
	defer a2.Close()
	if int(a2.effectiveUIZoom()*100+0.5) != 135 {
		t.Fatalf("UIZoom did not persist across restart: got %v", a2.effectiveUIZoom())
	}
}

func TestExplorerContextMenuAtCursor(t *testing.T) {
	workspace, _, _, _ := createExplorerFixture(t)
	a := testAppInstance(t)
	a.OpenExplorerDir(workspace)

	tt := ui.NewTester(a.view, 1220, 780)
	tt.Frame()

	// Right-click directly on notes.md via text locator and inspect captured coordinates
	if err := tt.RightClick("notes.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.exp.CtxOpen || a.exp.CtxTarget == "" {
		t.Fatalf("context menu did not open on notes.md: open=%v target=%q", a.exp.CtxOpen, a.exp.CtxTarget)
	}
	saveShot(t, tt, "18_explorer_context_menu_cursor")

	// Also verify right-clicking on the right side of a row anchors near that X/Y, not centered
	a.exp.CtxOpen = false
	tt.Frame()
	clickX, clickY := float32(720), float32(250)
	tt.Move(clickX, clickY)
	tt.RightClickAt(clickX, clickY)
	tt.Frame()
	if !a.exp.CtxOpen {
		t.Fatal("RightClickAt did not open context menu")
	}
	if a.exp.CtxX < 680 || a.exp.CtxX > 760 || a.exp.CtxY < 210 || a.exp.CtxY > 290 {
		t.Fatalf("context menu coords (%v, %v) did not match cursor (%v, %v)", a.exp.CtxX, a.exp.CtxY, clickX, clickY)
	}
}

func TestExplorerHoverNoBorder(t *testing.T) {
	workspace, _, _, _ := createExplorerFixture(t)
	a := testAppInstance(t)
	setActiveWash("apricot")
	defer setActiveWash("paper")
	a.OpenExplorerDir(workspace)

	tt := ui.NewTester(a.view, 1220, 780)
	tt.SetDark(true)
	a.setAppearance("dark")
	tt.Frame()

	// Hover active tab ("Workspace") and verify no accent border pixels appear on its right half.
	tabRect, ok := tt.Find("Workspace")
	if !ok {
		t.Fatal("Workspace tab not found")
	}
	tt.Move(tabRect.X+tabRect.W*0.5, tabRect.Y+tabRect.H*0.5)
	tt.Frame()

	// Hover "Docs" row, also simulate pressing+dragging "plain.txt" then releasing so DragPaths must clear.
	plainRect, ok := tt.Find("plain.txt")
	if !ok {
		t.Fatal("plain.txt not found")
	}
	tt.Press(plainRect.X+10, plainRect.Y+plainRect.H*0.5)
	tt.Move(plainRect.X+25, plainRect.Y+plainRect.H*0.5)
	tt.Frame()
	tt.Release(plainRect.X+25, plainRect.Y+plainRect.H*0.5)
	tt.Frame()
	if len(a.exp.DragPaths) != 0 {
		t.Fatalf("expected DragPaths cleared after release, got %v", a.exp.DragPaths)
	}

	docsRect, ok := tt.Find("Docs")
	if !ok {
		t.Fatal("Docs row not found")
	}
	hoverX := docsRect.X + docsRect.W + 80
	hoverY := docsRect.Y + docsRect.H*0.5
	tt.Move(hoverX, hoverY)
	tt.Frame()
	saveShot(t, tt, "19_explorer_hover_apricot_dark")

	img := tt.Image()
	b := img.Bounds()
	// Check right of the folder icon/text label along the hovered row edges for any #f59660 accent border.
	xStart := int(hoverX)
	xEnd := min(b.Max.X-10, xStart+120)
	yTop := max(b.Min.Y, int(docsRect.Y)-10)
	yBot := min(b.Max.Y-1, int(docsRect.Y+docsRect.H)+10)
	for y := yTop; y <= yBot; y++ {
		for x := xStart; x <= xEnd; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 190 && c.G > 110 && c.B < 130 && int(c.R)-int(c.B) > 80 {
				t.Fatalf("unexpected orange accent border pixel at (%d,%d): %+v", x, y, c)
			}
		}
	}
}

func TestMonochromeDropdownAndContextualInspector(t *testing.T) {
	workspace, _, _, _ := createExplorerFixture(t)
	a := testAppInstance(t)
	a.OpenExplorerDir(workspace)

	tt := ui.NewTester(a.view, 1220, 780)
	tt.Frame()

	// Contextual right panel in Explorer mode: only Preview shown (no TOC/Marks/Notes/Queue when queue is empty).
	if !tt.HasText("Preview") {
		t.Fatalf("expected Preview in Explorer right panel; texts=%q", tt.Texts())
	}
	for _, hidden := range []string{"TOC", "Marks", "Notes", "Queue"} {
		if tt.HasText(hidden) {
			t.Fatalf("did not expect %q in Explorer contextual right panel; texts=%q", hidden, tt.Texts())
		}
	}

	// Sidebar Recent Media dropdown should start with "All Media" and allow choosing "Markdown".
	if !tt.HasText("All Media") {
		t.Fatalf("expected All Media dropdown in sidebar; texts=%q", tt.Texts())
	}
	if err := tt.Click("All Media"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Markdown"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.filterType != "markdown" {
		t.Fatalf("expected filterType=markdown after dropdown pick, got %q", a.filterType)
	}

	// Open Settings and choose Monochrome via Surface Tint dropdown, then switch to Dark mode.
	if err := tt.Click("Themes & Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Paper"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Monochrome"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cfg.Wash != "mono" {
		t.Fatalf("expected wash=mono, got %q", a.cfg.Wash)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.SetDark(true)
	a.setAppearance("dark")
	tt.Frame()
	saveShot(t, tt, "20_explorer_monochrome_dark")

	// Open notes.md -> right panel should switch contextually to TOC / Marks / Notes (and hide Preview).
	if err := a.OpenPath(filepath.Join(workspace, "notes.md")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("TOC") || !tt.HasText("Marks") || !tt.HasText("Notes") {
		t.Fatalf("expected TOC/Marks/Notes in Markdown reader mode; texts=%q", tt.Texts())
	}
	if slices.Contains(tt.Texts(), "Preview") || slices.Contains(tt.Texts(), "Queue") {
		t.Fatalf("did not expect Preview/Queue tabs in Markdown reader mode; texts=%q", tt.Texts())
	}

	// Navigate Back to Explorer -> right panel must return contextually to Preview.
	a.GoBack()
	tt.Frame()
	if !tt.HasText("Preview") || tt.HasText("TOC") {
		t.Fatalf("expected right panel to return to Preview on Back; texts=%q", tt.Texts())
	}
}

func TestExplorerImageViewerE2E(t *testing.T) {
	workspace, _, _, _ := createExplorerFixture(t)
	jpgPath := filepath.Join(workspace, "photo.jpg")
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 130, B: 220, A: 255})
		}
	}
	f, err := os.Create(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	a := testAppInstance(t)
	a.OpenExplorerDir(workspace)
	tt := ui.NewTester(a.view, 1220, 780)
	tt.Frame()

	// Select cover.png and verify Preview + "Open in New Tab" for media files.
	if err := tt.Click("cover.png"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Open in Ploration") || !tt.HasText("Open in New Tab") {
		t.Fatalf("expected Open in Ploration and Open in New Tab in inspector; texts=%q", tt.Texts())
	}

	// Open in New Tab -> opens image viewer in a new tab.
	prevTabs := len(a.exp.Tabs)
	if err := tt.Click("Open in New Tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.exp.Tabs) != prevTabs+1 {
		t.Fatalf("expected new tab, got %d tabs (was %d)", len(a.exp.Tabs), prevTabs)
	}
	if !tt.HasText("160x120, PNG") || !tt.HasText("1 / 2") {
		t.Fatalf("expected image viewer metadata and sibling count; texts=%q", tt.Texts())
	}
	saveShot(t, tt, "21_image_viewer")

	// Next Image -> photo.jpg (16x12, JPEG).
	if err := tt.Click("Next Image"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("16x12, JPEG") || !tt.HasText("2 / 2") {
		t.Fatalf("expected second image metadata; texts=%q", tt.Texts())
	}

	// Zoom In switches off Fit and updates percentage.
	if err := tt.Click("Zoom In"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.imgFit || !tt.HasText("125%") {
		t.Fatalf("expected 125%% zoom after Zoom In, fit=%v texts=%q", a.imgFit, tt.Texts())
	}

	// Rotate 90° swaps dimensions (16x12 -> 12x16).
	if err := tt.Click("Rotate 90°"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("12x16, JPEG") {
		t.Fatalf("expected rotated dimensions 12x16; texts=%q", tt.Texts())
	}
}

func TestExplorerChevronPopupE2E(t *testing.T) {
	workspace, subA, _, _ := createExplorerFixture(t)
	a := testAppInstance(t)
	a.OpenExplorerDir(subA)
	tt := ui.NewTester(a.view, 1220, 780)
	tt.Frame()

	// Scroll breadcrumb bar right if needed so "Workspace" is visible, then click its chevron.
	crumbs := explorer.Breadcrumbs(subA)
	if len(crumbs) > 0 {
		if r, ok := tt.Find(crumbs[0].Label); ok {
			tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 900, 0)
			tt.Frame()
		}
	}
	if err := tt.Click("Subfolders of Workspace"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !a.exp.ChevOpen || !tt.HasText("Backup") || !tt.HasText("Docs") {
		t.Fatalf("expected chevron popup with Backup & Docs; open=%v texts=%q", a.exp.ChevOpen, tt.Texts())
	}
	saveShot(t, tt, "22_breadcrumb_chevron")

	// Escape closes the chevron popup.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.exp.ChevOpen {
		t.Fatal("expected Escape to close chevron popup")
	}

	// Reopen and click "Backup" to navigate there.
	if err := tt.Click("Subfolders of Workspace"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Backup"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if cur := a.expTab().location().Dir; cur != filepath.Join(workspace, "Backup") {
		t.Fatalf("expected navigation to Backup, got %q", cur)
	}

	// Backup has no subfolders -> clicking its chevron shows "No subfolders".
	if err := tt.Click("Subfolders of Backup"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("No subfolders") {
		t.Fatalf("expected 'No subfolders' in empty dir chevron; texts=%q", tt.Texts())
	}
}

func TestExplorerDetailsColumnResizeE2E(t *testing.T) {
	workspace, _, _, _ := createExplorerFixture(t)
	a := testAppInstance(t)
	a.OpenExplorerDir(workspace)
	a.SetTabViewMode(explorer.ViewDetails)

	tt := ui.NewTester(a.view, 1220, 780)
	tt.Frame()

	dateRect, ok := tt.Find("Date modified")
	if !ok {
		t.Fatal("Date modified header not found")
	}
	tab := a.expTab()
	startW := tab.ColWidths[1]
	// Divider 0 sits immediately to the left of the Date modified header.
	divX := dateRect.X - 4
	divY := dateRect.Y + dateRect.H/2
	tt.Move(divX, divY)
	tt.Press(divX, divY)
	tt.Frame()
	tt.Move(divX-40, divY)
	tt.Frame()
	tt.Release(divX-40, divY)
	tt.Frame()

	if tab.ColWidths[1] <= startW {
		t.Fatalf("expected Date modified column width to grow when dragging divider left: start=%v got=%v", startW, tab.ColWidths[1])
	}
}

func TestExplorerTrashOSAndUndoE2E(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG Trash test runs on Linux")
	}
	xdgHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdgHome)

	workspace, _, _, _ := createExplorerFixture(t)
	target := filepath.Join(workspace, "plain.txt")

	a := testAppInstance(t)
	a.OpenExplorerDir(workspace)
	tab := a.expTab()
	tab.Selected[target] = true
	a.DeleteSelection(false)

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be moved to Trash, stat err=%v", target, err)
	}
	trashedFile := filepath.Join(xdgHome, "Trash", "files", "plain.txt")
	if _, err := os.Stat(trashedFile); err != nil {
		t.Fatalf("expected trashed file at %s: %v", trashedFile, err)
	}
	trashInfo := filepath.Join(xdgHome, "Trash", "info", "plain.txt.trashinfo")
	if _, err := os.Stat(trashInfo); err != nil {
		t.Fatalf("expected .trashinfo at %s: %v", trashInfo, err)
	}

	a.UndoLast()
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected UndoLast to restore %s: %v", target, err)
	}
}

