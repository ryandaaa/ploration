package explorer

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"

	"wannawave/internal/epub"
	"wannawave/internal/model"
	"wannawave/internal/pdf"
)

type ThumbCache struct {
	mu      sync.Mutex
	items   map[string]*image.RGBA
	pending map[string]bool
	failed  map[string]bool
	onReady func()
}

func NewThumbCache(onReady func()) *ThumbCache {
	return &ThumbCache{
		items:   make(map[string]*image.RGBA),
		pending: make(map[string]bool),
		failed:  make(map[string]bool),
		onReady: onReady,
	}
}

func (tc *ThumbCache) Get(path string, maxSize int) *image.RGBA {
	if path == "" {
		return nil
	}
	key := fmt.Sprintf("%s#%d", path, maxSize)
	tc.mu.Lock()
	if img, ok := tc.items[key]; ok {
		tc.mu.Unlock()
		return img
	}
	if tc.pending[key] || tc.failed[key] {
		tc.mu.Unlock()
		return nil
	}
	tc.pending[key] = true
	tc.mu.Unlock()

	go tc.build(key, path, maxSize)
	return nil
}

func (tc *ThumbCache) Invalidate(path string) {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	for k := range tc.items {
		if strings.HasPrefix(k, path+"#") {
			delete(tc.items, k)
		}
	}
	for k := range tc.failed {
		if strings.HasPrefix(k, path+"#") {
			delete(tc.failed, k)
		}
	}
}

func (tc *ThumbCache) build(key, path string, maxSize int) {
	img := loadThumb(path, maxSize)
	tc.mu.Lock()
	delete(tc.pending, key)
	if img != nil {
		tc.items[key] = img
	} else {
		tc.failed[key] = true
	}
	tc.mu.Unlock()
	if img != nil && tc.onReady != nil {
		tc.onReady()
	}
}

func loadThumb(path string, maxSize int) *image.RGBA {
	if maxSize <= 0 {
		maxSize = 128
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case isImageExt(ext):
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		src, _, err := image.Decode(f)
		if err != nil {
			return nil
		}
		return scaleThumb(src, maxSize)
	case model.MediaTypeForExt(path) == model.MediaPDF:
		doc, err := pdf.Open(path, "")
		if err != nil {
			return nil
		}
		defer doc.Close()
		rgba, err := doc.RenderPage(0, maxSize)
		if err != nil {
			return nil
		}
		return scaleThumb(rgba, maxSize)
	case model.MediaTypeForExt(path) == model.MediaEPUB:
		book, err := epub.Open(path)
		if err != nil || len(book.CoverData) == 0 {
			return nil
		}
		src, _, err := image.Decode(bytes.NewReader(book.CoverData))
		if err != nil {
			return nil
		}
		return scaleThumb(src, maxSize)
	}
	return nil
}

func scaleThumb(src image.Image, maxSize int) *image.RGBA {
	if src == nil {
		return nil
	}
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	nw, nh := w, h
	if w >= h && w > maxSize {
		nw = maxSize
		nh = max(h*maxSize/w, 1)
	} else if h > w && h > maxSize {
		nh = maxSize
		nw = max(w*maxSize/h, 1)
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	if nw == w && nh == h {
		draw.Draw(dst, dst.Bounds(), src, sb.Min, draw.Src)
		return dst
	}
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, sb, draw.Over, nil)
	return dst
}
