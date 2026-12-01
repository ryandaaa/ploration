package explorer

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func createTestArchiveFixtures(t *testing.T) (zipPath, tgzPath string) {
	t.Helper()
	dir := t.TempDir()
	zipPath = filepath.Join(dir, "bundle.zip")
	tgzPath = filepath.Join(dir, "bundle.tar.gz")

	files := map[string]string{
		"README.txt":        "Hello archive root",
		"src/main.go":       "package main\nfunc main() {}\n",
		"src/util/str.py":   "def trim(s): return s.strip()\n",
		".hidden_env":       "SECRET=1",
	}

	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	_ = zf.Close()

	tf, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(tf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(body)), Mode: 0o644})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = tf.Close()
	return zipPath, tgzPath
}

func TestVirtualArchiveBrowseSearchMaterializeAndExtract(t *testing.T) {
	zipPath, tgzPath := createTestArchiveFixtures(t)

	for _, arc := range []string{zipPath, tgzPath} {
		rootVirt := JoinArchivePath(arc, "")
		ents, err := ListDir(rootVirt, false, SortName, true)
		if err != nil {
			t.Fatalf("ListDir(%s): %v", rootVirt, err)
		}
		if len(ents) != 2 || !ents[0].IsDir || ents[0].Name != "src" || ents[1].Name != "README.txt" {
			t.Fatalf("unexpected root entries for %s: %+v", arc, ents)
		}

		// With showHidden=true, .hidden_env must appear
		entsHidden, err := ListDir(rootVirt, true, SortName, true)
		if err != nil || len(entsHidden) != 3 {
			t.Fatalf("expected 3 entries with hidden=true, got %+v (err=%v)", entsHidden, err)
		}

		// Navigate into synthetic subdirectory src/util
		utilVirt := JoinArchivePath(arc, "src/util")
		utilEnts, err := ListDir(utilVirt, false, SortName, true)
		if err != nil || len(utilEnts) != 1 || utilEnts[0].Name != "str.py" {
			t.Fatalf("ListDir(%s) = %+v, err=%v", utilVirt, utilEnts, err)
		}

		// ParentDir & Breadcrumbs check
		parent1, ok := ParentDir(utilVirt)
		if !ok || parent1 != JoinArchivePath(arc, "src") {
			t.Fatalf("ParentDir(%s) = (%q, %v)", utilVirt, parent1, ok)
		}
		parentRoot, ok := ParentDir(rootVirt)
		if !ok || filepath.Clean(parentRoot) != filepath.Clean(filepath.Dir(arc)) {
			t.Fatalf("ParentDir(%s) = (%q, %v), want host dir", rootVirt, parentRoot, ok)
		}
		crumbs := Breadcrumbs(utilVirt)
		if len(crumbs) < 3 || crumbs[len(crumbs)-1].Label != "util" || crumbs[len(crumbs)-2].Label != "src" {
			t.Fatalf("unexpected archive breadcrumbs: %+v", crumbs)
		}

		// Search inside archive
		hits, err := SearchDir(context.Background(), rootVirt, "main.go", false, 50)
		if err != nil || len(hits) != 1 || hits[0].Name != "main.go" {
			t.Fatalf("SearchDir inside %s = (%+v, %v)", arc, hits, err)
		}

		// Read & Materialize single file from archive
		raw, err := ReadArchiveEntry(JoinArchivePath(arc, "src/main.go"), 1024)
		if err != nil || !strings.Contains(string(raw), "package main") {
			t.Fatalf("ReadArchiveEntry = (%q, %v)", string(raw), err)
		}
		mat, err := MaterializeArchiveEntry(JoinArchivePath(arc, "README.txt"), t.TempDir())
		if err != nil {
			t.Fatalf("MaterializeArchiveEntry: %v", err)
		}
		if b, err := os.ReadFile(mat); err != nil || string(b) != "Hello archive root" {
			t.Fatalf("materialized content = (%q, %v)", string(b), err)
		}

		// Selective ExtractArchive (folder subtree src -> extracts main.go & util/str.py, skips README.txt)
		selOut := filepath.Join(t.TempDir(), "sel")
		if err := ExtractArchive(context.Background(), arc, []string{JoinArchivePath(arc, "src")}, selOut, nil); err != nil {
			t.Fatalf("ExtractArchive selective: %v", err)
		}
		if _, err := os.Stat(filepath.Join(selOut, "src", "util", "str.py")); err != nil {
			t.Fatalf("expected selective subtree file extracted: %v", err)
		}
		if _, err := os.Stat(filepath.Join(selOut, "README.txt")); !os.IsNotExist(err) {
			t.Fatalf("unselected README.txt should not be extracted")
		}
	}
}

