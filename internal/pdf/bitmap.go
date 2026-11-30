package pdf

import (
	"image"
	"unsafe"
)

func copyBGRAToRGBA(ptr *byte, stride, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if ptr == nil || w <= 0 || h <= 0 || stride < w*4 {
		return img
	}
	src := unsafe.Slice(ptr, stride*h)
	for y := 0; y < h; y++ {
		srcRow := src[y*stride : y*stride+w*4]
		dstRow := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w*4; x += 4 {
			dstRow[x+0] = srcRow[x+2] // R <- B
			dstRow[x+1] = srcRow[x+1] // G <- G
			dstRow[x+2] = srcRow[x+0] // B <- R
			dstRow[x+3] = srcRow[x+3] // A <- A
		}
	}
	return img
}
