package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"ploration/internal/model"
)

var (
	ErrCorruptEPUB  = errors.New("epub: invalid or corrupt EPUB archive")
	ErrDRMProtected = errors.New("epub: DRM-encrypted EPUB is not supported")
	ErrNoChapters   = errors.New("epub: book contains no readable chapters")
)

const maxEntryBytes = 24 << 20 // 24 MiB zip-bomb guard

type BlockKind uint8

const (
	BlockParagraph BlockKind = iota
	BlockHeading
	BlockQuote
	BlockListItem
	BlockCode
	BlockImage
	BlockHR
)

type Span struct {
	Text      string
	Bold      bool
	Italic    bool
	Code      bool
	Link      string
	CharStart int
	CharLen   int
}

type Block struct {
	Kind      BlockKind
	Level     int // 1..6 for headings
	Text      string
	Spans     []Span
	ImageHref string
	ImageAlt  string
	CharStart int
	CharEnd   int
	AnchorIDs []string
}

type Chapter struct {
	Index     int
	Href      string
	Title     string
	PlainText string
	Blocks    []Block
	LoadErr   string
}

type Book struct {
	Path      string
	Title     string
	Author    string
	Language  string
	CoverData []byte
	TOC       []model.TOCItem
	Chapters  []Chapter

	opfDir string
	files  map[string][]byte // lazy/cached raw entries by normalized zip path
}

