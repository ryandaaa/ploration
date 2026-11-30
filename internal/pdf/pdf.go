package pdf

import (
	"container/list"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/ebitengine/purego"

	"wannawave/internal/model"
)

var (
	ErrLibraryMissing   = errors.New("pdf: libpdfium shared library not found")
	ErrPasswordRequired = errors.New("pdf: document is password-protected")
	ErrCorruptPDF       = errors.New("pdf: invalid or corrupt PDF document")
	ErrInvalidPage      = errors.New("pdf: page index out of range")
)

const (
	fpdfErrPassword = 4
	fpdfAnnot       = 0x01
	fpdfLCDText     = 0x02
)

type pdfiumAPI struct {
	initLibrary            func()
	loadMemDocument        func(buf *byte, size int32, password *byte) uintptr
	closeDocument          func(doc uintptr)
	getPageCount           func(doc uintptr) int32
	loadPage               func(doc uintptr, pageIndex int32) uintptr
	closePage              func(page uintptr)
	getPageWidth           func(page uintptr) float64
	getPageHeight          func(page uintptr) float64
	bitmapCreate           func(width, height, alpha int32) uintptr
	bitmapFillRect         func(bitmap uintptr, left, top, width, height int32, color uint32) int32
	bitmapGetBuffer        func(bitmap uintptr) *byte
	bitmapGetStride        func(bitmap uintptr) int32
	bitmapDestroy          func(bitmap uintptr)
	renderPageBitmap       func(bitmap, page uintptr, startX, startY, sizeX, sizeY, rotate, flags int32)
	textLoadPage           func(page uintptr) uintptr
	textClosePage          func(textPage uintptr)
	textCountChars         func(textPage uintptr) int32
	textGetUnicode         func(textPage uintptr, index int32) uint32
	textCountRects         func(textPage uintptr, startIndex, count int32) int32
	textGetRect            func(textPage uintptr, rectIndex int32, left, top, right, bottom *float64) int32
	textFindStart          func(textPage uintptr, findWhat *uint16, flags uint32, startIndex int32) uintptr
	textFindNext           func(handle uintptr) int32
	textFindClose          func(handle uintptr)
	textGetSchResultIndex  func(handle uintptr) int32
	textGetSchCount        func(handle uintptr) int32
	textGetCharIndexAtPos  func(textPage uintptr, x, y, xTol, yTol float64) int32
	bookmarkGetFirstChild  func(doc, bookmark uintptr) uintptr
	bookmarkGetNextSibling func(doc, bookmark uintptr) uintptr
	bookmarkGetTitle       func(bookmark uintptr, buf *uint16, buflen uint32) uint32
	bookmarkGetDest        func(doc, bookmark uintptr) uintptr
	destGetDestPageIndex   func(doc, dest uintptr) int32
	getLastError           func() uint32
}

var (
	pdfMu     sync.Mutex
	apiOnce   sync.Once
	api       *pdfiumAPI
	apiErr    error
)

