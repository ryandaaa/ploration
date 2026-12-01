package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ploration/internal/model"
)

func testAppInstance(t *testing.T) *App {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	a, err := newApp(dbPath)
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	a.headlessAudio = true
	t.Cleanup(a.Close)
	return a
}

func saveShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("PLORATION_SHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func writeWAVFixture(t *testing.T, path string, sec float64) {
	t.Helper()
	const sr = 48000
	n := int(sec * sr)
	dataLen := n * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], sr)
	binary.LittleEndian.PutUint32(buf[28:32], sr*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	for i := range n {
		v := int16(10000 * math.Sin(2*math.Pi*440*float64(i)/sr))
		binary.LittleEndian.PutUint16(buf[44+i*2:46+i*2], uint16(v))
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePDFFixture(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	var offsets []int
	writeObj := func(id int, body string) {
		for len(offsets) < id {
			offsets = append(offsets, 0)
		}
		offsets[id-1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	buf.WriteString("%PDF-1.4\n")
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [4 0 R 6 0 R] /Count 2 >>")
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents 5 0 R >>")
	c1 := "BT /F1 24 Tf 72 700 Td (Ploration PDF Reader) Tj 0 -36 Td (Click this sentence to highlight.) Tj ET"
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c1), c1))
	writeObj(6, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents 7 0 R >>")
	c2 := "BT /F1 24 Tf 72 700 Td (Second Page Content) Tj 0 -36 Td (Ploration search match two.) Tj ET"
	writeObj(7, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c2), c2))
	writeObj(8, "<< /Type /Outlines /First 9 0 R /Last 10 0 R /Count 2 >>")
	writeObj(9, "<< /Title (Introduction) /Parent 8 0 R /Next 10 0 R /Dest [4 0 R /Fit] >>")
	writeObj(10, "<< /Title (Chapter Two) /Parent 8 0 R /Prev 9 0 R /Dest [6 0 R /Fit] >>")
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeEPUBFixture(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name string, body []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(body)
	}
	add("mimetype", []byte("application/epub+zip"))
	add("META-INF/container.xml", []byte(`<?xml version="1.0"?><container version="1.0"><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`))
	var imgBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 120, 60))
	for y := range 60 {
		for x := range 120 {
			img.Set(x, y, color.RGBA{uint8(140 + x), 180, 230, 255})
		}
	}
	_ = png.Encode(&imgBuf, img)
	add("OEBPS/cover.png", imgBuf.Bytes())
	add("OEBPS/content.opf", []byte(`<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Design of Waves</dc:title><dc:creator>Ryanda</dc:creator></metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="ch2" href="ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="ch1"/><itemref idref="ch2"/></spine>
</package>`))
	add("OEBPS/nav.xhtml", []byte(`<html><body><nav epub:type="toc"><ol><li><a href="ch1.xhtml">Prologue</a></li><li><a href="ch2.xhtml">Waves</a></li></ol></nav></body></html>`))
	add("OEBPS/ch1.xhtml", []byte(`<html><body><h1>Prologue</h1><p>This is a lightweight EPUB paragraph ready for Ploration highlights.</p><img src="cover.png" alt="Cover"/></body></html>`))
	add("OEBPS/ch2.xhtml", []byte(`<html><body><h2>Waves</h2><p>Second chapter text for Ploration reader search.</p></body></html>`))
	_ = zw.Close()
}

func writeVideoFixture(t *testing.T, path string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	cmd := exec.Command("ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=24:duration=1.2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1.2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v (%s)", err, string(out))
	}
}