func Open(filePath string) (*Book, error) {
	mt, err := model.DetectMediaType(filePath)
	if err != nil {
		return nil, err
	}
	if mt != model.MediaEPUB {
		return nil, fmt.Errorf("%w: expected EPUB, got %s", model.ErrUnsupportedFormat, mt.Label())
	}

	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptEPUB, err)
	}
	defer zr.Close()

	files := make(map[string][]byte, len(zr.File))
	lowerMap := make(map[string]string, len(zr.File))
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if zf.UncompressedSize64 > maxEntryBytes {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxEntryBytes+1))
		_ = rc.Close()
		if err != nil || len(data) > maxEntryBytes {
			continue
		}
		clean := path.Clean(strings.ReplaceAll(zf.Name, "\\", "/"))
		files[clean] = data
		lowerMap[strings.ToLower(clean)] = clean
	}

	readEntry := func(p string) ([]byte, string, bool) {
		p = strings.TrimPrefix(path.Clean(strings.ReplaceAll(p, "\\", "/")), "/")
		if b, ok := files[p]; ok {
			return b, p, true
		}
		if realPath, ok := lowerMap[strings.ToLower(p)]; ok {
			return files[realPath], realPath, true
		}
		return nil, "", false
	}

	if encData, _, ok := readEntry("META-INF/encryption.xml"); ok {
		if bytes.Contains(encData, []byte("EncryptedData")) && !bytes.Contains(encData, []byte("http://ns.adobe.com/pdf/enc#RC")) {
			// Check if spine XHTML/content appears encrypted rather than just font obfuscation.
			if bytes.Contains(encData, []byte("http://www.w3.org/2001/04/xmlenc#")) &&
				!bytes.Contains(encData, []byte("http://www.idpf.org/2008/embedding")) {
				return nil, ErrDRMProtected
			}
		}
	}

	containerXML, _, ok := readEntry("META-INF/container.xml")
	if !ok {
		return nil, fmt.Errorf("%w: missing META-INF/container.xml", ErrCorruptEPUB)
	}
	opfPath, err := parseContainer(containerXML)
	if err != nil {
		return nil, err
	}
	opfData, realOPFPath, ok := readEntry(opfPath)
	if !ok {
		return nil, fmt.Errorf("%w: missing OPF %s", ErrCorruptEPUB, opfPath)
	}
	opfDir := path.Dir(realOPFPath)
	if opfDir == "." {
		opfDir = ""
	}

	pkg, err := parseOPF(opfData)
	if err != nil {
		return nil, err
	}

	resolveOPF := func(href string) string {
		href = stripFragment(href)
		if u, err := url.PathUnescape(href); err == nil {
			href = u
		}
		if opfDir == "" {
			return path.Clean(href)
		}
		return path.Clean(path.Join(opfDir, href))
	}

	manifestByID := make(map[string]opfItem, len(pkg.Manifest))
	var navHref, ncxHref, coverHref string
	var coverMetaID string
	for _, m := range pkg.Metadata.Meta {
		if strings.EqualFold(m.Name, "cover") && m.Content != "" {
			coverMetaID = m.Content
		}
	}
	for _, it := range pkg.Manifest {
		manifestByID[it.ID] = it
		props := strings.Fields(it.Properties)
		for _, pr := range props {
			if pr == "nav" && navHref == "" {
				navHref = it.Href
			}
			if pr == "cover-image" && coverHref == "" {
				coverHref = it.Href
			}
		}
		if it.MediaType == "application/x-dtbncx+xml" && ncxHref == "" {
			ncxHref = it.Href
		}
	}
	if pkg.Spine.TOC != "" {
		if it, ok := manifestByID[pkg.Spine.TOC]; ok {
			ncxHref = it.Href
		}
	}
	if coverHref == "" && coverMetaID != "" {
		if it, ok := manifestByID[coverMetaID]; ok {
			coverHref = it.Href
		}
	}

	var coverData []byte
	if coverHref != "" {
		if data, _, ok := readEntry(resolveOPF(coverHref)); ok {
			coverData = data
		}
	}

	chapters := make([]Chapter, 0, len(pkg.Spine.Itemrefs))
	hrefToChap := make(map[string]int, len(pkg.Spine.Itemrefs))
	for _, ref := range pkg.Spine.Itemrefs {
		it, ok := manifestByID[ref.IDRef]
		if !ok {
			continue
		}
		zipHref := resolveOPF(it.Href)
		idx := len(chapters)
		hrefToChap[strings.ToLower(zipHref)] = idx

		rawHTML, _, found := readEntry(zipHref)
		if !found {
			chapters = append(chapters, Chapter{
				Index:   idx,
				Href:    zipHref,
				Title:   path.Base(zipHref),
				LoadErr: fmt.Sprintf("missing chapter entry: %s", zipHref),
			})
			continue
		}
		chap := parseChapterHTML(idx, zipHref, rawHTML)
		chapters = append(chapters, chap)
	}

	if len(chapters) == 0 {
		return nil, ErrNoChapters
	}

	var toc []model.TOCItem
	if navHref != "" {
		navZip := resolveOPF(navHref)
		if navBytes, _, ok := readEntry(navZip); ok {
			toc = parseNavTOC(navBytes, path.Dir(navZip), hrefToChap)
		}
	}
	if len(toc) == 0 && ncxHref != "" {
		ncxZip := resolveOPF(ncxHref)
		if ncxBytes, _, ok := readEntry(ncxZip); ok {
			toc = parseNCXTOC(ncxBytes, path.Dir(ncxZip), hrefToChap)
		}
	}
	if len(toc) == 0 {
		for _, ch := range chapters {
			title := ch.Title
			if title == "" {
				title = fmt.Sprintf("Chapter %d", ch.Index+1)
			}
			toc = append(toc, model.TOCItem{
				Title:   title,
				Target:  ch.Href,
				Level:   1,
				Chapter: ch.Index,
			})
		}
	} else {
		// Propagate TOC titles back to chapters that lacked an internal heading.
		applyTOCTitles(toc, chapters)
	}

	title := strings.TrimSpace(pkg.Metadata.Title)
	if title == "" {
		title = strings.TrimSuffix(path.Base(filePath), path.Ext(filePath))
	}

	return &Book{
		Path:      filePath,
		Title:     title,
		Author:    strings.TrimSpace(pkg.Metadata.Creator),
		Language:  strings.TrimSpace(pkg.Metadata.Language),
		CoverData: coverData,
		TOC:       toc,
		Chapters:  chapters,
		opfDir:    opfDir,
		files:     files,
	}, nil
}

func (b *Book) LoadImage(chapterIdx int, imgHref string) ([]byte, error) {
	if b == nil || chapterIdx < 0 || chapterIdx >= len(b.Chapters) {
		return nil, errors.New("epub: invalid chapter")
	}
	chapDir := path.Dir(b.Chapters[chapterIdx].Href)
	if chapDir == "." {
		chapDir = ""
	}
	href := stripFragment(imgHref)
	if u, err := url.PathUnescape(href); err == nil {
		href = u
	}
	target := path.Clean(path.Join(chapDir, href))
	if data, ok := b.files[target]; ok {
		return data, nil
	}
	for k, v := range b.files {
		if strings.EqualFold(k, target) {
			return v, nil
		}
	}
	return nil, fmt.Errorf("epub: image not found: %s", imgHref)
}

