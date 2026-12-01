package markdown

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/markdown/parser"

	"ploration/internal/model"
)

func TestMarkdownLoadTOCAndSearch(t *testing.T) {
	dir := t.TempDir()
	sibling := filepath.Join(dir, "guide.md")
	if err := os.WriteFile(sibling, []byte("# Guide\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mainMD := filepath.Join(dir, "intro.md")
	src := strings.Join([]string{
		"# Main Title",
		"",
		"Welcome to **Ploration** multimedia reader.",
		"",
		"## Setup",
		"",
		"See [Guide](guide.md#install) and [Broken](missing.md).",
		"",
		"## Setup", // duplicate heading title still gets distinct block anchor
		"",
		"```go",
		"fmt.Println(\"ploration\")",
		"```",
	}, "\n")
	if err := os.WriteFile(mainMD, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := Load(mainMD)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if doc.Title != "Main Title" {
		t.Fatalf("Title = %q, want Main Title", doc.Title)
	}
	if len(doc.TOC) != 3 {
		t.Fatalf("TOC len = %d, want 3 (%+v)", len(doc.TOC), doc.TOC)
	}
	if doc.TOC[1].Target == doc.TOC[2].Target {
		t.Fatalf("duplicate headings share target %q", doc.TOC[1].Target)
	}

	parsed := parser.Parse(doc.Source)
	if idx := AnchorBlock(parsed, doc.TOC[2].Target); idx <= 0 {
		t.Fatalf("AnchorBlock(%q) = %d", doc.TOC[2].Target, idx)
	}
	if idx := AnchorBlock(parsed, "standard-slug"); idx != -1 {
		t.Fatalf("AnchorBlock(slug) = %d, want -1", idx)
	}
	if idx := AnchorBlock(parsed, "ww-block-99999"); idx != -1 {
		t.Fatalf("out of range AnchorBlock = %d, want -1", idx)
	}

	matches := doc.Search("ploration")
	if len(matches) != 2 {
		t.Fatalf("Search('ploration') = %d matches, want 2 (%+v)", len(matches), matches)
	}
	if doc.Search("   ") != nil {
		t.Fatal("empty search should return nil")
	}

	// Link resolution happy & sad paths
	ext := ResolveLink(mainMD, "https://example.com")
	if ext.Kind != LinkExternal {
		t.Fatalf("external link = %+v", ext)
	}
	anc := ResolveLink(mainMD, "#setup")
	if anc.Kind != LinkAnchor || anc.Target != "setup" {
		t.Fatalf("anchor link = %+v", anc)
	}
	loc := ResolveLink(mainMD, "guide.md#install")
	if loc.Kind != LinkLocalFile || loc.Target != sibling || loc.Anchor != "install" {
		t.Fatalf("local link = %+v", loc)
	}
	miss := ResolveLink(mainMD, "missing.md")
	if miss.Kind != LinkMissingFile {
		t.Fatalf("missing link = %+v", miss)
	}
}

func TestMarkdownSadPaths(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "nope.md")); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if _, err := Load(dir); !errors.Is(err, model.ErrIsDirectory) {
		t.Fatalf("dir err = %v", err)
	}
	badUTF := filepath.Join(dir, "bad.md")
	if err := os.WriteFile(badUTF, []byte{0xff, 0xfe, 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(badUTF); !errors.Is(err, model.ErrInvalidUTF8) {
		t.Fatalf("invalid utf8 err = %v", err)
	}

	emptyMD := filepath.Join(dir, "empty.md")
	if err := os.WriteFile(emptyMD, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(emptyMD)
	if err != nil {
		t.Fatalf("empty markdown should load cleanly: %v", err)
	}
	if len(doc.TOC) != 0 || doc.Title != "empty" {
		t.Fatalf("empty doc = %+v", doc)
	}
}