func candidatePaths() []string {
	var paths []string
	if custom := strings.TrimSpace(os.Getenv("WANNAWAVE_PDFIUM_PATH")); custom != "" {
		paths = append(paths, custom)
	}
	var names []string
	switch runtime.GOOS {
	case "darwin":
		names = []string{"libpdfium.dylib"}
	case "windows":
		names = []string{"pdfium.dll"}
	default:
		names = []string{"libpdfium.so"}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, n := range names {
			paths = append(paths, filepath.Join(dir, n))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, n := range names {
			paths = append(paths, filepath.Join(home, ".local", "lib", n))
		}
	}
	for _, n := range names {
		paths = append(paths,
			filepath.Join("/usr/local/lib", n),
			filepath.Join("/usr/lib", n),
			n,
		)
	}
	return paths
}

func loadAPI() (*pdfiumAPI, error) {
	apiOnce.Do(func() {
		var lib uintptr
		var lastErr error
		for _, p := range candidatePaths() {
			if p == "" {
				continue
			}
			h, err := openSharedLib(p)
			if err == nil && h != 0 {
				lib = h
				break
			}
			lastErr = err
		}
		if lib == 0 {
			apiErr = fmt.Errorf("%w (%v)", ErrLibraryMissing, lastErr)
			return
		}
		a := &pdfiumAPI{}
		purego.RegisterLibFunc(&a.initLibrary, lib, "FPDF_InitLibrary")
		purego.RegisterLibFunc(&a.loadMemDocument, lib, "FPDF_LoadMemDocument")
		purego.RegisterLibFunc(&a.closeDocument, lib, "FPDF_CloseDocument")
		purego.RegisterLibFunc(&a.getPageCount, lib, "FPDF_GetPageCount")
		purego.RegisterLibFunc(&a.loadPage, lib, "FPDF_LoadPage")
		purego.RegisterLibFunc(&a.closePage, lib, "FPDF_ClosePage")
		purego.RegisterLibFunc(&a.getPageWidth, lib, "FPDF_GetPageWidth")
		purego.RegisterLibFunc(&a.getPageHeight, lib, "FPDF_GetPageHeight")
		purego.RegisterLibFunc(&a.bitmapCreate, lib, "FPDFBitmap_Create")
		purego.RegisterLibFunc(&a.bitmapFillRect, lib, "FPDFBitmap_FillRect")
		purego.RegisterLibFunc(&a.bitmapGetBuffer, lib, "FPDFBitmap_GetBuffer")
		purego.RegisterLibFunc(&a.bitmapGetStride, lib, "FPDFBitmap_GetStride")
		purego.RegisterLibFunc(&a.bitmapDestroy, lib, "FPDFBitmap_Destroy")
		purego.RegisterLibFunc(&a.renderPageBitmap, lib, "FPDF_RenderPageBitmap")
		purego.RegisterLibFunc(&a.textLoadPage, lib, "FPDFText_LoadPage")
		purego.RegisterLibFunc(&a.textClosePage, lib, "FPDFText_ClosePage")
		purego.RegisterLibFunc(&a.textCountChars, lib, "FPDFText_CountChars")
		purego.RegisterLibFunc(&a.textGetUnicode, lib, "FPDFText_GetUnicode")
		purego.RegisterLibFunc(&a.textCountRects, lib, "FPDFText_CountRects")
		purego.RegisterLibFunc(&a.textGetRect, lib, "FPDFText_GetRect")
		purego.RegisterLibFunc(&a.textFindStart, lib, "FPDFText_FindStart")
		purego.RegisterLibFunc(&a.textFindNext, lib, "FPDFText_FindNext")
		purego.RegisterLibFunc(&a.textFindClose, lib, "FPDFText_FindClose")
		purego.RegisterLibFunc(&a.textGetSchResultIndex, lib, "FPDFText_GetSchResultIndex")
		purego.RegisterLibFunc(&a.textGetSchCount, lib, "FPDFText_GetSchCount")
		purego.RegisterLibFunc(&a.textGetCharIndexAtPos, lib, "FPDFText_GetCharIndexAtPos")
		purego.RegisterLibFunc(&a.bookmarkGetFirstChild, lib, "FPDFBookmark_GetFirstChild")
		purego.RegisterLibFunc(&a.bookmarkGetNextSibling, lib, "FPDFBookmark_GetNextSibling")
		purego.RegisterLibFunc(&a.bookmarkGetTitle, lib, "FPDFBookmark_GetTitle")
		purego.RegisterLibFunc(&a.bookmarkGetDest, lib, "FPDFBookmark_GetDest")
		purego.RegisterLibFunc(&a.destGetDestPageIndex, lib, "FPDFDest_GetDestPageIndex")
		purego.RegisterLibFunc(&a.getLastError, lib, "FPDF_GetLastError")

		pdfMu.Lock()
		a.initLibrary()
		pdfMu.Unlock()
		api = a
	})
	return api, apiErr
}

type cacheKey struct {
	page  int
	width int
}

type cacheEntry struct {
	key cacheKey
	img *image.RGBA
}

type Document struct {
	Path      string
	Title     string
	PageCount int
	TOC       []model.TOCItem

	api  *pdfiumAPI
	data []byte // kept alive for FPDF_LoadMemDocument
	doc  uintptr

	cacheMu sync.Mutex
	cache   map[cacheKey]*list.Element
	lru     *list.List
	maxCap  int
}

func Open(filePath, password string) (*Document, error) {
	mt, err := model.DetectMediaType(filePath)
	if err != nil {
		return nil, err
	}
	if mt != model.MediaPDF {
		return nil, fmt.Errorf("%w: expected PDF, got %s", model.ErrUnsupportedFormat, mt.Label())
	}
	a, err := loadAPI()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, model.ErrEmptyFile
	}

	var pwPtr *byte
	if password != "" {
		b := append([]byte(password), 0)
		pwPtr = &b[0]
	}

	pdfMu.Lock()
	doc := a.loadMemDocument(&data[0], int32(len(data)), pwPtr)
	lastErr := uint32(0)
	if doc == 0 {
		lastErr = a.getLastError()
	}
	var count int
	var toc []model.TOCItem
	if doc != 0 {
		count = int(a.getPageCount(doc))
		if count <= 0 {
			a.closeDocument(doc)
			pdfMu.Unlock()
			return nil, fmt.Errorf("%w: document has 0 pages", ErrCorruptPDF)
		}
		toc = readOutlineLocked(a, doc)
	}
	pdfMu.Unlock()

	if doc == 0 {
		if lastErr == fpdfErrPassword {
			return nil, ErrPasswordRequired
		}
		return nil, fmt.Errorf("%w (code %d)", ErrCorruptPDF, lastErr)
	}

	title := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	return &Document{
		Path:      filePath,
		Title:     title,
		PageCount: count,
		TOC:       toc,
		api:       a,
		data:      data,
		doc:       doc,
		cache:     make(map[cacheKey]*list.Element),
		lru:       list.New(),
		maxCap:    16,
	}, nil
}