func (b *Book) Search(query string) []model.SearchMatch {
	q := strings.ToLower(strings.TrimSpace(query))
	if b == nil || q == "" {
		return nil
	}
	var out []model.SearchMatch
	for _, ch := range b.Chapters {
		if ch.PlainText == "" {
			continue
		}
		lower := strings.ToLower(ch.PlainText)
		offset := 0
		for {
			pos := strings.Index(lower[offset:], q)
			if pos < 0 {
				break
			}
			absPos := offset + pos
			out = append(out, model.SearchMatch{
				Chapter:   ch.Index,
				CharStart: absPos,
				CharLen:   len(q),
				Snippet:   snippetAround(ch.PlainText, absPos, len(q)),
			})
			offset = absPos + max(len(q), 1)
			if len(out) >= 300 {
				return out
			}
		}
	}
	return out
}

// --- XML/HTML parsing ---

type containerXML struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

func parseContainer(data []byte) (string, error) {
	var c containerXML
	if err := xml.Unmarshal(data, &c); err != nil {
		return "", fmt.Errorf("%w: container.xml: %v", ErrCorruptEPUB, err)
	}
	for _, rf := range c.Rootfiles {
		if strings.TrimSpace(rf.FullPath) != "" {
			return rf.FullPath, nil
		}
	}
	return "", fmt.Errorf("%w: no rootfile in container.xml", ErrCorruptEPUB)
}