func TestArchiveTarSlipRejectedAndSanitized(t *testing.T) {
	dir := t.TempDir()
	badTar := filepath.Join(dir, "evil.tar.gz")
	f, _ := os.Create(badTar)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	payload := []byte("bad")
	_ = tw.WriteHeader(&tar.Header{Name: "../../escape.txt", Size: int64(len(payload)), Mode: 0o644})
	_, _ = tw.Write(payload)
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	ents, err := ListArchiveDir(JoinArchivePath(badTar, ""), true, SortName, true)
	if err != nil {
		t.Fatalf("ListArchiveDir: %v", err)
	}
	if len(ents) != 0 {
		t.Fatalf("unsafe traversal entry should be filtered from listing: %+v", ents)
	}
	out := filepath.Join(dir, "out")
	_ = ExtractArchive(context.Background(), badTar, nil, out, nil)
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("TarSlip escaped destination")
	}
}

func TestPasswordProtectedZIPBrowseReadAndExtract(t *testing.T) {
	sevenZ, err := exec.LookPath("7z")
	if err != nil {
		t.Skip("7z not available in PATH to build encrypted zip fixtures")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "secret.go")
	wantBody := "package secret\n\nconst Key = \"ploration-pass-123\"\n"
	if err := os.WriteFile(srcFile, []byte(wantBody), 0o644); err != nil {
		t.Fatal(err)
	}

	const pass = "s3cr3t!Pass"
	for _, tc := range []struct {
		name string
		flag string
	}{
		{"zipcrypto", "-mem=ZipCrypto"},
		{"aes256", "-mem=AES256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			arc := filepath.Join(dir, tc.name+".zip")
			cmd := exec.Command(sevenZ, "a", "-tzip", tc.flag, "-p"+pass, arc, srcFile)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("7z create %s failed: %v\n%s", tc.name, err, out)
			}

			needs, err := ArchiveNeedsPassword(arc)
			if err != nil || !needs {
				t.Fatalf("ArchiveNeedsPassword = (%v, %v), want (true, nil)", needs, err)
			}

			// Listing central directory should work even before entering password, and flag Encrypted=true
			ents, err := ListArchiveDir(JoinArchivePath(arc, ""), false, SortName, true)
			if err != nil || len(ents) != 1 || !ents[0].Encrypted {
				t.Fatalf("ListArchiveDir encrypted = (%+v, %v)", ents, err)
			}

			// Reading without password returns ErrArchivePasswordRequired
			virt := JoinArchivePath(arc, "secret.go")
			if _, err := ReadArchiveEntryWithPassword(virt, 4096, ""); !errors.Is(err, ErrArchivePasswordRequired) {
				t.Fatalf("empty password read = %v, want ErrArchivePasswordRequired", err)
			}

			// Wrong password fails cleanly with ErrWrongArchivePassword
			if err := VerifyArchivePassword(arc, "wrong-password"); !errors.Is(err, ErrWrongArchivePassword) {
				t.Fatalf("wrong password verify = %v, want ErrWrongArchivePassword", err)
			}
			if _, err := ReadArchiveEntryWithPassword(virt, 4096, "wrong-password"); !errors.Is(err, ErrWrongArchivePassword) {
				t.Fatalf("wrong password read = %v, want ErrWrongArchivePassword", err)
			}

			// Correct password succeeds for Read, Materialize, and ExtractArchiveWithPassword
			if err := VerifyArchivePassword(arc, pass); err != nil {
				t.Fatalf("correct password verify: %v", err)
			}
			got, err := ReadArchiveEntryWithPassword(virt, 4096, pass)
			if err != nil || string(got) != wantBody {
				t.Fatalf("ReadArchiveEntryWithPassword = (%q, %v)", string(got), err)
			}
			mat, err := MaterializeArchiveEntryWithPassword(virt, filepath.Join(dir, "cache-"+tc.name), pass)
			if err != nil {
				t.Fatalf("MaterializeArchiveEntryWithPassword: %v", err)
			}
			matBytes, err := os.ReadFile(mat)
			if err != nil || string(matBytes) != wantBody {
				t.Fatalf("materialized bytes mismatch: (%q, %v)", string(matBytes), err)
			}
			outDir := filepath.Join(dir, "ext-"+tc.name)
			if err := ExtractArchiveWithPassword(context.Background(), arc, nil, outDir, pass, nil); err != nil {
				t.Fatalf("ExtractArchiveWithPassword: %v", err)
			}
			extBytes, err := os.ReadFile(filepath.Join(outDir, "secret.go"))
			if err != nil || string(extBytes) != wantBody {
				t.Fatalf("extracted bytes mismatch: (%q, %v)", string(extBytes), err)
			}
		})
	}
}