func (d *Document) Close() {
	if d == nil {
		return
	}
	pdfMu.Lock()
	if d.doc != 0 {
		d.api.closeDocument(d.doc)
		d.doc = 0
	}
	pdfMu.Unlock()
	d.cacheMu.Lock()
	d.cache = nil
	d.lru = nil
	d.cacheMu.Unlock()
	d.data = nil
}

func (d *Document) PageSize(pageIdx int) (w, h float64, err error) {
	if d == nil || d.doc == 0 {
		return 0, 0, ErrCorruptPDF
	}
	if pageIdx < 0 || pageIdx >= d.PageCount {
		return 0, 0, fmt.Errorf("%w: %d", ErrInvalidPage, pageIdx)
	}
	pdfMu.Lock()
	defer pdfMu.Unlock()
	if d.doc == 0 {
		return 0, 0, ErrCorruptPDF
	}
	p := d.api.loadPage(d.doc, int32(pageIdx))
	if p == 0 {
		return 0, 0, fmt.Errorf("%w: failed to load page %d", ErrCorruptPDF, pageIdx)
	}
	defer d.api.closePage(p)
	return d.api.getPageWidth(p), d.api.getPageHeight(p), nil
}

func (d *Document) RenderPage(pageIdx, targetWidth int) (*image.RGBA, error) {
	if d == nil || d.doc == 0 {
		return nil, ErrCorruptPDF
	}
	if pageIdx < 0 || pageIdx >= d.PageCount {
		return nil, fmt.Errorf("%w: %d", ErrInvalidPage, pageIdx)
	}
	if targetWidth < 64 {
		targetWidth = 64
	}
	if targetWidth > 4096 {
		targetWidth = 4096
	}

	key := cacheKey{page: pageIdx, width: targetWidth}
	d.cacheMu.Lock()
	if el, ok := d.cache[key]; ok {
		d.lru.MoveToFront(el)
		img := el.Value.(*cacheEntry).img
		d.cacheMu.Unlock()
		return img, nil
	}
	d.cacheMu.Unlock()

	pdfMu.Lock()
	if d.doc == 0 {
		pdfMu.Unlock()
		return nil, ErrCorruptPDF
	}
	page := d.api.loadPage(d.doc, int32(pageIdx))
	if page == 0 {
		pdfMu.Unlock()
		return nil, fmt.Errorf("%w: failed to load page %d", ErrCorruptPDF, pageIdx)
	}
	pw := d.api.getPageWidth(page)
	ph := d.api.getPageHeight(page)
	if pw <= 0 || ph <= 0 {
		d.api.closePage(page)
		pdfMu.Unlock()
		return nil, fmt.Errorf("%w: invalid page dimensions", ErrCorruptPDF)
	}
	w := targetWidth
	h := max(1, int(float64(w)*ph/pw+0.5))

	bmp := d.api.bitmapCreate(int32(w), int32(h), 1)
	if bmp == 0 {
		d.api.closePage(page)
		pdfMu.Unlock()
		return nil, errors.New("pdf: failed to allocate bitmap")
	}
	d.api.bitmapFillRect(bmp, 0, 0, int32(w), int32(h), 0xFFFFFFFF)
	d.api.renderPageBitmap(bmp, page, 0, 0, int32(w), int32(h), 0, fpdfAnnot|fpdfLCDText)

	bufPtr := d.api.bitmapGetBuffer(bmp)
	stride := int(d.api.bitmapGetStride(bmp))
	img := copyBGRAToRGBA(bufPtr, stride, w, h)

	d.api.bitmapDestroy(bmp)
	d.api.closePage(page)
	pdfMu.Unlock()

	d.cacheMu.Lock()
	if d.cache != nil {
		el := d.lru.PushFront(&cacheEntry{key: key, img: img})
		d.cache[key] = el
		for d.lru.Len() > d.maxCap {
			back := d.lru.Back()
			if back != nil {
				d.lru.Remove(back)
				delete(d.cache, back.Value.(*cacheEntry).key)
			}
		}
	}
	d.cacheMu.Unlock()
	return img, nil
}