type opfPackage struct {
	Metadata struct {
		Title    string `xml:"title"`
		Creator  string `xml:"creator"`
		Language string `xml:"language"`
		Meta     []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest []opfItem `xml:"manifest>item"`
	Spine    struct {
		TOC      string `xml:"toc,attr"`
		Itemrefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

func parseOPF(data []byte) (*opfPackage, error) {
	var pkg opfPackage
	if err := xml.Unmarshal(data, &pkg); err != nil {
		return nil, fmt.Errorf("%w: opf: %v", ErrCorruptEPUB, err)
	}
	return &pkg, nil
}

type ncxDoc struct {
	NavMap struct {
		Points []ncxPoint `xml:"navPoint"`
	} `xml:"navMap"`
}

type ncxPoint struct {
	Label struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []ncxPoint `xml:"navPoint"`
}

func parseNCXTOC(data []byte, ncxDir string, hrefToChap map[string]int) []model.TOCItem {
	var doc ncxDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var convert func(pts []ncxPoint, level int) []model.TOCItem
	convert = func(pts []ncxPoint, level int) []model.TOCItem {
		var out []model.TOCItem
		for _, pt := range pts {
			title := strings.TrimSpace(pt.Label.Text)
			src := stripFragment(pt.Content.Src)
			if u, err := url.PathUnescape(src); err == nil {
				src = u
			}
			full := src
			if ncxDir != "" && ncxDir != "." {
				full = path.Clean(path.Join(ncxDir, src))
			} else {
				full = path.Clean(src)
			}
			chIdx, ok := hrefToChap[strings.ToLower(full)]
			if !ok {
				chIdx = 0
			}
			item := model.TOCItem{
				Title:    title,
				Target:   pt.Content.Src,
				Level:    level,
				Chapter:  chIdx,
				Children: convert(pt.Children, level+1),
			}
			if item.Title != "" {
				out = append(out, item)
			}
		}
		return out
	}
	return convert(doc.NavMap.Points, 1)
}

func parseNavTOC(data []byte, navDir string, hrefToChap map[string]int) []model.TOCItem {
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var findNav func(*html.Node) *html.Node
	findNav = func(n *html.Node) *html.Node {
		if n.Type == html.ElementNode && n.Data == "nav" {
			for _, a := range n.Attr {
				if strings.HasSuffix(a.Key, "type") && strings.Contains(a.Val, "toc") {
					return n
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if found := findNav(c); found != nil {
				return found
			}
		}
		return nil
	}
	nav := findNav(root)
	if nav == nil {
		return nil
	}
	var walkList func(*html.Node, int) []model.TOCItem
	walkList = func(n *html.Node, level int) []model.TOCItem {
		var out []model.TOCItem
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.Data == "ol" || c.Data == "ul" {
				out = append(out, walkList(c, level)...)
			} else if c.Data == "li" {
				var item model.TOCItem
				item.Level = level
				for lc := c.FirstChild; lc != nil; lc = lc.NextSibling {
					if lc.Type == html.ElementNode && lc.Data == "a" {
						item.Title = collapseWS(nodeText(lc))
						href := attrVal(lc, "href")
						item.Target = href
						clean := stripFragment(href)
						if u, err := url.PathUnescape(clean); err == nil {
							clean = u
						}
						if navDir != "" && navDir != "." {
							clean = path.Clean(path.Join(navDir, clean))
						} else {
							clean = path.Clean(clean)
						}
						if ch, ok := hrefToChap[strings.ToLower(clean)]; ok {
							item.Chapter = ch
						}
					} else if lc.Type == html.ElementNode && (lc.Data == "ol" || lc.Data == "ul") {
						item.Children = append(item.Children, walkList(lc, level+1)...)
					}
				}
				if item.Title != "" {
					out = append(out, item)
				}
			}
		}
		return out
	}
	return walkList(nav, 1)
}

func applyTOCTitles(toc []model.TOCItem, chapters []Chapter) {
	for _, it := range toc {
		if it.Chapter >= 0 && it.Chapter < len(chapters) && chapters[it.Chapter].Title == "" {
			chapters[it.Chapter].Title = it.Title
		}
		if len(it.Children) > 0 {
			applyTOCTitles(it.Children, chapters)
		}
	}
}

type inlineStyle struct {
	bold, italic, code bool
	link               string
}

func parseChapterHTML(idx int, href string, data []byte) Chapter {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return Chapter{Index: idx, Href: href, Title: path.Base(href), LoadErr: err.Error()}
	}
	ch := Chapter{Index: idx, Href: href}

	// Find <title> in <head>
	var docTitle string
	var findHeadTitle func(*html.Node)
	findHeadTitle = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "title" {
			docTitle = collapseWS(nodeText(n))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			findHeadTitle(c)
		}
	}
	findHeadTitle(doc)

	body := findTag(doc, "body")
	if body == nil {
		body = doc
	}

	var plain strings.Builder
	var curBlock *Block

	flushBlock := func() {
		if curBlock == nil {
			return
		}
		if curBlock.Kind == BlockImage || curBlock.Kind == BlockHR {
			ch.Blocks = append(ch.Blocks, *curBlock)
			curBlock = nil
			return
		}
		var textBuf strings.Builder
		for _, sp := range curBlock.Spans {
			textBuf.WriteString(sp.Text)
		}
		curBlock.Text = strings.TrimSpace(textBuf.String())
		if curBlock.Text == "" && len(curBlock.AnchorIDs) == 0 {
			curBlock = nil
			return
		}
		if curBlock.Text != "" {
			if plain.Len() > 0 {
				plain.WriteByte('\n')
			}
			curBlock.CharStart = plain.Len()
			offset := curBlock.CharStart
			for i := range curBlock.Spans {
				curBlock.Spans[i].CharStart = offset
				curBlock.Spans[i].CharLen = len(curBlock.Spans[i].Text)
				plain.WriteString(curBlock.Spans[i].Text)
				offset += curBlock.Spans[i].CharLen
			}
			curBlock.CharEnd = plain.Len()
			if curBlock.Kind == BlockHeading && ch.Title == "" {
				ch.Title = curBlock.Text
			}
		}
		ch.Blocks = append(ch.Blocks, *curBlock)
		curBlock = nil
	}

	ensurePara := func() {
		if curBlock == nil {
			curBlock = &Block{Kind: BlockParagraph}
		}
	}

	appendSpan := func(txt string, st inlineStyle) {
		if txt == "" {
			return
		}
		ensurePara()
		// Normalize whitespace for non-code spans while preserving single spaces around inline boundaries.
		if !st.code && curBlock.Kind != BlockCode {
			txt = normalizeInlineWS(txt, len(curBlock.Spans) == 0)
			if txt == "" {
				return
			}
		}
		if n := len(curBlock.Spans); n > 0 {
			prev := &curBlock.Spans[n-1]
			if prev.Bold == st.bold && prev.Italic == st.italic && prev.Code == st.code && prev.Link == st.link {
				prev.Text += txt
				return
			}
		}
		curBlock.Spans = append(curBlock.Spans, Span{
			Text:   txt,
			Bold:   st.bold,
			Italic: st.italic,
			Code:   st.code,
			Link:   st.link,
		})
	}

	var walk func(*html.Node, inlineStyle, BlockKind, int)
	walk = func(n *html.Node, st inlineStyle, containerKind BlockKind, listDepth int) {
		switch n.Type {
		case html.TextNode:
			if strings.TrimSpace(n.Data) == "" && curBlock == nil {
				return
			}
			appendSpan(n.Data, st)
		case html.ElementNode:
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" || tag == "head" {
				return
			}
			idAttr := attrVal(n, "id")
			switch tag {
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flushBlock()
				lvl := int(tag[1] - '0')
				curBlock = &Block{Kind: BlockHeading, Level: lvl}
				if idAttr != "" {
					curBlock.AnchorIDs = append(curBlock.AnchorIDs, idAttr)
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, BlockHeading, listDepth)
				}
				flushBlock()
			case "p", "div", "section", "article":
				if tag == "p" || (curBlock != nil && len(curBlock.Spans) > 0) {
					flushBlock()
				}
				if tag == "p" {
					k := BlockParagraph
					if containerKind == BlockQuote {
						k = BlockQuote
					}
					curBlock = &Block{Kind: k}
				}
				if idAttr != "" && curBlock != nil {
					curBlock.AnchorIDs = append(curBlock.AnchorIDs, idAttr)
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, containerKind, listDepth)
				}
				if tag == "p" {
					flushBlock()
				}
			case "blockquote":
				flushBlock()
				curBlock = &Block{Kind: BlockQuote}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, BlockQuote, listDepth)
				}
				flushBlock()
			case "li":
				flushBlock()
				curBlock = &Block{Kind: BlockListItem, Level: max(1, listDepth)}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, BlockListItem, listDepth)
				}
				flushBlock()
			case "ul", "ol":
				flushBlock()
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, BlockListItem, listDepth+1)
				}
				flushBlock()
			case "pre":
				flushBlock()
				curBlock = &Block{Kind: BlockCode}
				codeSt := st
				codeSt.code = true
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, codeSt, BlockCode, listDepth)
				}
				flushBlock()
			case "hr":
				flushBlock()
				curBlock = &Block{Kind: BlockHR}
				flushBlock()
			case "br":
				appendSpan("\n", st)
			case "img":
				src := attrVal(n, "src")
				if src != "" {
					flushBlock()
					curBlock = &Block{
						Kind:      BlockImage,
						ImageHref: src,
						ImageAlt:  attrVal(n, "alt"),
					}
					flushBlock()
				}
			case "b", "strong":
				st.bold = true
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, containerKind, listDepth)
				}
			case "i", "em":
				st.italic = true
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, containerKind, listDepth)
				}
			case "code":
				st.code = true
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, containerKind, listDepth)
				}
			case "a":
				st.link = attrVal(n, "href")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, containerKind, listDepth)
				}
			default:
				if idAttr != "" && curBlock != nil {
					curBlock.AnchorIDs = append(curBlock.AnchorIDs, idAttr)
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, st, containerKind, listDepth)
				}
			}
		}
	}

	walk(body, inlineStyle{}, BlockParagraph, 0)
	flushBlock()

	ch.PlainText = plain.String()
	if ch.Title == "" {
		ch.Title = docTitle
	}
	return ch
}

func findTag(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := findTag(c, tag); f != nil {
			return f
		}
	}
	return nil
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func attrVal(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func stripFragment(href string) string {
	before, _, _ := strings.Cut(href, "#")
	return before
}

func collapseWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalizeInlineWS(s string, trimLead bool) string {
	var b strings.Builder
	prevSpace := trimLead
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		} else {
			b.WriteRune(r)
			prevSpace = false
		}
	}
	return b.String()
}

func snippetAround(s string, pos, matchLen int) string {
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
	return snip
}
