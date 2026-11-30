package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wannawave/internal/model"
)

func buildTestEPUB(t *testing.T, path string, opts struct {
	missingOPF    bool
	missingSpine  bool
	missingChap2  bool
	drm           bool
	useEPUB3Nav   bool
}) {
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
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}

	add("mimetype", []byte("application/epub+zip"))
	add("META-INF/container.xml", []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`))

	if opts.drm {
		add("META-INF/encryption.xml", []byte(`<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/></EncryptedData></encryption>`))
	}

	var imgBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	_ = png.Encode(&imgBuf, img)
	add("OEBPS/images/cover.png", imgBuf.Bytes())

	if !opts.missingOPF {
		spine := `<itemref idref="ch1"/><itemref idref="ch2"/>`
		if opts.missingSpine {
			spine = ``
		}
		navItem := ``
		if opts.useEPUB3Nav {
			navItem = `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`
		}
		add("OEBPS/content.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Waves of Go</dc:title>
    <dc:creator>Ryanda</dc:creator>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    `+navItem+`
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="cover" href="images/cover.png" media-type="image/png" properties="cover-image"/>
    <item id="ch1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="ch2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine toc="ncx">`+spine+`</spine>
</package>`))
	}

	if opts.useEPUB3Nav {
		add("OEBPS/nav.xhtml", []byte(`<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body>
  <nav epub:type="toc">
    <ol>
      <li><a href="text/ch1.xhtml">Chapter One</a></li>
      <li><a href="text/ch2.xhtml">Chapter Two</a></li>
    </ol>
  </nav>
</body>
</html>`))
	}

	add("OEBPS/toc.ncx", []byte(`<?xml version="1.0"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <navMap>
    <navPoint id="n1" playOrder="1"><navLabel><text>Chapter 1: Start</text></navLabel><content src="text/ch1.xhtml"/></navPoint>
    <navPoint id="n2" playOrder="2"><navLabel><text>Chapter 2: Deep Dive</text></navLabel><content src="text/ch2.xhtml"/></navPoint>
  </navMap>
</ncx>`))

	add("OEBPS/text/ch1.xhtml", []byte(`<!DOCTYPE html>
<html><head><title>Ch 1</title></head><body>
  <h1 id="intro">Chapter 1: Start</h1>
  <p>Hello <b>bold</b> and <i>italic</i> world of WannaWave.</p>
  <blockquote>A wise quote about multimedia.</blockquote>
  <img src="../images/cover.png" alt="Cover"/>
</body></html>`))

	if !opts.missingChap2 {
		add("OEBPS/text/ch2.xhtml", []byte(`<!DOCTYPE html>
<html><body>
  <h2>Chapter 2: Deep Dive</h2>
  <p>Second chapter searching for WannaWave highlights.</p>
  <ul><li>First item</li><li>Second item</li></ul>
</body></html>`))
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEPUBHappyPaths(t *testing.T) {
	dir := t.TempDir()
	for _, useNav := range []bool{false, true} {
		p := filepath.Join(dir, "book.epub")
		buildTestEPUB(t, p, struct {
			missingOPF   bool
			missingSpine bool
			missingChap2 bool
			drm          bool
			useEPUB3Nav  bool
		}{useEPUB3Nav: useNav})

		b, err := Open(p)
		if err != nil {
			t.Fatalf("Open(nav=%v): %v", useNav, err)
		}
		if b.Title != "Waves of Go" || b.Author != "Ryanda" || len(b.CoverData) == 0 {
			t.Fatalf("metadata = (%q, %q, cover=%d)", b.Title, b.Author, len(b.CoverData))
		}
		if len(b.Chapters) != 2 || len(b.TOC) != 2 {
			t.Fatalf("chapters=%d toc=%d", len(b.Chapters), len(b.TOC))
		}
		if !strings.Contains(b.Chapters[0].PlainText, "Hello bold and italic world of WannaWave.") {
			t.Fatalf("ch1 plaintext = %q", b.Chapters[0].PlainText)
		}

		// Verify char offsets match slices in PlainText
		for _, blk := range b.Chapters[0].Blocks {
			for _, sp := range blk.Spans {
				got := b.Chapters[0].PlainText[sp.CharStart : sp.CharStart+sp.CharLen]
				if got != sp.Text {
					t.Fatalf("span slice %q != span.Text %q", got, sp.Text)
				}
			}
		}

		// Image loading
		imgBytes, err := b.LoadImage(0, "../images/cover.png")
		if err != nil || len(imgBytes) == 0 {
			t.Fatalf("LoadImage: %v", err)
		}

		// Full-book search across chapters
		hits := b.Search("WannaWave")
		if len(hits) != 2 || hits[0].Chapter != 0 || hits[1].Chapter != 1 {
			t.Fatalf("Search('WannaWave') = %+v", hits)
		}
	}
}

func TestEPUBSadPaths(t *testing.T) {
	dir := t.TempDir()

	if _, err := Open(filepath.Join(dir, "missing.epub")); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}

	missingOPF := filepath.Join(dir, "missing_opf.epub")
	buildTestEPUB(t, missingOPF, struct {
		missingOPF   bool
		missingSpine bool
		missingChap2 bool
		drm          bool
		useEPUB3Nav  bool
	}{missingOPF: true})
	if _, err := Open(missingOPF); !errors.Is(err, ErrCorruptEPUB) {
		t.Fatalf("missing OPF err = %v", err)
	}

	emptySpine := filepath.Join(dir, "empty_spine.epub")
	buildTestEPUB(t, emptySpine, struct {
		missingOPF   bool
		missingSpine bool
		missingChap2 bool
		drm          bool
		useEPUB3Nav  bool
	}{missingSpine: true})
	if _, err := Open(emptySpine); !errors.Is(err, ErrNoChapters) {
		t.Fatalf("empty spine err = %v", err)
	}

	drmEPUB := filepath.Join(dir, "drm.epub")
	buildTestEPUB(t, drmEPUB, struct {
		missingOPF   bool
		missingSpine bool
		missingChap2 bool
		drm          bool
		useEPUB3Nav  bool
	}{drm: true})
	if _, err := Open(drmEPUB); !errors.Is(err, ErrDRMProtected) {
		t.Fatalf("DRM err = %v", err)
	}

	missingChap2 := filepath.Join(dir, "partial.epub")
	buildTestEPUB(t, missingChap2, struct {
		missingOPF   bool
		missingSpine bool
		missingChap2 bool
		drm          bool
		useEPUB3Nav  bool
	}{missingChap2: true})
	b, err := Open(missingChap2)
	if err != nil {
		t.Fatalf("partial EPUB should open gracefully: %v", err)
	}
	if b.Chapters[1].LoadErr == "" {
		t.Fatal("expected LoadErr on missing chapter 2")
	}
	if _, err := b.LoadImage(0, "nonexistent.png"); err == nil {
		t.Fatal("expected error for missing image")
	}
}