func (d *Document) ExtractPageText(pageIdx int) (string, error) {
	if d == nil || d.doc == 0 {
		return "", ErrCorruptPDF
	}
	if pageIdx < 0 || pageIdx >= d.PageCount {
		return "", fmt.Errorf("%w: %d", ErrInvalidPage, pageIdx)
	}
	pdfMu.Lock()
	defer pdfMu.Unlock()
	if d.doc == 0 {
		return "", ErrCorruptPDF
	}
	page := d.api.loadPage(d.doc, int32(pageIdx))
	if page == 0 {
		return "", fmt.Errorf("%w: page %d", ErrCorruptPDF, pageIdx)
	}
	defer d.api.closePage(page)
	tp := d.api.textLoadPage(page)
	if tp == 0 {
		return "", nil
	}
	defer d.api.textClosePage(tp)
	return extractTextLocked(d.api, tp, 0, int(d.api.textCountChars(tp))), nil
}

func (d *Document) TextRange(pageIdx, charStart, charLen int) (string, []model.HighlightRect, error) {
	if d == nil || d.doc == 0 {
		return "", nil, ErrCorruptPDF
	}
	if pageIdx < 0 || pageIdx >= d.PageCount {
		return "", nil, fmt.Errorf("%w: %d", ErrInvalidPage, pageIdx)
	}
	pdfMu.Lock()
	defer pdfMu.Unlock()
	if d.doc == 0 {
		return "", nil, ErrCorruptPDF
	}
	page := d.api.loadPage(d.doc, int32(pageIdx))
	if page == 0 {
		return "", nil, fmt.Errorf("%w: page %d", ErrCorruptPDF, pageIdx)
	}
	defer d.api.closePage(page)
	pw := d.api.getPageWidth(page)
	ph := d.api.getPageHeight(page)
	tp := d.api.textLoadPage(page)
	if tp == 0 {
		return "", nil, nil
	}
	defer d.api.textClosePage(tp)
	total := int(d.api.textCountChars(tp))
	if charStart < 0 || charStart >= total || charLen <= 0 {
		return "", nil, nil
	}
	if charStart+charLen > total {
		charLen = total - charStart
	}
	quote := extractTextLocked(d.api, tp, charStart, charLen)
	rects := rectsForRangeLocked(d.api, tp, pw, ph, charStart, charLen)
	return quote, rects, nil
}

