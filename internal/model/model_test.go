package model

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDetectMediaTypeHappyPaths(t *testing.T) {
	dir := t.TempDir()

	pdfPath := filepath.Join(dir, "Sample.PDF")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := DetectMediaType(pdfPath); err != nil || mt != MediaPDF {
		t.Fatalf("PDF detection = (%v, %v), want (%v, nil)", mt, err, MediaPDF)
	}

	mdPath := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(mdPath, []byte("# Hello\n\nBody text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := DetectMediaType(mdPath); err != nil || mt != MediaMarkdown {
		t.Fatalf("Markdown detection = (%v, %v), want (%v, nil)", mt, err, MediaMarkdown)
	}

	emptyMD := filepath.Join(dir, "empty.markdown")
	if err := os.WriteFile(emptyMD, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := DetectMediaType(emptyMD); err != nil || mt != MediaMarkdown {
		t.Fatalf("Empty markdown detection = (%v, %v), want (%v, nil)", mt, err, MediaMarkdown)
	}

	epubPath := filepath.Join(dir, "book.epub")
	writeMinimalEPUB(t, epubPath, true)
	if mt, err := DetectMediaType(epubPath); err != nil || mt != MediaEPUB {
		t.Fatalf("EPUB detection = (%v, %v), want (%v, nil)", mt, err, MediaEPUB)
	}

	wavPath := filepath.Join(dir, "track.wav")
	if err := os.WriteFile(wavPath, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := DetectMediaType(wavPath); err != nil || mt != MediaMusic {
		t.Fatalf("WAV detection = (%v, %v), want (%v, nil)", mt, err, MediaMusic)
	}

	mp4Path := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(mp4Path, []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := DetectMediaType(mp4Path); err != nil || mt != MediaVideo {
		t.Fatalf("MP4 detection = (%v, %v), want (%v, nil)", mt, err, MediaVideo)
	}

	// Sniff without extension
	noExtPDF := filepath.Join(dir, "document_without_ext")
	if err := os.WriteFile(noExtPDF, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mt, err := DetectMediaType(noExtPDF); err != nil || mt != MediaPDF {
		t.Fatalf("Sniffed PDF = (%v, %v), want (%v, nil)", mt, err, MediaPDF)
	}
}

func TestDetectMediaTypeSadPaths(t *testing.T) {
	dir := t.TempDir()

	if _, err := DetectMediaType("   "); !errors.Is(err, ErrEmptyPath) {
		t.Fatalf("empty path err = %v, want ErrEmptyPath", err)
	}
	if _, err := DetectMediaType(filepath.Join(dir, "missing.pdf")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file err = %v, want ErrNotFound", err)
	}
	if _, err := DetectMediaType(dir); !errors.Is(err, ErrIsDirectory) {
		t.Fatalf("directory err = %v, want ErrIsDirectory", err)
	}

	emptyPDF := filepath.Join(dir, "empty.pdf")
	if err := os.WriteFile(emptyPDF, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DetectMediaType(emptyPDF); !errors.Is(err, ErrEmptyFile) {
		t.Fatalf("empty PDF err = %v, want ErrEmptyFile", err)
	}

	fakePDF := filepath.Join(dir, "fake.pdf")
	if err := os.WriteFile(fakePDF, []byte("not really a pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DetectMediaType(fakePDF); !errors.Is(err, ErrCorruptHeader) {
		t.Fatalf("fake PDF err = %v, want ErrCorruptHeader", err)
	}

	badEPUB := filepath.Join(dir, "no_container.epub")
	writeMinimalEPUB(t, badEPUB, false)
	if _, err := DetectMediaType(badEPUB); !errors.Is(err, ErrCorruptHeader) {
		t.Fatalf("bad EPUB err = %v, want ErrCorruptHeader", err)
	}

	binaryMD := filepath.Join(dir, "binary.md")
	if err := os.WriteFile(binaryMD, []byte{0x00, 0xFF, 0xFE, 0x80}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DetectMediaType(binaryMD); !errors.Is(err, ErrInvalidUTF8) {
		t.Fatalf("binary MD err = %v, want ErrInvalidUTF8", err)
	}

	unknownFile := filepath.Join(dir, "archive.xyz")
	if err := os.WriteFile(unknownFile, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DetectMediaType(unknownFile); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("unknown ext err = %v, want ErrUnsupportedFormat", err)
	}
}

func writeMinimalEPUB(t *testing.T, path string, includeContainer bool) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.Create("mimetype")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("application/epub+zip"))
	if includeContainer {
		cw, err := zw.Create("META-INF/container.xml")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = cw.Write([]byte(`<?xml version="1.0"?><container version="1.0"><rootfiles><rootfile full-path="content.opf"/></rootfiles></container>`))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
