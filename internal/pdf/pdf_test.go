package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ploration/internal/model"
)

// buildTestPDF generates a valid multi-page searchable PDF with outlines in pure Go.
func buildTestPDF(t *testing.T, path string) {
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
	// 1: Catalog, 2: Pages, 3: Font, 4: Page1, 5: Content1, 6: Page2, 7: Content2, 8: Outlines, 9: Outline1, 10: Outline2
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [4 0 R 6 0 R] /Count 2 >>")
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents 5 0 R >>")
	c1 := "BT /F1 24 Tf 72 700 Td (Ploration Page One) Tj 0 -36 Td (Searchable multimedia PDF engine.) Tj ET"
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c1), c1))
	writeObj(6, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents 7 0 R >>")
	c2 := "BT /F1 24 Tf 72 700 Td (Ploration Page Two) Tj 0 -36 Td (Highlight and bookmark verification.) Tj ET"
	writeObj(7, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c2), c2))
	writeObj(8, "<< /Type /Outlines /First 9 0 R /Last 10 0 R /Count 2 >>")
	writeObj(9, "<< /Title (Section One) /Parent 8 0 R /Next 10 0 R /Dest [4 0 R /Fit] >>")
	writeObj(10, "<< /Title (Section Two) /Parent 8 0 R /Prev 9 0 R /Dest [6 0 R /Fit] >>")

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefPos)

	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPDFHappyPaths(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "sample.pdf")
	buildTestPDF(t, pdfPath)

	doc, err := Open(pdfPath, "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer doc.Close()

	if doc.PageCount != 2 {
		t.Fatalf("PageCount = %d, want 2", doc.PageCount)
	}
	if len(doc.TOC) != 2 || doc.TOC[0].Title != "Section One" || doc.TOC[1].Page != 1 {
		t.Fatalf("TOC = %+v", doc.TOC)
	}

	pw, ph, err := doc.PageSize(0)
	if err != nil || pw != 612 || ph != 792 {
		t.Fatalf("PageSize = (%v, %v, %v)", pw, ph, err)
	}

	// Render page 0 and verify non-white text pixels were drawn
	img, err := doc.RenderPage(0, 612)
	if err != nil {
		t.Fatalf("RenderPage: %v", err)
	}
	if img.Bounds().Dx() != 612 || img.Bounds().Dy() != 792 {
		t.Fatalf("rendered bounds = %v", img.Bounds())
	}
	darkPixels := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 200 || img.Pix[i+1] < 200 || img.Pix[i+2] < 200 {
			darkPixels++
		}
	}
	if darkPixels < 50 {
		t.Fatalf("expected rendered text pixels, got only %d dark pixels", darkPixels)
	}

	// Cached render returns same pointer
	imgCached, err := doc.RenderPage(0, 612)
	if err != nil || imgCached != img {
		t.Fatalf("expected LRU cached image hit")
	}

	// Extract text
	txt, err := doc.ExtractPageText(0)
	if err != nil || !strings.Contains(txt, "Ploration Page One") {
		t.Fatalf("ExtractPageText = %q, err=%v", txt, err)
	}

	// Search across pages with normalized highlight rects
	matches, err := doc.Search("Ploration")
	if err != nil || len(matches) != 2 {
		t.Fatalf("Search('Ploration') = (%+v, %v)", matches, err)
	}
	if matches[0].Page != 0 || matches[1].Page != 1 || len(matches[0].Rects) == 0 {
		t.Fatalf("match rects = %+v", matches[0])
	}
	r := matches[0].Rects[0]
	if r.X < 0 || r.X > 1 || r.Y < 0 || r.Y > 1 || r.W <= 0 || r.H <= 0 {
		t.Fatalf("invalid normalized rect: %+v", r)
	}

	// Text selection at normalized position inside match rect
	cs, cl, quote, selRects, ok := doc.CharRangeAtNormalized(0, r.X+r.W/2, r.Y+r.H/2)
	if !ok || cl <= 0 || !strings.Contains(quote, "Ploration") || len(selRects) == 0 {
		t.Fatalf("CharRangeAtNormalized = (%d, %d, %q, %d, %v)", cs, cl, quote, len(selRects), ok)
	}
	q2, r2, err := doc.TextRange(0, cs, cl)
	if err != nil || q2 != quote || len(r2) == 0 {
		t.Fatalf("TextRange = (%q, %d, %v)", q2, len(r2), err)
	}
}

func TestPDFSadPaths(t *testing.T) {
	dir := t.TempDir()

	if _, err := Open(filepath.Join(dir, "missing.pdf"), ""); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}

	corrupt := filepath.Join(dir, "corrupt.pdf")
	if err := os.WriteFile(corrupt, []byte("%PDF-1.7\ngarbage corrupt content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(corrupt, ""); !errors.Is(err, ErrCorruptPDF) {
		t.Fatalf("corrupt err = %v", err)
	}

	valid := filepath.Join(dir, "ok.pdf")
	buildTestPDF(t, valid)
	doc, err := Open(valid, "")
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	if _, err := doc.RenderPage(-1, 600); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("negative page err = %v", err)
	}
	if _, err := doc.RenderPage(99, 600); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("oob page err = %v", err)
	}
	if matches, err := doc.Search("not_in_pdf_xyz"); err != nil || len(matches) != 0 {
		t.Fatalf("no-hit search = (%+v, %v)", matches, err)
	}
	if _, _, _, _, ok := doc.CharRangeAtNormalized(0, 0.99, 0.99); ok {
		t.Fatal("expected no text hit in empty corner")
	}
}