// CharRangeAtNormalized picks the word or line span around a normalized [0..1] click point.
func (d *Document) CharRangeAtNormalized(pageIdx int, nx, ny float64) (charStart, charLen int, quote string, rects []model.HighlightRect, ok bool) {
	if d == nil || d.doc == 0 || pageIdx < 0 || pageIdx >= d.PageCount {
		return 0, 0, "", nil, false
	}
	pdfMu.Lock()
	defer pdfMu.Unlock()
	if d.doc == 0 {
		return 0, 0, "", nil, false
	}
	page := d.api.loadPage(d.doc, int32(pageIdx))
	if page == 0 {
		return 0, 0, "", nil, false
	}
	defer d.api.closePage(page)
	pw := d.api.getPageWidth(page)
	ph := d.api.getPageHeight(page)
	if pw <= 0 || ph <= 0 {
		return 0, 0, "", nil, false
	}
	tp := d.api.textLoadPage(page)
	if tp == 0 {
		return 0, 0, "", nil, false
	}
	defer d.api.textClosePage(tp)

	// Convert normalized top-left UI coordinates to bottom-left PDF points.
	pdfX := nx * pw
	pdfY := (1 - ny) * ph
	idx := int(d.api.textGetCharIndexAtPos(tp, pdfX, pdfY, 12, 12))
	total := int(d.api.textCountChars(tp))
	if idx < 0 || idx >= total {
		return 0, 0, "", nil, false
	}

	// Expand outward to select a full sentence/phrase up to line breaks or ~80 chars.
	isBreak := func(r rune) bool {
		return r == '\n' || r == '\r' || r == '.' || r == '!' || r == '?'
	}
	start := idx
	for start > 0 && idx-start < 60 {
		r := rune(d.api.textGetUnicode(tp, int32(start-1)))
		if isBreak(r) {
			break
		}
		start--
	}
	end := idx + 1
	for end < total && end-idx < 60 {
		r := rune(d.api.textGetUnicode(tp, int32(end)))
		if isBreak(r) {
			break
		}
		end++
	}
	for start < end && isSpaceRune(rune(d.api.textGetUnicode(tp, int32(start)))) {
		start++
	}
	for end > start && isSpaceRune(rune(d.api.textGetUnicode(tp, int32(end-1)))) {
		end--
	}
	if end <= start {
		return 0, 0, "", nil, false
	}
	length := end - start
	quote = strings.TrimSpace(extractTextLocked(d.api, tp, start, length))
	if quote == "" {
		return 0, 0, "", nil, false
	}
	rects = rectsForRangeLocked(d.api, tp, pw, ph, start, length)
	return start, length, quote, rects, len(rects) > 0
}

