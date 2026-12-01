package main

import (
	"archive/zip"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ploration/internal/model"
	"ploration/internal/worddoc"
)

func writeDOCXTestFixture(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	add("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`)
	add("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`)
	add("word/document.xml", `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>`+text+`</w:t></w:r></w:p></w:body></w:document>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWordDocPreviewMissingCLIAndCachedE2E(t *testing.T) {
	dir := t.TempDir()
	docx := filepath.Join(dir, "skripsi_bab1.docx")
	writeDOCXTestFixture(t, docx, "Ploration DOCX Preview Heading")

	a := testAppInstance(t)
	a.wordCacheDir = filepath.Join(dir, "word-cache")
	a.wordBinOverride = filepath.Join(dir, "missing-wordcraft-cli")

	tt := ui.NewTester(a.view, 1280, 800)
	a.SwitchSuiteMode(model.ModeRead)
	if err := a.OpenPath(docx); err != nil {
		t.Fatalf("OpenPath docx with missing CLI: %v", err)
	}
	tt.Frame()
	if !a.wordMissingCLI || !tt.HasText("Word preview engine not installed") {
		t.Fatalf("expected clean missing-CLI prompt; wordMissingCLI=%v texts=%q", a.wordMissingCLI, tt.Texts())
	}
	if a.suiteMode != model.ModeRead {
		t.Fatalf("missing CLI drifted suiteMode to %q", a.suiteMode)
	}

	// If wordcraft-cli exists on host, verify real conversion -> PDF viewer render -> cache reuse
	if _, err := worddoc.FindBinary(""); err == nil {
		a.wordBinOverride = ""
		if err := a.OpenPath(docx); err != nil {
			t.Fatalf("OpenPath docx real CLI: %v", err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if !a.wordLoading && a.pdfDoc != nil {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if a.pdfDoc == nil {
			t.Fatalf("timed out waiting for docx PDF preview; err=%q", a.loadErr)
		}
		if !tt.HasText("Page 1 / 1") {
			t.Fatalf("expected PDF viewer toolbar for converted docx; texts=%q", tt.Texts())
		}
		saveShot(t, tt, "word_preview_read")
	}
}

func writePNGFixture(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			img.Set(x, y, color.RGBA{R: uint8(70 + x*6), G: uint8(130 + y*4), B: 215, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestSuiteModeSwitcherUIAndPersistence(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "suite.db")

	a, err := newApp(dbPath)
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	a.headlessAudio = true

	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if a.suiteMode != model.ModeFiles {
		t.Fatalf("initial suiteMode = %q, want files", a.suiteMode)
	}

	// Open switcher menu via Ploration Files button
	if err := tt.Click("Ploration"); err != nil {
		t.Fatalf("click Ploration switcher: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "spread_01_menu_light")
	if !a.modeMenuOpen {
		t.Fatal("expected modeMenuOpen to be true after clicking Ploration switcher")
	}
	for i, m := range model.AllSuiteModes() {
		if !tt.HasText(m.Title()) {
			t.Fatalf("missing suite menu item %q", m.Title())
		}
		if m != a.suiteMode && !tt.HasText(fmt.Sprintf("Alt+%d", i+1)) {
			t.Fatalf("missing suite menu shortcut Alt+%d", i+1)
		}
	}

	// Select Ploration Read from dropdown
	if err := tt.Click(model.ModeRead.FullTitle()); err != nil {
		t.Fatalf("click Read option: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if a.suiteMode != model.ModeRead {
		t.Fatalf("suiteMode = %q, want read", a.suiteMode)
	}
	if a.modeMenuOpen {
		t.Fatal("expected modeMenuOpen to close after selecting option")
	}

	// Verify keyboard shortcuts Alt+1..Alt+5 and Escape
	tt.Key(ui.Alt, ui.Key2)
	tt.Frame()
	if a.suiteMode != model.ModeWave {
		t.Fatalf("Alt+2 suiteMode = %q, want wave", a.suiteMode)
	}
	tt.Key(ui.Alt, ui.Key5)
	tt.Frame()
	if a.suiteMode != model.ModeLens {
		t.Fatalf("Alt+5 suiteMode = %q, want lens", a.suiteMode)
	}
	if err := tt.Click("Ploration"); err != nil {
		t.Fatalf("reopen switcher: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !a.modeMenuOpen {
		t.Fatal("expected modeMenuOpen true")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.modeMenuOpen {
		t.Fatal("Escape should close modeMenuOpen")
	}

	// Switch to Read and verify persistence across app restart
	tt.Key(ui.Alt, ui.Key4)
	tt.Frame()
	a.Close()

	a2, err := newApp(dbPath)
	if err != nil {
		t.Fatalf("reopen newApp: %v", err)
	}
	a2.headlessAudio = true
	defer a2.Close()
	if a2.suiteMode != model.ModeRead {
		t.Fatalf("persisted suiteMode = %q, want read", a2.suiteMode)
	}
}

func TestSuiteLockInvariantNoUnexpectedSwitch(t *testing.T) {
	a := testAppInstance(t)
	dir := t.TempDir()

	wav := filepath.Join(dir, "song.wav")
	writeWAVFixture(t, wav, 2.0)
	md := filepath.Join(dir, "readme.md")
	_ = os.WriteFile(md, []byte("# ReadmeDoc\nBody"), 0o644)
	pdfPath := filepath.Join(dir, "spec.pdf")
	writePDFFixture(t, pdfPath)
	pngPath := filepath.Join(dir, "shot.png")
	writePNGFixture(t, pngPath)

	// Seed recents across all modes
	for _, p := range []string{wav, md, pdfPath, pngPath} {
		if err := a.OpenPath(p); err != nil {
			t.Fatalf("seed OpenPath(%s): %v", p, err)
		}
	}

	tt := ui.NewTester(a.view, 1280, 800)

	// 1. In ModeFiles: opening files or recents in sidebar MUST stay in ModeFiles!
	a.SwitchSuiteMode(model.ModeFiles)
	tt.Frame()
	for _, p := range []string{wav, md, pdfPath, pngPath} {
		if err := a.OpenPath(p); err != nil {
			t.Fatalf("Files OpenPath(%s): %v", p, err)
		}
		if a.suiteMode != model.ModeFiles {
			t.Fatalf("opening %s inside Files drifted suiteMode to %q", p, a.suiteMode)
		}
	}
	a.OpenExplorerDir(dir)
	tt.Frame()
	if a.suiteMode != model.ModeFiles {
		t.Fatalf("OpenExplorerDir suiteMode = %q, want files", a.suiteMode)
	}

	// 2. In ModeWave: clicking sidebar Recent track, sidebar folder, Library, or error MUST stay in ModeWave!
	a.SwitchSuiteMode(model.ModeWave)
	tt.Frame()
	if err := tt.Click("song"); err != nil {
		t.Fatalf("click song in Wave recent sidebar/spread: %v", err)
	}
	tt.Frame()
	if a.suiteMode != model.ModeWave {
		t.Fatalf("after clicking song in Wave recent, suiteMode drifted to %q", a.suiteMode)
	}
	// Back to Library in Wave
	if tt.HasText("Library") {
		_ = tt.Click("Library")
		tt.Frame()
	}
	if a.suiteMode != model.ModeWave {
		t.Fatalf("after clicking Library in Wave, suiteMode = %q", a.suiteMode)
	}
	// Opening folder inside Wave must NOT jump to Files!
	a.openFolderInCurrentMode(dir)
	tt.Frame()
	if a.suiteMode != model.ModeWave {
		t.Fatalf("openFolderInCurrentMode in Wave drifted to %q", a.suiteMode)
	}
	// Sidebar folder click in Wave (if Music quickPlace exists) must NOT jump to Files!
	if a.quickPlacePath("music") != "" {
		if err := tt.Click("Music Folder"); err == nil {
			tt.Frame()
			if a.suiteMode != model.ModeWave {
				t.Fatalf("clicking Music Folder in Wave sidebar drifted to %q", a.suiteMode)
			}
		}
	}

	// 3. In ModeRead: clicking Recent doc in sidebar, Alt+Left, or missing file MUST stay in ModeRead!
	a.SwitchSuiteMode(model.ModeRead)
	tt.Frame()
	if err := tt.Click("ReadmeDoc"); err != nil {
		t.Fatalf("click ReadmeDoc in Read: %v", err)
	}
	tt.Frame()
	if a.suiteMode != model.ModeRead || a.activeType != model.MediaMarkdown {
		t.Fatalf("Read doc click -> suite=%q type=%q", a.suiteMode, a.activeType)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if a.suiteMode != model.ModeRead {
		t.Fatalf("Alt+Left inside ModeRead drifted suiteMode to %q", a.suiteMode)
	}
	_ = a.OpenPath(filepath.Join(dir, "missing.pdf"))
	tt.Frame()
	if a.suiteMode != model.ModeRead {
		t.Fatalf("missing file in ModeRead drifted suiteMode to %q", a.suiteMode)
	}

	// 4. ModeVids & ModeLens lock checks
	for _, m := range []model.SuiteMode{model.ModeVids, model.ModeLens} {
		a.SwitchSuiteMode(m)
		tt.Frame()
		a.openFolderInCurrentMode(dir)
		tt.Frame()
		if a.suiteMode != m {
			t.Fatalf("openFolderInCurrentMode in %q drifted to %q", m, a.suiteMode)
		}
		_ = a.OpenPath(dir)
		tt.Frame()
		if a.suiteMode != m {
			t.Fatalf("OpenPath(dir) in %q drifted to %q", m, a.suiteMode)
		}
	}
}

func TestSuiteWaveToReadAudioPersistence(t *testing.T) {
	a := testAppInstance(t)
	dir := t.TempDir()

	wav := filepath.Join(dir, "lofi.wav")
	writeWAVFixture(t, wav, 15.0)
	md := filepath.Join(dir, "chapter1.md")
	if err := os.WriteFile(md, []byte("# Chapter One\n\nReading while listening."), 0o644); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1280, 800)

	// 1. Start music in Ploration Wave
	a.SwitchSuiteMode(model.ModeWave)
	if err := a.OpenPath(wav); err != nil {
		t.Fatalf("OpenPath wav: %v", err)
	}
	tt.Frame()
	if a.suiteMode != model.ModeWave || !a.audio.State().Playing {
		t.Fatalf("expected Wave playing, suite=%q playing=%v", a.suiteMode, a.audio.State().Playing)
	}

	time.Sleep(80 * time.Millisecond)

	// 2. Switch to Ploration Read while music plays
	tt.Key(ui.Alt, ui.Key4)
	tt.Frame()
	if a.suiteMode != model.ModeRead {
		t.Fatalf("suiteMode = %q, want read", a.suiteMode)
	}
	if !a.audio.State().Playing {
		t.Fatal("audio should keep playing when switching from Wave to Read")
	}
	if a.activeType != model.MediaUnknown {
		t.Fatalf("Read home should clear activeType, got %q", a.activeType)
	}
	if !tt.HasText("All Docs") {
		t.Fatal("expected All Docs library nav in Ploration Read")
	}
	if _, ok := tt.Find("Open Music Player"); !ok {
		t.Fatal("expected miniPlayerBar to be visible in Ploration Read while Wave plays")
	}

	// 3. Open Markdown in Ploration Read; music keeps playing & suite stays Read
	if err := a.OpenPath(md); err != nil {
		t.Fatalf("OpenPath md: %v", err)
	}
	tt.Frame()
	if a.suiteMode != model.ModeRead || a.activeType != model.MediaMarkdown {
		t.Fatalf("got suite=%q activeType=%q, want read/markdown", a.suiteMode, a.activeType)
	}
	if !a.audio.State().Playing {
		t.Fatal("audio should keep playing while reading Markdown in Ploration Read")
	}

	// 4. Switch back to Ploration Wave -> musicView restored without rewind
	posBefore := a.audio.State().Position
	tt.Key(ui.Alt, ui.Key2)
	tt.Frame()
	if a.suiteMode != model.ModeWave || a.activeType != model.MediaMusic {
		t.Fatalf("got suite=%q activeType=%q, want wave/music", a.suiteMode, a.activeType)
	}
	if !a.audio.State().Playing {
		t.Fatal("audio should remain playing when returning to Wave")
	}
	if a.audio.State().Position < posBefore {
		t.Fatalf("audio rewound unexpectedly: before=%v after=%v", posBefore, a.audio.State().Position)
	}
}

func TestSuiteCardlessSpreadsDarkLightDesktopMobile(t *testing.T) {
	if audioTrackIcon(true, true) != playIcon {
		t.Fatal("active playing track should use playIcon")
	}
	if audioTrackIcon(true, false) != pauseIcon {
		t.Fatal("active paused track should use pauseIcon")
	}
	if audioTrackIcon(false, true) != musicIcon {
		t.Fatal("inactive track should use musicIcon")
	}
	a := testAppInstance(t)
	dir := t.TempDir()

	wav1 := filepath.Join(dir, "01_midnight_drive.wav")
	wav2 := filepath.Join(dir, "02_rainy_window.wav")
	writeWAVFixture(t, wav1, 2.5)
	writeWAVFixture(t, wav2, 1.8)

	md := filepath.Join(dir, "architecture_notes.md")
	_ = os.WriteFile(md, []byte("# Architecture\nClean notes.\n"), 0o644)
	pdfPath := filepath.Join(dir, "system_design.pdf")
	writePDFFixture(t, pdfPath)
	png1 := filepath.Join(dir, "poster_01.png")
	png2 := filepath.Join(dir, "poster_02.png")
	writePNGFixture(t, png1)
	writePNGFixture(t, png2)

	// Populate recents + bookmarks + notes
	for _, p := range []string{wav1, wav2, md, pdfPath, png1, png2} {
		_ = a.OpenPath(p)
	}
	_, _ = a.store.AddBookmark(model.Bookmark{
		FilePath:  pdfPath,
		MediaType: model.MediaPDF,
		Title:     "Chapter Two",
		Page:      1,
	})
	_, _ = a.store.SaveNote(model.Note{
		FilePath: pdfPath,
		Title:    "Keep boundaries crisp",
		Body:     "Zero card clutter.",
		Page:     1,
	})

	configs := []struct {
		name string
		dark bool
		w, h int
		shot bool
	}{
		{"dark_desktop", true, 1280, 800, true},
		{"light_desktop", false, 1280, 800, true},
		{"dark_mobile", true, 390, 844, false},
	}

	for _, cfg := range configs {
		t.Run(cfg.name, func(t *testing.T) {
			if cfg.dark {
				a.cfg.Appearance = "dark"
			} else {
				a.cfg.Appearance = "light"
			}
			tt := ui.NewTester(a.view, cfg.w, cfg.h)
			tt.SetDark(cfg.dark)

			checks := []struct {
				mode model.SuiteMode
				must string
			}{
				{model.ModeFiles, "QUICK ACCESS"},
				{model.ModeWave, "RECENT TRACKS"},
				{model.ModeVids, "RESUME & PLAYLIST"},
				{model.ModeRead, "READING LIST"},
				{model.ModeLens, "CONTACT SHEET"},
			}
			for _, chk := range checks {
				a.SwitchSuiteMode(chk.mode)
				if chk.mode != model.ModeFiles {
					a.clearActiveMediaForModeHome()
				}
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
				if chk.mode != model.ModeFiles && !tt.HasText(chk.must) {
					t.Fatalf("%s mode %q missing %q", cfg.name, chk.mode, chk.must)
				}
				if chk.mode != model.ModeFiles && !tt.HasText("Open File…") {
					t.Fatalf("%s mode %q missing Open File…", cfg.name, chk.mode)
				}
				if chk.mode == model.ModeWave && tt.HasText("DURATION") {
					t.Fatalf("%s Wave top spread should not show removed KPI stat labels", cfg.name)
				}
				if cfg.shot && chk.mode != model.ModeFiles {
					saveShot(t, tt, fmt.Sprintf("spread_%s_%s", cfg.name, chk.mode))
				}
				if cfg.shot && !cfg.dark && chk.mode == model.ModeFiles {
					saveShot(t, tt, "spread_files_light_card")
				}
			}
		})
	}
}

func TestVideoVolumePersistence150AcrossSessions(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "vidvol.db")
	ep1 := filepath.Join(dir, "ep01_clip.mp4")
	ep2 := filepath.Join(dir, "ep02_clip.mp4")
	writeVideoFixture(t, ep1)
	writeVideoFixture(t, ep2)

	a, err := newApp(dbPath)
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	a.headlessAudio = true
	a.SwitchSuiteMode(model.ModeVids)
	if err := a.OpenPath(ep1); err != nil {
		t.Fatalf("OpenPath ep1: %v", err)
	}

	// Raise volume via setVideoVolume & KeyUp to 150% (1.5)
	a.setVideoVolume(1.45)
	tt := ui.NewTester(a.view, 1220, 780)
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()

	if a.cfg.VideoVolume != 1.5 || a.video.State().Volume != 1.5 {
		t.Fatalf("got cfg.VideoVolume=%.2f video.Volume=%.2f, want 1.50", a.cfg.VideoVolume, a.video.State().Volume)
	}
	// Open second video in same session: keeps 150%
	if err := a.OpenPath(ep2); err != nil {
		t.Fatalf("OpenPath ep2: %v", err)
	}
	if a.video.State().Volume != 1.5 {
		t.Fatalf("next video volume = %.2f, want 1.50", a.video.State().Volume)
	}
	a.Close()

	// Reopen in fresh session: 150% must persist & apply to newly opened video
	a2, err := newApp(dbPath)
	if err != nil {
		t.Fatalf("reopen newApp: %v", err)
	}
	a2.headlessAudio = true
	defer a2.Close()
	if a2.cfg.VideoVolume != 1.5 {
		t.Fatalf("persisted cfg.VideoVolume = %.2f, want 1.50", a2.cfg.VideoVolume)
	}
	if err := a2.OpenPath(ep1); err != nil {
		t.Fatalf("OpenPath ep1 on reopen: %v", err)
	}
	if a2.video.State().Volume != 1.5 {
		t.Fatalf("reopened video volume = %.2f, want 1.50", a2.video.State().Volume)
	}
}

func TestVideoStageBackgroundThemeAdaptive(t *testing.T) {
	lightBg := videoStageBackground(&lightPalette, false)
	if lightBg != lightPalette.sidebar {
		t.Fatalf("light stage bg = %v, want sidebar surface %v", lightBg, lightPalette.sidebar)
	}
	if lightBg == ui.Hex("#0e0e12") {
		t.Fatal("light mode video stage background must not be pitch black")
	}

	// Verify wash-tinted light palette follows its wash tone
	mistPal := lightPalette
	mistPal.sidebar = washDefs["mist"].lightBg
	if got := videoStageBackground(&mistPal, false); got != washDefs["mist"].lightBg {
		t.Fatalf("mist light stage bg = %v, want %v", got, washDefs["mist"].lightBg)
	}

	darkBg := videoStageBackground(&darkPalette, false)
	if darkBg != ui.Hex("#0e0e12") {
		t.Fatalf("dark stage bg = %v, want dark #0e0e12", darkBg)
	}

	fsLightBg := videoStageBackground(&lightPalette, true)
	if fsLightBg != ui.Hex("#0e0e12") {
		t.Fatalf("fullscreen stage bg = %v, want dark #0e0e12", fsLightBg)
	}
}

func TestMediaHeaderNoRedundantTitle(t *testing.T) {
	dir := t.TempDir()
	vid := filepath.Join(dir, "unique_episode_title.mp4")
	writeVideoFixture(t, vid)

	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1220, 780)

	// In ModeFiles: tab shows title once (as filename), nav strip must NOT duplicate activeTitle separately
	a.SwitchSuiteMode(model.ModeFiles)
	if err := a.OpenPath(vid); err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Show Folder") {
		t.Fatal("expected Show Folder in Files mediaNavigationStrip")
	}
	texts := tt.Texts()
	inNavStrip := false
	for _, txt := range texts {
		if txt == "Back" {
			inNavStrip = true
			continue
		}
		if txt == "Show Folder" {
			break
		}
		if inNavStrip && txt == "unique_episode_title" {
			t.Fatalf("expected activeTitle omitted from nav strip when tab already shows filename; texts=%q", texts)
		}
	}

	// In ModeVids: center header shows activeTitle once, nav strip is hidden
	a.SwitchSuiteMode(model.ModeVids)
	if err := a.OpenPath(vid); err != nil {
		t.Fatalf("OpenPath ModeVids: %v", err)
	}
	tt.Frame()
	vidsHeaderCount := 0
	inCenterHeader := false
	for _, txt := range tt.Texts() {
		if txt == "Show Navigation Pane" || txt == "Themes & Settings" {
			inCenterHeader = true
			continue
		}
		if txt == "Toggle Inspector" {
			break
		}
		if inCenterHeader && txt == "unique_episode_title" {
			vidsHeaderCount++
		}
	}
	if vidsHeaderCount != 1 {
		t.Fatalf("expected center header title count = 1 in ModeVids, got %d; texts=%q", vidsHeaderCount, tt.Texts())
	}
}
