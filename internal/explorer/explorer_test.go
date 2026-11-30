package explorer

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestListDirSortingSearchAndBreadcrumbs(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "Alpha")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secret"), []byte("hidden"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("# Hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "big.bin"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(sub, "deep_track.mp3")
	if err := os.WriteFile(nested, []byte("mp3"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Hidden files excluded when showHidden=false; folders sort first.
	ents, err := ListDir(root, false, SortName, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 3 || !ents[0].IsDir || ents[0].Name != "Alpha" {
		t.Fatalf("unexpected listing: %+v", ents)
	}

	// Hidden files shown when showHidden=true.
	entsHid, err := ListDir(root, true, SortSize, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(entsHid) != 4 || !entsHid[0].IsDir || entsHid[1].Name != "big.bin" {
		t.Fatalf("unexpected size-desc listing: %+v", entsHid)
	}

	// Search finds nested items case-insensitively and honors context cancellation.
	found, err := SearchDir(t.Context(), root, "DEEP_TRACK", false, 50)
	if err != nil || len(found) != 1 || found[0].Name != "deep_track.mp3" {
		t.Fatalf("search = %+v, err=%v", found, err)
	}
	cctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SearchDir(cctx, root, "a", false, 50); err == nil {
		t.Fatal("expected context canceled error")
	}

	// Breadcrumbs and parent traversal.
	crumbs := Breadcrumbs(sub)
	if len(crumbs) < 2 || crumbs[len(crumbs)-1].Path != sub {
		t.Fatalf("breadcrumbs = %+v", crumbs)
	}
	parent, ok := ParentDir(sub)
	if !ok || parent != root {
		t.Fatalf("parent = %s, ok=%v", parent, ok)
	}
	if _, ok := ParentDir("/"); ok {
		t.Fatal("root should have no parent")
	}

	// QuickPlaces & Drives return without error.
	if len(ListDrives()) == 0 {
		t.Fatal("expected at least root drive")
	}
	if qp := QuickPlaces([]string{sub}); len(qp) == 0 || qp[len(qp)-1].Kind != "pin" {
		t.Fatalf("quickplaces = %+v", qp)
	}

	// Sad path: missing dir returns error.
	if _, err := ListDir(filepath.Join(root, "missing"), false, SortName, true); err == nil {
		t.Fatal("expected error for missing directory")
	}
}

func TestOpsCopyMoveConflictsUndoRedo(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	// Validate illegal names and create operations.
	for _, bad := range []string{"", "   ", ".", "..", "a/b", `a\b`} {
		if err := ValidateName(bad); err == nil {
			t.Fatalf("expected error for invalid name %q", bad)
		}
	}
	f1, err := CreateFile(srcDir, "report.txt")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(f1, []byte("v1"), 0o644)
	if _, err := CreateFile(srcDir, "report.txt"); err == nil {
		t.Fatal("expected duplicate CreateFile error")
	}

	folderA, err := CreateFolder(srcDir, "Docs")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(folderA, "inner.md"), []byte("# Inner"), 0o644)

	// Same-directory copy creates "report - Copy.txt".
	resSame, err := CopyOrMove(t.Context(), []string{f1}, srcDir, false, nil, nil)
	if err != nil || len(resSame.Created) != 1 || filepath.Base(resSame.Created[0]) != "report - Copy.txt" {
		t.Fatalf("same-dir copy = %+v, err=%v", resSame, err)
	}

	// Copy to dstDir, then test Replace / Skip / KeepBoth conflicts.
	if _, err := CopyOrMove(t.Context(), []string{f1, folderA}, dstDir, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(f1, []byte("v2"), 0o644)

	// KeepBoth -> "report (2).txt"
	resKeep, err := CopyOrMove(t.Context(), []string{f1}, dstDir, false, func(ConflictPrompt) ConflictReply {
		return ConflictReply{Choice: ConflictKeepBoth}
	}, nil)
	if err != nil || filepath.Base(resKeep.Created[0]) != "report (2).txt" {
		t.Fatalf("keepboth = %+v, err=%v", resKeep, err)
	}

	// Replace -> overwrites dst/report.txt with v2
	if _, err := CopyOrMove(t.Context(), []string{f1}, dstDir, false, func(ConflictPrompt) ConflictReply {
		return ConflictReply{Choice: ConflictReplace}
	}, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dstDir, "report.txt"))
	if string(b) != "v2" {
		t.Fatalf("replace content = %q", b)
	}

	// Skip -> Skipped == 1
	resSkip, err := CopyOrMove(t.Context(), []string{f1}, dstDir, false, func(ConflictPrompt) ConflictReply {
		return ConflictReply{Choice: ConflictSkip}
	}, nil)
	if err != nil || resSkip.Skipped != 1 {
		t.Fatalf("skip = %+v, err=%v", resSkip, err)
	}

	// Cancel conflict aborts operation
	if _, err := CopyOrMove(t.Context(), []string{f1}, dstDir, false, func(ConflictPrompt) ConflictReply {
		return ConflictReply{Cancel: true}
	}, nil); err == nil {
		t.Fatal("expected cancel error")
	}

	// Self/descendant protection
	if _, err := CopyOrMove(t.Context(), []string{srcDir}, srcDir, true, nil, nil); err == nil {
		t.Fatal("expected error copying folder into itself")
	}
	if _, err := CopyOrMove(t.Context(), []string{srcDir}, folderA, false, nil, nil); err == nil {
		t.Fatal("expected error copying folder into subfolder")
	}

	// Rename + Trash + Undo + Redo
	um := NewUndoManager(20)
	renamed, err := Rename(resKeep.Created[0], "final.txt")
	if err != nil {
		t.Fatal(err)
	}
	um.Push("Rename", UndoAction{Kind: UndoRename, Src: resKeep.Created[0], Dst: renamed})
	if _, err := um.Undo(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(resKeep.Created[0]); err != nil {
		t.Fatalf("undo rename missing original: %v", err)
	}
	if _, err := um.Redo(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Fatalf("redo rename missing renamed: %v", err)
	}

	trashDir := filepath.Join(root, "trash")
	_ = os.MkdirAll(trashDir, 0o755)
	trashFn := func(p string) (string, error) {
		dst := filepath.Join(trashDir, filepath.Base(p))
		return dst, os.Rename(p, dst)
	}
	tUndos, err := TrashItems([]string{renamed}, trashFn)
	if err != nil {
		t.Fatal(err)
	}
	um.Push("Delete", tUndos...)
	if _, err := os.Stat(renamed); err == nil {
		t.Fatal("trashed item still in dst")
	}
	if _, err := um.Undo(trashFn); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Fatal("undo trash did not restore item")
	}
	if _, err := um.Redo(trashFn); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(renamed); err == nil {
		t.Fatal("redo trash did not delete item again")
	}

	// Permanent delete
	copyResPath := resSame.Created[0]
	if err := PermanentDelete([]string{copyResPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copyResPath); err == nil {
		t.Fatal("permanently deleted file still exists")
	}
}

func TestZIPAndZipSlipAndProperties(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	_ = os.MkdirAll(filepath.Join(work, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(work, "a.txt"), []byte("hello"), 0o644)
	_ = os.WriteFile(filepath.Join(work, "sub", "b.txt"), []byte("world!"), 0o644)

	zipPath := filepath.Join(root, "bundle.zip")
	if err := CompressZIP(t.Context(), []string{work}, zipPath, nil); err != nil {
		t.Fatal(err)
	}

	extractDir := filepath.Join(root, "out")
	if err := ExtractZIP(t.Context(), zipPath, extractDir, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(extractDir, "work", "sub", "b.txt"))
	if err != nil || string(got) != "world!" {
		t.Fatalf("extracted = %q, err=%v", got, err)
	}

	// ComputeProperties recursively counts files/folders and bytes.
	prop, err := ComputeProperties(t.Context(), []string{work})
	if err != nil || prop.Files != 2 || prop.Folders != 1 || prop.Size != 11 {
		t.Fatalf("properties = %+v, err=%v", prop, err)
	}

	// Sad path 1: Zip-Slip traversal entry rejected cleanly.
	evilZip := filepath.Join(root, "evil.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../../escaped.txt")
	_, _ = w.Write([]byte("pwn"))
	_ = zw.Close()
	_ = os.WriteFile(evilZip, buf.Bytes(), 0o644)
	if err := ExtractZIP(t.Context(), evilZip, extractDir, nil); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("expected zip-slip rejection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "escaped.txt")); err == nil {
		t.Fatal("zip-slip wrote outside target dir")
	}

	// Sad path 2: corrupt archive rejected cleanly.
	badZip := filepath.Join(root, "corrupt.zip")
	_ = os.WriteFile(badZip, []byte("not a zip"), 0o644)
	if err := ExtractZIP(t.Context(), badZip, extractDir, nil); err == nil {
		t.Fatal("expected error for corrupt zip")
	}
}

func TestThumbCache(t *testing.T) {
	root := t.TempDir()
	imgPath := filepath.Join(root, "pic.png")
	im := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			im.Set(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	f, _ := os.Create(imgPath)
	_ = png.Encode(f, im)
	_ = f.Close()

	var ready atomic.Bool
	tc := NewThumbCache(func() { ready.Store(true) })
	_ = tc.Get(imgPath, 64)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := tc.Get(imgPath, 64); got != nil {
			if got.Bounds().Dx() != 64 || got.Bounds().Dy() != 32 {
				t.Fatalf("unexpected scaled bounds: %v", got.Bounds())
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("thumbnail cache did not resolve in time")
}