func TestAppHomeSettingsAndPalette(t *testing.T) {
	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	if !tt.HasText("QUICK ACCESS") || !tt.HasText("New Folder") {
		t.Fatalf("explorer home missing; texts=%q", tt.Texts())
	}
	saveShot(t, tt, "01_explorer_light_paper")
	if err := tt.Click("Recent Media"); err != nil {
		t.Fatalf("click Recent Media: %v", err)
	}
	tt.Frame()
	if !tt.HasText("All-in-One Lightweight Media & Reader") {
		t.Fatalf("recent media text missing; texts=%q", tt.Texts())
	}

	// Open settings and switch wash + reader theme + dark mode
	if err := tt.Click("Themes & Settings"); err != nil {
		t.Fatalf("click settings: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Appearance & Reader Settings") {
		t.Fatal("settings overlay did not open")
	}
	if err := tt.Click("Paper"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if r, ok := tt.Find("Plain"); ok {
		tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 200)
		tt.Frame()
	}
	if err := tt.Click("Matcha Pastel"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("sepia"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("A+"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "02_settings_dark_aurora")

	if a.cfg.Wash != "aurora" || a.cfg.ReaderTheme != model.ReaderSepia || a.cfg.ReaderFontSize != 17 {
		t.Fatalf("settings not updated: %+v", a.cfg)
	}

	// Close settings via Escape, open Command Palette
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("Escape did not close settings")
	}
	if err := tt.Click("Quick Switcher (Ctrl+K)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Open File…") {
		t.Fatal("command palette did not show actions")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.paletteOpen {
		t.Fatal("Escape did not close palette")
	}
}

func TestAppMusicMiniPlayerAndVideoAutoPause(t *testing.T) {
	dir := t.TempDir()
	song1 := filepath.Join(dir, "01_LoFi_Beat.wav")
	song2 := filepath.Join(dir, "02_Ambient_Rain.wav")
	vid := filepath.Join(dir, "lecture.mp4")
	md := filepath.Join(dir, "notes.md")
	writeWAVFixture(t, song1, 15.0)
	writeWAVFixture(t, song2, 15.0)
	writeVideoFixture(t, vid)
	_ = os.WriteFile(md, []byte("# Study Notes\n\nListening to music while reading.\n"), 0o644)

	a := testAppInstance(t)
	if err := a.OpenPath(song1); err != nil {
		t.Fatalf("OpenPath music: %v", err)
	}

	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	if !tt.HasText("01_LoFi_Beat") || !tt.HasText("UP NEXT (2)") {
		t.Fatalf("music view texts=%q", tt.Texts())
	}
	saveShot(t, tt, "03_music_player")

	// Switch between tabs while music plays -> switching back must NOT rewind music!
	a.audio.Seek(6 * time.Second)
	a.NewTab(dir)
	tt.Frame()
	a.SwitchTab(0)
	tt.Frame()
	if pos := a.audio.State().Position; pos < 5*time.Second {
		t.Fatalf("expected music position to stay >= 5s after tab switch, got %v", pos)
	}

	// Open Markdown while music is playing -> Mini-Player bar should appear!
	if err := a.OpenPath(md); err != nil {
		t.Fatalf("OpenPath md: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Study Notes") || !tt.HasText("01_LoFi_Beat") {
		t.Fatalf("expected markdown + mini-player bar; texts=%q", tt.Texts())
	}
	saveShot(t, tt, "04_markdown_with_miniplayer")

	// Open Video -> Music should auto-pause!
	if !a.audio.State().Playing {
		t.Fatal("music should still be playing before video")
	}
	if err := a.OpenPath(vid); err != nil {
		t.Fatalf("OpenPath video: %v", err)
	}
	if a.audio.State().Playing {
		t.Fatal("music did not auto-pause when video opened")
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.video != nil && a.video.State().Ready {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if a.video == nil || !a.video.State().Ready {
		t.Fatalf("video never became ready: %+v", a.video.State())
	}
	tt.Frame()
	if tt.HasText("Close Mini Player") || tt.HasText("UP NEXT") || tt.HasText("NEXT IN QUEUE") {
		t.Fatalf("music mini-player/queue bled into video mode; texts=%q", tt.Texts())
	}
	saveShot(t, tt, "05_video_player")
}

func TestAppPDFPowerReaderAndPersistence(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "persist.db")
	pdfPath := filepath.Join(dir, "research.pdf")
	writePDFFixture(t, pdfPath)

	a, err := newApp(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	a.headlessAudio = true
	if err := a.OpenPath(pdfPath); err != nil {
		t.Fatalf("OpenPath PDF: %v", err)
	}

	tt := ui.NewTester(a.view, 1220, 780)
	a.video.Pause()
	tt.Frame()
	if !tt.HasText("Page 1 / 2") || !tt.HasText("Introduction") {
		t.Fatalf("PDF view or TOC missing: %q", tt.Texts())
	}

	// Search in PDF
	if err := tt.Click("Find (Ctrl+F)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Ploration")
	tt.Frame()
	if !tt.HasText("1 / 2") {
		t.Fatalf("expected 1 / 2 search matches; texts=%q", tt.Texts())
	}

	// Jump to Chapter Two in Outline
	if err := tt.Click("Chapter Two"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pdfPage != 1 || !tt.HasText("Page 2 / 2") {
		t.Fatalf("did not jump to page 2: page=%d", a.pdfPage)
	}

	// Select text on Page 2 via normalized hit and save highlight + bookmark + note
	matches, _ := a.pdfDoc.Search("Second Page Content")
	if len(matches) == 0 || len(matches[0].Rects) == 0 {
		t.Fatal("expected match on page 2")
	}
	r := matches[0].Rects[0]
	cs, cl, quote, rects, ok := a.pdfDoc.CharRangeAtNormalized(1, r.X+r.W/2, r.Y+r.H/2)
	if !ok {
		t.Fatal("CharRangeAtNormalized failed")
	}
	a.pdfSelStart, a.pdfSelLen, a.pdfSelQuote, a.pdfSelRects = cs, cl, quote, rects
	a.hlColor = "mint"
	tt.Frame()
	if err := tt.Click("Highlight"); err != nil {
		t.Fatalf("click Highlight: %v", err)
	}
	tt.Frame()
	if len(a.highlights) != 1 {
		t.Fatalf("expected 1 saved highlight, got %d", len(a.highlights))
	}
	if err := tt.Click("Bookmark (Ctrl+D)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.bookmarks) != 1 {
		t.Fatalf("expected 1 bookmark, got %d", len(a.bookmarks))
	}
	a.rightTab = 2 // Notes & Highlights tab
	tt.Frame()
	saveShot(t, tt, "06_pdf_highlight_and_notes")
	a.Close()

	// Reopen in fresh App instance -> resume page 2 + highlight + bookmark restored
	a2, err := newApp(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	if err := a2.OpenPath(pdfPath); err != nil {
		t.Fatal(err)
	}
	if a2.pdfPage != 1 || len(a2.highlights) != 1 || len(a2.bookmarks) != 1 {
		t.Fatalf("persistence failed: page=%d hl=%d bm=%d", a2.pdfPage, len(a2.highlights), len(a2.bookmarks))
	}
}

func TestAppEPUBPowerReaderAndMobileLayout(t *testing.T) {
	dir := t.TempDir()
	epubPath := filepath.Join(dir, "book.epub")
	writeEPUBFixture(t, epubPath)

	a := testAppInstance(t)
	a.setReaderTheme(model.ReaderSepia)
	if err := a.OpenPath(epubPath); err != nil {
		t.Fatalf("OpenPath EPUB: %v", err)
	}

	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	if !tt.HasText("Ch 1 / 2") || !tt.HasText("Prologue") {
		t.Fatalf("EPUB chapter 1 missing: %q", tt.Texts())
	}

	// Click paragraph to select, then click Highlight
	if err := tt.Click("This is a lightweight EPUB paragraph ready for Ploration highlights."); err != nil {
		t.Fatalf("click EPUB paragraph: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Highlight"); err != nil {
		t.Fatalf("click EPUB Highlight: %v", err)
	}
	tt.Frame()
	if len(a.highlights) != 1 {
		t.Fatalf("expected 1 EPUB highlight, got %d", len(a.highlights))
	}
	saveShot(t, tt, "07_epub_sepia_highlight")

	// Switch to Mobile viewport (390x844) and test Drawer & Sheet!
	ttMob := ui.NewTester(a.view, 390, 844)
	ttMob.Frame()
	saveShot(t, ttMob, "08_mobile_epub")
	if err := ttMob.Click("Navigation & Library"); err != nil {
		t.Fatalf("open mobile drawer: %v", err)
	}
	ttMob.Advance(700 * time.Millisecond)
	ttMob.Frame()
	if !a.mobileLeft {
		t.Fatal("mobileLeft drawer did not open")
	}
	saveShot(t, ttMob, "09_mobile_drawer")
}

func TestAppSadPathsAndErrorRecovery(t *testing.T) {
	dir := t.TempDir()
	a := testAppInstance(t)
	tt := ui.NewTester(a.view, 1100, 700)

	// 1. Missing file shows error card cleanly
	missing := filepath.Join(dir, "does_not_exist.pdf")
	if err := a.OpenPath(missing); err == nil {
		t.Fatal("expected error for missing file")
	}
	tt.Frame()
	if !tt.HasText("Could not open file") {
		t.Fatalf("expected error view; texts=%q", tt.Texts())
	}
	saveShot(t, tt, "10_sadpath_error_card")

	// 2. Corrupt PDF
	badPDF := filepath.Join(dir, "bad.pdf")
	_ = os.WriteFile(badPDF, []byte("%PDF-1.7\ncorrupted"), 0o644)
	if err := a.OpenPath(badPDF); err == nil {
		t.Fatal("expected error for corrupt PDF")
	}
	tt.Frame()
	if !tt.HasText("Could not open file") {
		t.Fatal("corrupt PDF did not show error view")
	}

	// 3. Binary file disguised as Markdown
	badMD := filepath.Join(dir, "binary.md")
	_ = os.WriteFile(badMD, []byte{0x00, 0xff, 0xfe, 0x01}, 0o644)
	if err := a.OpenPath(badMD); err == nil {
		t.Fatal("expected error for binary MD")
	}

	// 4. Open valid file -> delete it from disk -> refreshRecents flags Missing -> Remove from Recents clears it
	tempMD := filepath.Join(dir, "vanish.md")
	_ = os.WriteFile(tempMD, []byte("# Ephemeral"), 0o644)
	if err := a.OpenPath(tempMD); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(tempMD)
	a.refreshRecents()
	if len(a.recents) == 0 || !a.recents[0].Missing {
		t.Fatalf("expected Missing=true for deleted recent, got %+v", a.recents)
	}
	if err := a.OpenPath(tempMD); err == nil {
		t.Fatal("expected error opening deleted recent")
	}
	tt.Frame()
	if err := tt.Click("Remove from Recents"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.recents) != 0 || tt.HasText("Could not open file") {
		t.Fatalf("Remove from Recents failed: recents=%d, texts=%q", len(a.recents), tt.Texts())
	}

	// 5. Empty folder does not panic
	emptyDir := filepath.Join(dir, "empty")
	_ = os.MkdirAll(emptyDir, 0o755)
	a.openFolder(emptyDir)
	if len(a.folderFiles) != 0 {
		t.Fatalf("expected 0 folderFiles, got %d", len(a.folderFiles))
	}
}

func TestAppMusicWorkspaceThemesAndMobile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Midnight Sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	song1 := filepath.Join(dir, "01_LoFi_Beat.wav")
	song2 := filepath.Join(dir, "02_Ambient_Rain.wav")
	writeWAVFixture(t, song1, 12.0)
	writeWAVFixture(t, song2, 12.0)

	// Add folder cover.png so cover extraction & rendering are exercised end-to-end.
	coverImg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			coverImg.Set(x, y, color.RGBA{R: uint8(40 + x*2), G: 90, B: uint8(160 + y), A: 255})
		}
	}
	cf, err := os.Create(filepath.Join(dir, "cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(cf, coverImg)
	_ = cf.Close()

	a := testAppInstance(t)
	if err := a.OpenPath(song1); err != nil {
		t.Fatalf("OpenPath music: %v", err)
	}
	tt := ui.NewTester(a.view, 1180, 760)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("01_LoFi_Beat") || !tt.HasText("UP NEXT (2)") || !tt.HasText("NOW PLAYING") {
		t.Fatalf("expected Ploration music workspace; texts=%q", tt.Texts())
	}
	if err := tt.Click("Filter tracks"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ambient")
	tt.Frame()
	if !tt.HasText("(1 shown)") {
		t.Fatalf("expected filtered count; texts=%q", tt.Texts())
	}
	a.musicFilter = ""
	tt.Frame()

	// Verify Dark & Monochrome themes
	tt.SetDark(true)
	a.setAppearance("dark")
	tt.Frame()
	saveShot(t, tt, "23_music_dark")

	a.setWash("mono")
	tt.Frame()
	saveShot(t, tt, "24_music_monochrome")

	// Mobile reflow (< 720dp)
	tt.SetSize(420, 780)
	tt.Frame()
	saveShot(t, tt, "25_music_mobile")
}

func TestAppVideoProPlayerContextMenuEQAndFullscreen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Series")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ep1 := filepath.Join(dir, "ep01.mp4")
	ep2 := filepath.Join(dir, "ep02.mp4")
	writeVideoFixture(t, ep1)
	writeVideoFixture(t, ep2)
	srt := filepath.Join(dir, "ep01.srt")
	_ = os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:01,500\nSub test\n"), 0o644)

	a := testAppInstance(t)
	if err := a.OpenPath(ep1); err != nil {
		t.Fatalf("OpenPath video: %v", err)
	}
	// Wait until mpv loads metadata & frame.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if a.video != nil && a.video.State().Ready {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	tt := ui.NewTester(a.view, 1220, 780)
	a.video.Pause()
	tt.Frame()

	// Contextual right panel should show Playlist (List), Tracks, Video, Marks, Notes.
	for _, tabName := range []string{"List", "Tracks", "Video", "Marks", "Notes"} {
		if !tt.HasText(tabName) {
			t.Fatalf("expected video right tab %q; texts=%q", tabName, tt.Texts())
		}
	}
	if !tt.HasText("ep01.mp4") || !tt.HasText("ep02.mp4") {
		t.Fatalf("expected sibling playlist items; texts=%q", tt.Texts())
	}

	// Switch to Video & EQ tab via transport button, pick 16:9, then open Tracks tab.
	if err := tt.Click("Video & Equalizer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("ASPECT & FRAMING") || !tt.HasText("PICTURE EQUALIZER") {
		t.Fatalf("expected Video/EQ controls; texts=%q", tt.Texts())
	}
	if err := tt.Click("16:9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.video.State().Aspect != "16:9" {
		t.Fatalf("expected Aspect=16:9, got %q", a.video.State().Aspect)
	}
	if err := tt.Click("Tracks"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("AUDIO TRACK") || !tt.HasText("SUBTITLES") {
		t.Fatalf("expected Tracks controls; texts=%q", tt.Texts())
	}

	// Right-click video stage -> opens video tool context menu.
	tt.RightClickAt(560, 320)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !a.vidMenuOpen || !tt.HasText("Frame Step Forward") || !tt.HasText("Take Snapshot") {
		t.Fatalf("expected video right-click menu; open=%v texts=%q", a.vidMenuOpen, tt.Texts())
	}
	saveShot(t, tt, "26_video_context_menu")

	// Escape closes video context menu.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.vidMenuOpen {
		t.Fatal("expected Escape to close video context menu")
	}

	// Press 'f' (ui.KeyF) for Fullscreen Theater mode, test auto-hide + manual hide, then Escape to exit.
	tt.Key(0, ui.KeyF)
	tt.Frame()
	if !a.vidFullscreen || a.vidControlsHidden {
		t.Fatalf("expected fullscreen with controls initially visible (fs=%v hidden=%v)", a.vidFullscreen, a.vidControlsHidden)
	}
	// Simulate 3s idle -> controls should auto-hide in Fullscreen Theater mode.
	a.vidLastMouseAt = time.Now().Add(-3 * time.Second)
	tt.Frame()
	if !a.vidControlsHidden {
		t.Fatal("expected fullscreen controls to auto-hide after idle")
	}
	saveShot(t, tt, "27_video_fullscreen")
	// Moving pointer brings controls back.
	tt.Move(600, 740)
	tt.Frame()
	if a.vidControlsHidden {
		t.Fatal("expected mouse move to reveal fullscreen controls")
	}
	// Clicking manual Hide Controls hides them immediately.
	if err := tt.Click("Hide Controls"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.vidControlsHidden || !a.vidManualHide {
		t.Fatal("expected manual Hide Controls button to hide transport bar")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.vidFullscreen {
		t.Fatal("expected Escape to exit fullscreen theater mode")
	}

	// Verify real ui.Key* shortcuts: Rotate (R), Speed (]), Mute (M), Frame Step/Back (Period/Comma).
	tt.Key(0, ui.KeyR)
	tt.Frame()
	if a.video.State().Rotate != 90 {
		t.Fatalf("expected ui.KeyR to rotate 90°, got %d", a.video.State().Rotate)
	}
	// Reset Aspect back to Auto so rotated 9:16 image displays with natural rotated proportions.
	a.video.SetAspect("")
	tt.Key(0, ui.KeyBracketRight)
	tt.Frame()
	if a.video.State().Speed != 1.25 {
		t.Fatalf("expected ui.KeyBracketRight to set speed 1.25, got %v", a.video.State().Speed)
	}
	tt.Key(0, ui.KeyM)
	tt.Frame()
	if !a.video.State().Muted {
		t.Fatal("expected ui.KeyM to mute")
	}
	tt.Key(0, ui.KeyPeriod)
	tt.Key(0, ui.KeyComma)
	tt.Frame()

	// Dark Monochrome & Mobile reflow.
	tt.SetDark(true)
	a.setAppearance("dark")
	a.setWash("mono")
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "28_video_monochrome")

	tt.SetSize(420, 780)
	tt.Frame()
	saveShot(t, tt, "29_video_mobile")
}