func (d *Document) Search(query string) ([]model.SearchMatch, error) {
	q := strings.TrimSpace(query)
	if d == nil || d.doc == 0 {
		return nil, ErrCorruptPDF
	}
	if q == "" {
		return nil, nil
	}
	u16 := append(utf16.Encode([]rune(q)), 0)

	pdfMu.Lock()
	defer pdfMu.Unlock()
	if d.doc == 0 {
		return nil, ErrCorruptPDF
	}

	var matches []model.SearchMatch
	for pageIdx := 0; pageIdx < d.PageCount; pageIdx++ {
		page := d.api.loadPage(d.doc, int32(pageIdx))
		if page == 0 {
			continue
		}
		pw := d.api.getPageWidth(page)
		ph := d.api.getPageHeight(page)
		tp := d.api.textLoadPage(page)
		if tp != 0 {
			total := int(d.api.textCountChars(tp))
			sh := d.api.textFindStart(tp, &u16[0], 0, 0)
			if sh != 0 {
				for d.api.textFindNext(sh) != 0 {
					start := int(d.api.textGetSchResultIndex(sh))
					cnt := int(d.api.textGetSchCount(sh))
					if start >= 0 && cnt > 0 {
						ctxStart := max(0, start-18)
						ctxLen := min(total-ctxStart, cnt+36)
						snip := strings.ReplaceAll(strings.TrimSpace(extractTextLocked(d.api, tp, ctxStart, ctxLen)), "\n", " ")
						rects := rectsForRangeLocked(d.api, tp, pw, ph, start, cnt)
						matches = append(matches, model.SearchMatch{
							Page:      pageIdx,
							CharStart: start,
							CharLen:   cnt,
							Snippet:   snip,
							Rects:     rects,
						})
						if len(matches) >= 250 {
							break
						}
					}
				}
				d.api.textFindClose(sh)
			}
			d.api.textClosePage(tp)
		}
		d.api.closePage(page)
		if len(matches) >= 250 {
			break
		}
	}
	return matches, nil
}

func extractTextLocked(a *pdfiumAPI, tp uintptr, start, count int) string {
	total := int(a.textCountChars(tp))
	if start < 0 {
		start = 0
	}
	if start >= total || count <= 0 {
		return ""
	}
	end := min(total, start+count)
	var b strings.Builder
	b.Grow(end - start)
	for i := start; i < end; i++ {
		u := a.textGetUnicode(tp, int32(i))
		if u == 0 {
			continue
		}
		b.WriteRune(rune(u))
	}
	return b.String()
}

func rectsForRangeLocked(a *pdfiumAPI, tp uintptr, pw, ph float64, start, count int) []model.HighlightRect {
	if pw <= 0 || ph <= 0 || count <= 0 {
		return nil
	}
	n := int(a.textCountRects(tp, int32(start), int32(count)))
	if n <= 0 {
		return nil
	}
	rects := make([]model.HighlightRect, 0, n)
	for i := 0; i < n; i++ {
		var l, t, r, b float64
		if a.textGetRect(tp, int32(i), &l, &t, &r, &b) == 0 {
			continue
		}
		nx := clamp01(l / pw)
		ny := clamp01((ph - t) / ph)
		nw := clamp01((r - l) / pw)
		nh := clamp01((t - b) / ph)
		if nw > 0 && nh > 0 {
			rects = append(rects, model.HighlightRect{X: nx, Y: ny, W: nw, H: nh})
		}
	}
	return rects
}

func readOutlineLocked(a *pdfiumAPI, doc uintptr) []model.TOCItem {
	var walk func(parent uintptr, level int) []model.TOCItem
	walk = func(parent uintptr, level int) []model.TOCItem {
		var out []model.TOCItem
		for bm := a.bookmarkGetFirstChild(doc, parent); bm != 0; bm = a.bookmarkGetNextSibling(doc, bm) {
			title := bookmarkTitleLocked(a, bm)
			pageIdx := 0
			if dest := a.bookmarkGetDest(doc, bm); dest != 0 {
				if p := int(a.destGetDestPageIndex(doc, dest)); p >= 0 {
					pageIdx = p
				}
			}
			item := model.TOCItem{
				Title:    title,
				Level:    level,
				Page:     pageIdx,
				Children: walk(bm, level+1),
			}
			if item.Title != "" {
				out = append(out, item)
			}
		}
		return out
	}
	return walk(0, 1)
}

func bookmarkTitleLocked(a *pdfiumAPI, bm uintptr) string {
	bytesNeeded := a.bookmarkGetTitle(bm, nil, 0)
	if bytesNeeded <= 2 {
		return ""
	}
	buf := make([]uint16, bytesNeeded/2+1)
	written := a.bookmarkGetTitle(bm, &buf[0], uint32(len(buf)*2))
	if written <= 2 {
		return ""
	}
	n := int(written/2) - 1
	if n < 0 {
		n = 0
	}
	return strings.TrimSpace(string(utf16.Decode(buf[:n])))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func isSpaceRune(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}
