package textdoc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ploration/internal/model"
)

func TestLoadGoFileSymbolsSearchAndTokenize(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.Join(dir, "main.go")
	src := "package main\r\n\r\n// Greet prints hello\r\nfunc Greet(name string) int {\r\n\tmsg := \"hi \" + name\r\n\treturn 42\r\n}\r\n"
	if err := os.WriteFile(goPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := Load(goPath)
	if err != nil {
		t.Fatalf("Load go file: %v", err)
	}
	if doc.Language != "Go" || !doc.CRLF || doc.Truncated {
		t.Fatalf("unexpected doc metadata: lang=%q crlf=%v truncated=%v", doc.Language, doc.CRLF, doc.Truncated)
	}
	if len(doc.Lines) != 7 {
		t.Fatalf("expected 7 lines, got %d (%v)", len(doc.Lines), doc.Lines)
	}
	if len(doc.TOC) != 1 || doc.TOC[0].Title != "func Greet" || doc.TOC[0].Page != 3 {
		t.Fatalf("unexpected TOC: %+v", doc.TOC)
	}
	if !strings.HasPrefix(doc.Lines[4], "    msg :=") {
		t.Fatalf("expected tab expanded to 4 spaces, got %q", doc.Lines[4])
	}

	matches := doc.Search("return")
	if len(matches) != 1 || matches[0].Page != 5 {
		t.Fatalf("Search('return') = %+v", matches)
	}

	spans := TokenizeLine("Go", doc.Lines[3])
	hasKW, hasType := false, false
	for _, sp := range spans {
		if sp.Text == "func" && sp.Kind == SpanKeyword {
			hasKW = true
		}
		if sp.Text == "string" && sp.Kind == SpanType {
			hasType = true
		}
	}
	if !hasKW || !hasType {
		t.Fatalf("expected keyword and type spans in %+v", spans)
	}

	comSpans := TokenizeLine("Go", doc.Lines[2])
	if len(comSpans) != 1 || comSpans[0].Kind != SpanComment {
		t.Fatalf("expected comment span, got %+v", comSpans)
	}
}

func TestLoadRejectsBinaryAndHandlesEmpty(t *testing.T) {
	dir := t.TempDir()
	emptyTxt := filepath.Join(dir, "empty.txt")
	_ = os.WriteFile(emptyTxt, nil, 0o644)
	doc, err := Load(emptyTxt)
	if err != nil || len(doc.Lines) != 1 || doc.Lines[0] != "" {
		t.Fatalf("empty txt load = (%+v, %v)", doc, err)
	}

	binTxt := filepath.Join(dir, "corrupt.txt")
	_ = os.WriteFile(binTxt, []byte{0x00, 0xff, 0xfe}, 0o644)
	if _, err := Load(binTxt); !errors.Is(err, model.ErrInvalidUTF8) {
		t.Fatalf("expected ErrInvalidUTF8 for binary txt, got %v", err)
	}
}
