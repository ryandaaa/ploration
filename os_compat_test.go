package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"ploration/internal/explorer"
	"ploration/internal/model"
	"ploration/internal/store"
)

func TestOSCompatExplorerDrivesAndParentBoundary(t *testing.T) {
	drives := explorer.ListDrives()
	if len(drives) == 0 {
		t.Fatalf("expected at least 1 drive/root on %s", runtime.GOOS)
	}
	for _, d := range drives {
		if d.Path == "" || d.Label == "" {
			t.Fatalf("invalid drive entry on %s: %+v", runtime.GOOS, d)
		}
	}

	tmp := t.TempDir()
	sub := filepath.Join(tmp, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	parent, ok := explorer.ParentDir(sub)
	if !ok || filepath.Clean(parent) != filepath.Clean(tmp) {
		t.Fatalf("ParentDir(%q) = (%q, %v), want %q", sub, parent, ok, tmp)
	}

	if runtime.GOOS != "windows" {
		if _, ok := explorer.ParentDir(string(filepath.Separator)); ok {
			t.Fatalf("Unix root should have no parent")
		}
	}
}

func TestOSCompatArchiveAndUnicodeRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	unicodeName := filepath.Join(srcDir, "sub", "catatan-harian-日本語.md")
	content := []byte("# Unicode Check\nCross-OS archive round-trip.\n")
	if err := os.WriteFile(unicodeName, content, 0o644); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(tmp, "bundle.zip")
	if err := explorer.CompressZIP(context.Background(), []string{srcDir}, zipPath, nil); err != nil {
		t.Fatalf("CompressZIP: %v", err)
	}

	outDir := filepath.Join(tmp, "extracted")
	if err := explorer.ExtractZIP(context.Background(), zipPath, outDir, nil); err != nil {
		t.Fatalf("ExtractZIP: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "src", "sub", "catatan-harian-日本語.md"))
	if err != nil {
		t.Fatalf("ReadFile extracted: %v", err)
	}
	if string(got) != string(content) {
		t.Fatalf("extracted content mismatch: %q", string(got))
	}
}

func TestOSCompatZipSlipRejected(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "traversal.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../escaped_evil.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("pwned"))
	_ = zw.Close()
	_ = f.Close()

	outDir := filepath.Join(tmp, "safe_out")
	err = explorer.ExtractZIP(context.Background(), zipPath, outDir, nil)
	if err == nil {
		t.Fatal("expected ZipSlip traversal error, got nil")
	}
	if _, statErr := os.Stat(filepath.Join(tmp, "escaped_evil.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("zip traversal wrote file outside destination")
	}
}

func TestOSCompatStoreAnnotationsAndConcurrencyRace(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "race.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	_, err = st.AddBookmark(model.Bookmark{
		FilePath:  "/tmp/book.pdf",
		MediaType: model.MediaPDF,
		Title:     "Intro",
		Page:      2,
	})
	if err != nil {
		t.Fatalf("AddBookmark: %v", err)
	}
	_, err = st.SaveNote(model.Note{
		FilePath: "/tmp/book.pdf",
		Title:    "Key Takeaway",
		Body:     "Keep modules small.",
		Page:     2,
	})
	if err != nil {
		t.Fatalf("SaveNote: %v", err)
	}

	bms, err := st.ListRecentBookmarks(5)
	if err != nil || len(bms) != 1 || bms[0].Title != "Intro" {
		t.Fatalf("ListRecentBookmarks = (%+v, %v)", bms, err)
	}
	notes, err := st.ListRecentNotes(5)
	if err != nil || len(notes) != 1 || notes[0].Title != "Key Takeaway" {
		t.Fatalf("ListRecentNotes = (%+v, %v)", notes, err)
	}

	if cfg := model.DefaultSettings(); cfg.VideoVolume != 1.0 {
		t.Fatalf("DefaultSettings().VideoVolume = %.2f, want 1.0", cfg.VideoVolume)
	}

	// Verify VideoVolume persistence across 0.0, 1.5, and out-of-range clamp
	for _, tc := range []struct {
		save, want float64
	}{
		{1.5, 1.5},
		{0.0, 0.0},
		{2.2, 1.5},
		{-0.5, 0.0},
	} {
		cfg := model.DefaultSettings()
		cfg.VideoVolume = tc.save
		if err := st.SaveSettings(cfg); err != nil {
			t.Fatalf("SaveSettings: %v", err)
		}
		got, err := st.LoadSettings()
		if err != nil {
			t.Fatalf("LoadSettings: %v", err)
		}
		if got.VideoVolume != tc.want {
			t.Fatalf("save %.2f -> got %.2f, want %.2f", tc.save, got.VideoVolume, tc.want)
		}
	}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			cfg := model.DefaultSettings()
			cfg.SuiteMode = model.AllSuiteModes()[id%len(model.AllSuiteModes())]
			_ = st.SaveSettings(cfg)
			_ = st.UpsertRecent(model.RecentItem{
				Path:      filepath.Join(os.TempDir(), "item", string(rune('a'+id))+".md"),
				Title:     "Item",
				MediaType: model.MediaMarkdown,
			})
			_, _ = st.ListRecents("", "", 20)
			_, _ = st.ListRecentBookmarks(5)
			_, _ = st.ListRecentNotes(5)
			_, _ = st.LoadSettings()
		}(i)
	}
	wg.Wait()
}

