package worddoc

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeMinimalDOCX(t *testing.T, path, text string) {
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
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`)
	add("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`)
	add("word/document.xml", `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>`+text+`</w:t></w:r></w:p>
  </w:body>
</w:document>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFindBinaryMissingOverride(t *testing.T) {
	_, err := FindBinary(filepath.Join(t.TempDir(), "nonexistent-wordcraft-cli"))
	if !errors.Is(err, ErrCLIMissing) {
		t.Fatalf("expected ErrCLIMissing, got %v", err)
	}
	if DefaultCacheDir() == "" {
		t.Fatal("DefaultCacheDir() returned empty string")
	}
}

func TestCacheKeyChangesOnModifyAndMarkup(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "sample.docx")
	writeMinimalDOCX(t, doc, "First version")

	k1, err := CacheKey(doc, false)
	if err != nil {
		t.Fatal(err)
	}
	kMarkup, err := CacheKey(doc, true)
	if err != nil {
		t.Fatal(err)
	}
	if k1 == kMarkup {
		t.Fatal("markup flag should alter CacheKey")
	}

	time.Sleep(15 * time.Millisecond)
	writeMinimalDOCX(t, doc, "Second slightly longer version")
	k2, err := CacheKey(doc, false)
	if err != nil {
		t.Fatal(err)
	}
	if k1 == k2 {
		t.Fatal("file modification should invalidate CacheKey")
	}
}

func TestPruneCacheKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"a.pdf", "b.pdf", "c.pdf", "d.pdf"} {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, []byte("%PDF-1.4\n"), 0o644)
		mt := time.Now().Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(p, mt, mt)
	}
	pruneCache(dir, 2)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries after pruneCache, got %d", len(entries))
	}
}

func TestConvertToPDFAndCacheHit(t *testing.T) {
	bin, err := FindBinary("")
	if err != nil {
		t.Skipf("wordcraft-cli not installed locally: %v", err)
	}

	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	docx := filepath.Join(dir, "thesis.docx")
	writeMinimalDOCX(t, docx, "Ploration Word Preview Check")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res1, err := ConvertToPDF(ctx, ConvertOptions{
		SrcPath:  docx,
		BinPath:  bin,
		CacheDir: cacheDir,
	})
	if err != nil {
		t.Fatalf("ConvertToPDF: %v", err)
	}
	if res1.FromCache {
		t.Fatal("first conversion should not report FromCache=true")
	}
	data, err := os.ReadFile(res1.PDFPath)
	if err != nil || len(data) < 8 || string(data[:5]) != "%PDF-" {
		t.Fatalf("expected valid PDF output, err=%v len=%d", err, len(data))
	}

	// Second call must hit cache even if BinPath points to missing binary!
	res2, err := ConvertToPDF(ctx, ConvertOptions{
		SrcPath:  docx,
		BinPath:  filepath.Join(dir, "missing-cli"),
		CacheDir: cacheDir,
	})
	if err != nil {
		t.Fatalf("cached ConvertToPDF failed: %v", err)
	}
	if !res2.FromCache || res2.PDFPath != res1.PDFPath {
		t.Fatalf("expected cache hit to %q, got %+v", res1.PDFPath, res2)
	}
}
