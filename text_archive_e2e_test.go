package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ploration/internal/explorer"
	"ploration/internal/model"
)

func writeZIPTestFixture(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTarGzTestFixture(t *testing.T, tgzPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(body)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

func waitExplorerBatchDone(t *testing.T, tt *ui.Tester, a *App) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !a.exp.BatchActive {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for explorer batch operation")
}

func TestTextAndCodeViewerE2E(t *testing.T) {
	dir := t.TempDir()

	var goSrc strings.Builder
	goSrc.WriteString("package demo\n\n")
	goSrc.WriteString("import \"fmt\"\n\n")
	goSrc.WriteString("type Service struct {\n\tPort int\n}\n\n")
	goSrc.WriteString("func NewService(port int) *Service {\n\treturn &Service{Port: port}\n}\n\n")
	for i := 1; i <= 35; i++ {
		fmt.Fprintf(&goSrc, "func helper%02d() { fmt.Println(\"line-%02d\") }\n", i, i)
	}
	goSrc.WriteString("func TargetNeedleFunc() string {\n\treturn \"eureka\"\n}\n")

	goPath := filepath.Join(dir, "service.go")
	if err := os.WriteFile(goPath, []byte(goSrc.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	tsPath := filepath.Join(dir, "worker.ts")
	if err := os.WriteFile(tsPath, []byte("export interface Job { id: string }\nexport function runJob(j: Job): string { return j.id; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("Catatanku hari ini\nBaris kedua cukup panjang untuk menguji fitur word wrap pada tampilan mobile.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := testAppInstance(t)
	a.cfg.ReaderTheme = model.ReaderLight
	tt := ui.NewTester(a.view, 1280, 800)

	// 1. Open .go source code inside Ploration Read
	a.SwitchSuiteMode(model.ModeRead)
	if err := a.OpenPath(goPath); err != nil {
		t.Fatalf("OpenPath go: %v", err)
	}
	tt.Frame()
	if a.suiteMode != model.ModeRead || a.activeType != model.MediaText || a.textDoc == nil {
		t.Fatalf("unexpected state opening .go: suite=%q type=%q textDoc=%v", a.suiteMode, a.activeType, a.textDoc)
	}
	if !tt.HasText("GO") || !tt.HasText("Line #") || !tt.HasText("Wrap") || !tt.HasText("Copy") {
		t.Fatalf("expected text/code toolbar chips; texts=%q", tt.Texts())
	}
	if len(a.toc) == 0 {
		t.Fatal("expected symbol outline TOC items for Go source")
	}

	// 2. Toggle Line # and Wrap buttons cleanly
	if err := tt.Click("Line #"); err != nil {
		t.Fatalf("click Line #: %v", err)
	}
	tt.Frame()
	if !a.textHideLineNo {
		t.Fatal("expected textHideLineNo true after clicking Line #")
	}
	if err := tt.Click("Line #"); err != nil {
		t.Fatalf("re-click Line #: %v", err)
	}
	tt.Frame()
	if a.textHideLineNo {
		t.Fatal("expected textHideLineNo false after second click")
	}

	if err := tt.Click("Wrap"); err != nil {
		t.Fatalf("click Wrap: %v", err)
	}
	tt.Frame()
	if !a.textWrap {
		t.Fatal("expected textWrap true after clicking Wrap")
	}

	// 3. Search inside source code and jump to match
	a.searchOpen = true
	a.searchQ = "TargetNeedleFunc"
	a.runSearch()
	tt.Frame()
	if len(a.searchMatches) == 0 || a.textSelLine < 30 {
		t.Fatalf("expected search match near bottom line, matches=%d selLine=%d", len(a.searchMatches), a.textSelLine)
	}

	// 4. Bookmark selected line & verify persisted line bookmark
	a.addCurrentBookmark()
	tt.Frame()
	if len(a.bookmarks) == 0 || !strings.HasPrefix(a.bookmarks[0].Title, "Line ") {
		t.Fatalf("expected line bookmark saved, got %+v", a.bookmarks)
	}

	// 5. Switch to Dark ReaderTheme and render cleanly on Mobile viewport
	a.setReaderTheme(model.ReaderDark)
	ttMobile := ui.NewTester(a.view, 390, 844)
	ttMobile.Frame()
	if a.suiteMode != model.ModeRead || a.activeType != model.MediaText {
		t.Fatalf("mobile dark resize drifted suite=%q type=%q", a.suiteMode, a.activeType)
	}

	// 6. Open TypeScript .ts file -> must resolve to MediaText (code), NOT MediaVideo
	if err := a.OpenPath(tsPath); err != nil {
		t.Fatalf("OpenPath ts: %v", err)
	}
	tt.Frame()
	if a.activeType != model.MediaText || a.textDoc == nil || a.textDoc.Language != "TypeScript" {
		t.Fatalf("TypeScript .ts opened as type=%q doc=%+v", a.activeType, a.textDoc)
	}

	// 7. Open .txt file
	if err := a.OpenPath(txtPath); err != nil {
		t.Fatalf("OpenPath txt: %v", err)
	}
	tt.Frame()
	if a.activeType != model.MediaText || a.textDoc == nil || !tt.HasText("PLAIN") {
		t.Fatalf("TXT opened as type=%q lang=%v", a.activeType, a.textDoc)
	}
}

func TestVirtualArchiveBrowserAndExtractorE2E(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bundle.zip")
	writeZIPTestFixture(t, zipPath, map[string]string{
		"project/README.txt":  "Panduan Penggunaan\nVersi 1.0",
		"project/src/main.go": "package main\nfunc main() { println(\"from zip\") }\n",
		"top.json":            "{\"ok\":true}\n",
	})

	tgzPath := filepath.Join(dir, "logs.tar.gz")
	writeTarGzTestFixture(t, tgzPath, map[string]string{
		"app/server.log": "INFO boot ok\nWARN cache cold\n",
	})

	destDir := filepath.Join(dir, "drop_target")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}

	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1280, 800)
	a.SwitchSuiteMode(model.ModeFiles)
	a.OpenExplorerDir(dir)
	tt.Frame()

	tab := a.expTab()
	if tab == nil {
		t.Fatal("expected active explorer tab")
	}

	// 1. Find bundle.zip entry and open it virtually (7-Zip style browse)
	var zipEnt explorer.Entry
	foundZip := false
	for _, e := range tab.Entries {
		if e.Name == "bundle.zip" {
			zipEnt = e
			foundZip = true
			break
		}
	}
	if !foundZip || !zipEnt.IsArchive {
		t.Fatalf("expected bundle.zip IsArchive entry, got found=%v ent=%+v", foundZip, zipEnt)
	}

	a.OpenEntry(zipEnt)
	tt.Frame()
	wantRootArc := explorer.JoinArchivePath(zipPath, "")
	if tab.location().Dir != wantRootArc {
		t.Fatalf("virtual archive Dir = %q, want %q", tab.location().Dir, wantRootArc)
	}
	if !tt.HasText("Extract All") || !tt.HasText("project") || !tt.HasText("top.json") {
		t.Fatalf("expected virtual archive root listing + Extract All; texts=%q", tt.Texts())
	}
	// Command bar inside read-only archive must hide New Folder
	if tt.HasText("New Folder") {
		t.Fatal("New Folder should be hidden inside read-only archive")
	}

	// 2. Enter nested virtual directory project/src
	srcDirVirtual := explorer.JoinArchivePath(zipPath, "project/src")
	a.OpenExplorerDir(srcDirVirtual)
	tt.Frame()
	if tab.location().Dir != srcDirVirtual || len(tab.Entries) != 1 || tab.Entries[0].Name != "main.go" {
		t.Fatalf("nested virtual dir %q entries = %+v", tab.location().Dir, tab.Entries)
	}

	// 3. Select main.go and wait for virtual preview snippet
	mainVirtualPath := tab.Entries[0].Path
	a.SelectEntry(tab, mainVirtualPath, false, false)
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !a.exp.PreviewLoading && strings.Contains(a.exp.PreviewText, "from zip") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !strings.Contains(a.exp.PreviewText, "from zip") {
		t.Fatalf("expected PreviewText for archived main.go, got %q (err=%q)", a.exp.PreviewText, a.exp.PreviewErr)
	}

	// 4. Search inside virtual archive (from root finds README.txt recursively; in subfolder finds main.go)
	a.OpenExplorerDir(wantRootArc)
	tt.Frame()
	a.runTabSearch(tab, "README")
	sDeadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(sDeadline) {
		tt.Frame()
		if !tab.Searching && len(tab.Entries) == 1 && tab.Entries[0].Name == "README.txt" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if tab.Searching || len(tab.Entries) != 1 || tab.Entries[0].Name != "README.txt" {
		t.Fatalf("archive search 'README' entries = %+v (searching=%v)", tab.Entries, tab.Searching)
	}
	a.runTabSearch(tab, "")
	a.OpenExplorerDir(srcDirVirtual)
	tt.Frame()

	// 5. Open archived main.go directly -> renders inside Ploration Text/Code viewer, and GoUp returns to virtual archive folder!
	a.SelectEntry(tab, mainVirtualPath, false, false)
	a.OpenEntry(tab.Entries[0])
	tt.Frame()
	if a.activeType != model.MediaText || a.textDoc == nil || !strings.Contains(a.textDoc.Raw, "from zip") {
		t.Fatalf("failed opening archived main.go in viewer: type=%q err=%q", a.activeType, a.loadErr)
	}
	a.GoUp()
	tt.Frame()
	if tab.location().Dir != srcDirVirtual || a.activeType != model.MediaUnknown {
		t.Fatalf("GoUp from archived file = Dir:%q type:%q, want Dir:%q", tab.location().Dir, a.activeType, srcDirVirtual)
	}

	// 6. Cut must be blocked cleanly inside archive; Copy + Paste into real dir must extract selected item
	a.SelectEntry(tab, mainVirtualPath, false, false)
	a.CopySelection(true)
	if len(a.exp.ClipPaths) != 0 {
		t.Fatal("Cut inside virtual archive should not stage ClipPaths")
	}
	a.CopySelection(false)
	if len(a.exp.ClipPaths) != 1 || a.exp.ClipPaths[0] != mainVirtualPath {
		t.Fatalf("Copy inside archive ClipPaths = %+v", a.exp.ClipPaths)
	}
	a.PasteIntoDir(destDir)
	waitExplorerBatchDone(t, tt, a)
	if _, err := os.Stat(filepath.Join(destDir, "main.go")); err != nil {
		t.Fatalf("expected Copy+Paste from virtual archive to extract main.go: %v", err)
	}

	// 7. Extract All of bundle.zip from inside archive
	a.OpenExplorerDir(srcDirVirtual)
	a.ExtractArchiveAction(false)
	waitExplorerBatchDone(t, tt, a)
	if _, err := os.Stat(filepath.Join(dir, "bundle", "top.json")); err != nil {
		t.Fatalf("expected Extract All bundle/top.json: %v", err)
	}

	// 8. Browse .tar.gz virtually & verify Mobile viewport renders cleanly
	a.OpenExplorerDir(explorer.JoinArchivePath(tgzPath, "app"))
	ttMob := ui.NewTester(a.view, 390, 844)
	ttMob.Frame()
	if len(tab.Entries) != 1 || tab.Entries[0].Name != "server.log" {
		t.Fatalf("tar.gz virtual entries = %+v", tab.Entries)
	}

	// 9. GoUp from virtual archive root returns cleanly to host folder dir
	a.OpenExplorerDir(explorer.JoinArchivePath(tgzPath, ""))
	tt.Frame()
	a.GoUp()
	tt.Frame()
	if filepath.Clean(tab.location().Dir) != filepath.Clean(dir) {
		t.Fatalf("GoUp from archive root = %q, want %q", tab.location().Dir, dir)
	}
}

func TestCodeEditorAndReadableSelectionE2E(t *testing.T) {
	dir := t.TempDir()
	codePath := filepath.Join(dir, "main.go")
	orig := "package main\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n"
	if err := os.WriteFile(codePath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(dir, "readonly.zip")
	writeZIPTestFixture(t, zipPath, map[string]string{
		"locked.go": "package ro\nconst X = 1\n",
	})

	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1280, 800)
	a.SwitchSuiteMode(model.ModeRead)
	if err := a.OpenPath(codePath); err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	tt.Frame()

	// 1. Line selection must NOT bind ListState.Selected (which paints solid opaque accent over dark syntax text)
	a.textSelLine = 2
	tt.Frame()
	if a.textList.Selected != nil {
		t.Fatal("expected textList.Selected to be nil so syntax colors remain legible on selected line")
	}

	// Up/Down arrows step line selection cleanly in read view
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.textSelLine != 3 {
		t.Fatalf("KeyDown in textView moved to line %d, want 3", a.textSelLine)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.textSelLine != 2 {
		t.Fatalf("KeyUp in textView moved to line %d, want 2", a.textSelLine)
	}

	// 2. Click Edit -> enter editor mode, modify buffer -> Modified + Save + Revert work
	if err := tt.Click("Edit"); err != nil {
		t.Fatalf("click Edit: %v", err)
	}
	tt.Frame()
	if !a.textEditMode {
		t.Fatal("expected textEditMode true")
	}

	// Simulate buffer edit and Revert
	edited := orig + "\nfunc AddedByEditor() int {\n\treturn 42\n}\n"
	a.textEditBuf.Set(edited)
	a.textDirty = a.textEditBuf.String() != a.textDoc.Raw
	tt.Frame()
	if !a.textDirty || !tt.HasText("Modified") {
		t.Fatalf("expected dirty Modified badge; dirty=%v texts=%q", a.textDirty, tt.Texts())
	}
	if err := tt.Click("Revert"); err != nil {
		t.Fatalf("click Revert: %v", err)
	}
	tt.Frame()
	if a.textDirty || a.textEditBuf.String() != orig {
		t.Fatalf("Revert did not restore original content: dirty=%v buf=%q", a.textDirty, a.textEditBuf.String())
	}

	// Edit again and click Save
	a.textEditBuf.Set(edited)
	a.textDirty = true
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	tt.Frame()
	diskBytes, err := os.ReadFile(codePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(diskBytes) != edited {
		t.Fatalf("saved file mismatch on disk: %q", string(diskBytes))
	}
	if a.textDirty || !strings.Contains(a.textDoc.Raw, "AddedByEditor") {
		t.Fatalf("expected reloaded document after Save; dirty=%v raw=%q", a.textDirty, a.textDoc.Raw)
	}
	foundSym := false
	for _, item := range a.toc {
		if strings.Contains(item.Title, "AddedByEditor") {
			foundSym = true
			break
		}
	}
	if !foundSym {
		t.Fatalf("expected updated TOC outline to contain AddedByEditor: %+v", a.toc)
	}

	// Switch back to Preview View
	if err := tt.Click("View"); err != nil {
		t.Fatalf("click View: %v", err)
	}
	tt.Frame()
	if a.textEditMode {
		t.Fatal("expected textEditMode false after clicking View")
	}

	// 3. Archived files remain Read-only
	if err := a.OpenPath(explorer.JoinArchivePath(zipPath, "locked.go")); err != nil {
		t.Fatalf("open archived code: %v", err)
	}
	tt.Frame()
	if !a.textReadOnly || !tt.HasText("Read-only") || tt.HasText("Edit") {
		t.Fatalf("archived code should be Read-only; readOnly=%v texts=%q", a.textReadOnly, tt.Texts())
	}
}

func TestExplorerArrowKeyUpAndDownNavigation(t *testing.T) {
	dir := t.TempDir()
	names := []string{"01_alpha.txt", "02_beta.txt", "03_gamma.txt", "04_delta.txt"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1280, 800)
	a.SwitchSuiteMode(model.ModeFiles)
	a.OpenExplorerDir(dir)
	tt.Frame()

	tab := a.expTab()
	if tab == nil || len(tab.Entries) != 4 {
		t.Fatalf("unexpected entries: %+v", tab)
	}

	// Start with Down -> 01_alpha -> 02_beta -> 03_gamma
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if tab.LastClicked != filepath.Join(dir, "01_alpha.txt") {
		t.Fatalf("first KeyDown selected %q, want 01_alpha.txt", tab.LastClicked)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if tab.LastClicked != filepath.Join(dir, "02_beta.txt") {
		t.Fatalf("second KeyDown selected %q, want 02_beta.txt", tab.LastClicked)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if tab.LastClicked != filepath.Join(dir, "03_gamma.txt") {
		t.Fatalf("third KeyDown selected %q, want 03_gamma.txt", tab.LastClicked)
	}

	// Now press KeyUp -> MUST go UP to 02_beta, then 01_alpha (NOT down!)
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if tab.LastClicked != filepath.Join(dir, "02_beta.txt") {
		t.Fatalf("first KeyUp selected %q, want 02_beta.txt (must move UP!)", tab.LastClicked)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if tab.LastClicked != filepath.Join(dir, "01_alpha.txt") {
		t.Fatalf("second KeyUp selected %q, want 01_alpha.txt (must move UP!)", tab.LastClicked)
	}
}

func TestPasswordProtectedZIPE2E(t *testing.T) {
	sevenZ, err := exec.LookPath("7z")
	if err != nil {
		t.Skip("7z not installed to build encrypted ZIP fixture")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "config.go")
	want := "package cfg\nconst Token = \"unlock-777\"\n"
	if err := os.WriteFile(src, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}

	const pass = "plorationPW!9"
	encZip := filepath.Join(dir, "vault.zip")
	if out, err := exec.Command(sevenZ, "a", "-tzip", "-mem=AES256", "-p"+pass, encZip, src).CombinedOutput(); err != nil {
		t.Fatalf("7z create AES zip: %v\n%s", err, out)
	}

	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1280, 800)
	a.SwitchSuiteMode(model.ModeFiles)
	a.OpenExplorerDir(dir)
	tt.Frame()

	// Select vault.zip & Extract All -> triggers Archive Password Required modal!
	a.SelectEntry(a.expTab(), encZip, false, false)
	tt.Frame()
	a.ExtractArchiveAction(false)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.exp.ArcPassOpen {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !a.exp.ArcPassOpen || !tt.HasText("Archive Password Required") {
		t.Fatalf("expected archive password prompt; open=%v texts=%q", a.exp.ArcPassOpen, tt.Texts())
	}

	// Wrong password keeps modal open with error
	a.exp.ArcPassBuf = "wrong"
	a.SubmitArchivePassword()
	tt.Frame()
	if !a.exp.ArcPassOpen || !strings.Contains(a.exp.ArcPassErr, "Incorrect") {
		t.Fatalf("expected Incorrect password error, got open=%v err=%q", a.exp.ArcPassOpen, a.exp.ArcPassErr)
	}

	// Correct password unlocks modal, retries Extract All cleanly, and writes decrypted file
	a.exp.ArcPassBuf = pass
	a.SubmitArchivePassword()
	waitExplorerBatchDone(t, tt, a)
	if a.exp.ArcPassOpen {
		t.Fatal("password modal should close after unlocking")
	}
	got, err := os.ReadFile(filepath.Join(dir, "vault", "config.go"))
	if err != nil || string(got) != want {
		t.Fatalf("decrypted extracted config.go = (%q, %v)", string(got), err)
	}

	// Browsing inside unlocked archive and opening config.go works directly with cached session password!
	arcRoot := explorer.JoinArchivePath(encZip, "")
	a.OpenExplorerDir(arcRoot)
	tt.Frame()
	if len(a.expTab().Entries) != 1 {
		t.Fatalf("expected 1 entry inside vault.zip, got %+v", a.expTab().Entries)
	}
	a.OpenEntry(a.expTab().Entries[0])
	tt.Frame()
	if a.activeType != model.MediaText || a.textDoc == nil || a.textDoc.Raw != want {
		t.Fatalf("opening encrypted archived file failed: type=%q doc=%+v err=%q", a.activeType, a.textDoc, a.loadErr)
	}
}
