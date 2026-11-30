package markdown

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/markdown/parser"

	"wannawave/internal/model"
)

const MaxMarkdownBytes = 32 << 20 // 32 MiB safety guard

var ErrTooLarge = errors.New("markdown: file exceeds 32 MiB limit")

type BlockText struct {
	Index int
	Text  string
}

type Document struct {
	Path   string
	Dir    string
	Title  string
	Source string
	TOC    []model.TOCItem
	blocks []BlockText
}

type LinkKind int

const (
	LinkIgnore LinkKind = iota
	LinkExternal
	LinkAnchor
	LinkLocalFile
	LinkMissingFile
)

type LinkResolution struct {
	Kind   LinkKind
	Target string // URL, anchor name, or resolved absolute file path
	Anchor string // optional #anchor on local .md file
}

func Load(path string) (*Document, error) {
	mt, err := model.DetectMediaType(path)
	if err != nil {
		return nil, err
	}
	if mt != model.MediaMarkdown {
		return nil, fmt.Errorf("%w: expected markdown, got %s", model.ErrUnsupportedFormat, mt.Label())
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxMarkdownBytes {
		return nil, fmt.Errorf("%w (%d bytes)", ErrTooLarge, info.Size())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) {
		return nil, model.ErrInvalidUTF8
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return ParseSource(abs, string(raw)), nil
}

func ParseSource(path, src string) *Document {
	doc := parser.Parse(src)
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if title == "" {
		title = "Markdown"
	}

	var toc []model.TOCItem
	var blocks []BlockText
	foundH1 := false

	for i := 1; i < doc.Len(); i++ {
		b := doc.Block(i)
		switch b.Kind {
		case parser.Heading:
			txt := strings.TrimSpace(parser.PlainText(doc.Inlines(i)))
			if txt == "" {
				continue
			}
			if !foundH1 && b.Level == 1 {
				title = txt
				foundH1 = true
			}
			toc = append(toc, model.TOCItem{
				Title:  txt,
				Target: BlockAnchorName(i),
				Level:  b.Level,
				Page:   i,
			})
			blocks = append(blocks, BlockText{Index: i, Text: txt})
		case parser.Paragraph, parser.TableCell:
			if txt := strings.TrimSpace(parser.PlainText(doc.Inlines(i))); txt != "" {
				blocks = append(blocks, BlockText{Index: i, Text: txt})
			}
		case parser.CodeBlock:
			if i < len(src) || b.End > b.Start {
				start := max(0, min(b.Start, len(src)))
				end := max(start, min(b.End, len(src)))
				if txt := strings.TrimSpace(src[start:end]); txt != "" {
					blocks = append(blocks, BlockText{Index: i, Text: txt})
				}
			}
		}
	}

	return &Document{
		Path:   path,
		Dir:    filepath.Dir(path),
		Title:  title,
		Source: src,
		TOC:    toc,
		blocks: blocks,
	}
}

func BlockAnchorName(blockIdx int) string {
	return fmt.Sprintf("ww-block-%d", blockIdx)
}

// AnchorBlock resolves WannaWave's internal block anchors ("ww-block-<idx>")
// for markdown.Options.AnchorBlock, returning -1 for standard heading slugs.
func AnchorBlock(d *parser.Document, name string) int {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(name, "#"), "ww-block-")
	if !ok {
		return -1
	}
	idx, err := strconv.Atoi(rest)
	if err != nil || idx < 1 || idx >= d.Len() {
		return -1
	}
	return idx
}

func (d *Document) Search(query string) []model.SearchMatch {
	q := strings.ToLower(strings.TrimSpace(query))
	if d == nil || q == "" {
		return nil
	}
	var out []model.SearchMatch
	for _, b := range d.blocks {
		lower := strings.ToLower(b.Text)
		offset := 0
		for {
			pos := strings.Index(lower[offset:], q)
			if pos < 0 {
				break
			}
			absPos := offset + pos
			out = append(out, model.SearchMatch{
				Page:      b.Index,
				CharStart: absPos,
				CharLen:   len(q),
				Snippet:   snippetAround(b.Text, absPos, len(q), 64),
			})
			offset = absPos + max(len(q), 1)
			if len(out) >= 250 {
				return out
			}
		}
	}
	return out
}

func ResolveLink(baseFile, dest string) LinkResolution {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return LinkResolution{Kind: LinkIgnore}
	}
	if strings.HasPrefix(dest, "#") {
		return LinkResolution{Kind: LinkAnchor, Target: strings.TrimPrefix(dest, "#")}
	}
	if u, err := url.Parse(dest); err == nil && u.Scheme != "" {
		switch strings.ToLower(u.Scheme) {
		case "http", "https", "mailto":
			return LinkResolution{Kind: LinkExternal, Target: dest}
		case "file":
			p := filepath.Clean(u.Path)
			if _, err := os.Stat(p); err == nil {
				return LinkResolution{Kind: LinkLocalFile, Target: p, Anchor: u.Fragment}
			}
			return LinkResolution{Kind: LinkMissingFile, Target: p}
		default:
			return LinkResolution{Kind: LinkIgnore}
		}
	}

	pathPart, anchor, _ := strings.Cut(dest, "#")
	if unesc, err := url.PathUnescape(pathPart); err == nil {
		pathPart = unesc
	}
	baseDir := filepath.Dir(baseFile)
	resolved := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(pathPart)))
	if info, err := os.Stat(resolved); err == nil && !info.IsDir() {
		return LinkResolution{Kind: LinkLocalFile, Target: resolved, Anchor: anchor}
	}
	return LinkResolution{Kind: LinkMissingFile, Target: resolved, Anchor: anchor}
}

func snippetAround(s string, pos, matchLen, maxWidth int) string {
	start := max(0, pos-24)
	for start > 0 && !utf8.RuneStart(s[start]) {
		start--
	}
	end := min(len(s), pos+matchLen+40)
	for end < len(s) && !utf8.RuneStart(s[end]) {
		end++
	}
	snip := strings.ReplaceAll(strings.TrimSpace(s[start:end]), "\n", " ")
	if start > 0 {
		snip = "…" + snip
	}
	if end < len(s) {
		snip += "…"
	}
	if len(snip) > maxWidth+10 {
		snip = snip[:maxWidth+10]
	}
	return snip
}