func TestOSCompatTextAndMPEGTSExtensionSniffing(t *testing.T) {
	dir := t.TempDir()

	// 1. TypeScript .ts file -> MediaText
	tsCode := filepath.Join(dir, "handler.ts")
	if err := os.WriteFile(tsCode, []byte("export interface Config {\n  port: number;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mt, err := model.DetectMediaType(tsCode)
	if err != nil || mt != model.MediaText {
		t.Fatalf("TypeScript .ts DetectMediaType = (%v, %v), want (%v, nil)", mt, err, model.MediaText)
	}

	// 2. Binary MPEG-TS .ts file (3 x 188-byte packets starting with 0x47 sync) -> MediaVideo
	mpegTS := filepath.Join(dir, "broadcast.ts")
	pkt := make([]byte, 188*3)
	pkt[0] = 0x47
	pkt[188] = 0x47
	pkt[376] = 0x47
	if err := os.WriteFile(mpegTS, pkt, 0o644); err != nil {
		t.Fatal(err)
	}
	mt, err = model.DetectMediaType(mpegTS)
	if err != nil || mt != model.MediaVideo {
		t.Fatalf("MPEG-TS .ts DetectMediaType = (%v, %v), want (%v, nil)", mt, err, model.MediaVideo)
	}

	// 3. Binary ELF/NUL disguised as .txt must be rejected cleanly
	fakeTxt := filepath.Join(dir, "binary.txt")
	if err := os.WriteFile(fakeTxt, []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := model.DetectMediaType(fakeTxt); err == nil {
		t.Fatalf("expected binary .txt error, got (%v, nil)", mt)
	}
}

func TestOSCompatTarGzTraversalAndSelectiveExtract(t *testing.T) {
	tmp := t.TempDir()

	// Malicious .tar.gz with path traversal
	evilTgz := filepath.Join(tmp, "evil.tar.gz")
	f, err := os.Create(evilTgz)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "../../pwned.txt", Mode: 0o644, Size: 4, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("evil"))
	_ = tw.Close()
	_ = gw.Close()
	_ = f.Close()

	outEvil := filepath.Join(tmp, "out_evil")
	if err := explorer.ExtractArchive(context.Background(), evilTgz, nil, outEvil, nil); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("expected TarSlip error containing 'escapes', got %v", err)
	}

	// Safe .tar.gz selective extraction
	goodTgz := filepath.Join(tmp, "good.tgz")
	f2, err := os.Create(goodTgz)
	if err != nil {
		t.Fatal(err)
	}
	gw2 := gzip.NewWriter(f2)
	tw2 := tar.NewWriter(gw2)
	addTar := func(name, body string) {
		_ = tw2.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw2.Write([]byte(body))
	}
	addTar("src/app.go", "package main\nfunc main() {}\n")
	addTar("README.txt", "hello archive")
	_ = tw2.Close()
	_ = gw2.Close()
	_ = f2.Close()

	selOut := filepath.Join(tmp, "out_sel")
	if err := explorer.ExtractArchive(context.Background(), goodTgz, []string{"src/app.go"}, selOut, nil); err != nil {
		t.Fatalf("selective ExtractArchive tgz: %v", err)
	}
	if _, err := os.Stat(filepath.Join(selOut, "app.go")); err != nil {
		t.Fatalf("expected selective extracted app.go: %v", err)
	}
	if _, err := os.Stat(filepath.Join(selOut, "README.txt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected non-selected README.txt extracted")
	}
}
