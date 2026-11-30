package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"

	"wannawave/internal/model"
)

func TestStoreHappyPaths(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "nested", "wannawave.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	samplePDF := filepath.Join(dir, "book.pdf")
	if err := os.WriteFile(samplePDF, []byte("%PDF-1.7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sampleMD := filepath.Join(dir, "readme.md")
	if err := os.WriteFile(sampleMD, []byte("# Title\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := st.UpsertRecent(model.RecentItem{
		Path:       samplePDF,
		Title:      "Book One",
		MediaType:  model.MediaPDF,
		Page:       3,
		TotalPages: 25,
		LastOpened: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertRecent(model.RecentItem{
		Path:       sampleMD,
		Title:      "Readme",
		MediaType:  model.MediaMarkdown,
		Position:   0.45,
		LastOpened: 200,
	}); err != nil {
		t.Fatal(err)
	}

	all, err := st.ListRecents("", "", 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("ListRecents = (%d, %v), want 2", len(all), err)
	}
	if all[0].Path != sampleMD || all[0].Missing {
		t.Fatalf("first recent = %+v", all[0])
	}

	filtered, err := st.ListRecents(model.MediaPDF, "book", 10)
	if err != nil || len(filtered) != 1 || filtered[0].Page != 3 {
		t.Fatalf("filtered = %+v, err=%v", filtered, err)
	}

	if err := st.UpdateProgress(samplePDF, 0, 0, 12, 25, 0); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.GetRecent(samplePDF)
	if err != nil || !ok || got.Page != 12 {
		t.Fatalf("GetRecent = (%+v, %v, %v)", got, ok, err)
	}

	// Bookmarks
	bmID, err := st.AddBookmark(model.Bookmark{
		FilePath:  samplePDF,
		MediaType: model.MediaPDF,
		Title:     "Page 13",
		Page:      12,
	})
	if err != nil || bmID <= 0 {
		t.Fatalf("AddBookmark = (%d, %v)", bmID, err)
	}
	bms, err := st.ListBookmarks(samplePDF)
	if err != nil || len(bms) != 1 || bms[0].Title != "Page 13" {
		t.Fatalf("ListBookmarks = %+v, %v", bms, err)
	}

	// Highlights with rects + note update
	hlID, err := st.AddHighlight(model.Highlight{
		FilePath:  samplePDF,
		MediaType: model.MediaPDF,
		Page:      12,
		CharStart: 10,
		CharLen:   15,
		Quote:     "important quote",
		Color:     "yellow",
		Rects:     []model.HighlightRect{{X: 0.1, Y: 0.2, W: 0.5, H: 0.04}},
	})
	if err != nil || hlID <= 0 {
		t.Fatalf("AddHighlight = (%d, %v)", hlID, err)
	}
	if err := st.UpdateHighlightNote(hlID, "mint", "remember this"); err != nil {
		t.Fatal(err)
	}
	hls, err := st.ListHighlights(samplePDF)
	if err != nil || len(hls) != 1 || hls[0].Color != "mint" || hls[0].Note != "remember this" || len(hls[0].Rects) != 1 {
		t.Fatalf("ListHighlights = %+v, %v", hls, err)
	}

	// Notes
	noteID, err := st.SaveNote(model.Note{
		FilePath: samplePDF,
		Title:    "Summary",
		Body:     "Key insight on page 13",
		Page:     12,
	})
	if err != nil || noteID <= 0 {
		t.Fatalf("SaveNote = (%d, %v)", noteID, err)
	}
	if _, err := st.SaveNote(model.Note{ID: noteID, FilePath: samplePDF, Title: "Summary", Body: "Updated insight", Page: 12}); err != nil {
		t.Fatal(err)
	}
	notes, err := st.ListNotes(samplePDF)
	if err != nil || len(notes) != 1 || notes[0].Body != "Updated insight" {
		t.Fatalf("ListNotes = %+v, %v", notes, err)
	}

	// Queue
	q := []model.QueueItem{{Path: "/a.mp3", Title: "Song A", Duration: 123.5}}
	if err := st.SaveQueue(q); err != nil {
		t.Fatal(err)
	}
	gotQ, err := st.LoadQueue()
	if err != nil || len(gotQ) != 1 || gotQ[0].Title != "Song A" {
		t.Fatalf("LoadQueue = %+v, %v", gotQ, err)
	}

	// Settings
	cfg := model.DefaultSettings()
	cfg.Wash = "aurora"
	cfg.ReaderFontSize = 18
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	gotCfg, err := st.LoadSettings()
	if err != nil || gotCfg.Wash != "aurora" || gotCfg.ReaderFontSize != 18 {
		t.Fatalf("LoadSettings = %+v, %v", gotCfg, err)
	}
}

func TestStoreSadPathsAndConcurrency(t *testing.T) {
	if _, err := Open("   "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty db path err = %v, want ErrInvalidInput", err)
	}

	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}

	// Missing file on disk should flag Missing = true
	if err := st.UpsertRecent(model.RecentItem{Path: "/nonexistent/deleted.mp4", MediaType: model.MediaVideo}); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListRecents("", "", 10)
	if err != nil || len(items) != 1 || !items[0].Missing {
		t.Fatalf("missing recent = %+v, err=%v", items, err)
	}

	// Empty inputs rejected cleanly
	if err := st.UpsertRecent(model.RecentItem{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty recent err = %v", err)
	}
	if _, err := st.AddBookmark(model.Bookmark{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty bookmark err = %v", err)
	}
	if _, err := st.AddHighlight(model.Highlight{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty highlight err = %v", err)
	}
	if _, err := st.SaveNote(model.Note{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty note err = %v", err)
	}

	// Deleting or updating unknown IDs returns ErrNotFound
	if err := st.DeleteBookmark(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing bookmark = %v", err)
	}
	if err := st.UpdateHighlightNote(9999, "rose", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing highlight = %v", err)
	}
	if err := st.DeleteHighlight(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing highlight = %v", err)
	}
	if err := st.DeleteNote(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing note = %v", err)
	}

	// Corrupt settings JSON falls back to defaults safely
	if _, err := st.db.Execute(t.Context(), `INSERT OR REPLACE INTO kv(key, value) VALUES('settings', '{bad json')`); err != nil {
		t.Fatal(err)
	}
	cfg, err := st.LoadSettings()
	if err != nil || cfg.Wash != model.DefaultSettings().Wash {
		t.Fatalf("corrupt settings fallback = %+v, err=%v", cfg, err)
	}

	// Concurrent writes under -race
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = st.UpdateProgress("/nonexistent/deleted.mp4", float64(i), 100, i, 20, 0)
		}(i)
	}
	wg.Wait()

	// Pinned folders round-trip
	pins := []string{"/tmp/docs", "/tmp/music"}
	if err := st.SavePinnedFolders(pins); err != nil {
		t.Fatal(err)
	}
	gotPins, err := st.LoadPinnedFolders()
	if err != nil || len(gotPins) != 2 || gotPins[0] != "/tmp/docs" {
		t.Fatalf("pinned folders = %+v, err=%v", gotPins, err)
	}

	// Closed store returns ErrClosed
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ListRecents("", "", 10); !errors.Is(err, sqlite.ErrClosed) {
		t.Fatalf("closed store query err = %v, want sqlite.ErrClosed", err)
	}
}
