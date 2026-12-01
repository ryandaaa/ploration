package videoplayer

import (
	"image"
	"math"
)

// applyVideoPostProcess applies rotation (0/90/180/270) and picture EQ
// (brightness, contrast, saturation, gamma in [-100, 100]) to src, returning
// the processed RGBA image. When all parameters are neutral it returns src unchanged.
func applyVideoPostProcess(src *image.RGBA, rotate, brightness, contrast, saturation, gamma int) *image.RGBA {
	return applyVideoPostProcessInto(nil, src, rotate, brightness, contrast, saturation, gamma)
}

// applyVideoPostProcessInto writes the processed frame into dst (reusing its backing
// slice when dimensions match) to avoid per-frame allocations during playback.
func applyVideoPostProcessInto(dst, src *image.RGBA, rotate, brightness, contrast, saturation, gamma int) *image.RGBA {
	if src == nil {
		return nil
	}
	rotate = ((rotate % 360) + 360) % 360
	hasEQ := brightness != 0 || contrast != 0 || saturation != 0 || gamma != 0
	if rotate == 0 && !hasEQ {
		return src
	}

	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}

	dw, dh := sw, sh
	if rotate == 90 || rotate == 270 {
		dw, dh = sh, sw
	}
	if dst == nil || dst.Rect.Dx() != dw || dst.Rect.Dy() != dh {
		dst = image.NewRGBA(image.Rect(0, 0, dw, dh))
	}

	var lut [256]uint8
	useLUT := brightness != 0 || contrast != 0 || gamma != 0
	if useLUT {
		cFactor := float64(contrast+100) / 100.0
		bOffset := float64(brightness) / 140.0
		gPow := math.Pow(2.0, -float64(gamma)/100.0)
		for i := range 256 {
			v := float64(i) / 255.0
			if gamma != 0 {
				v = math.Pow(v, gPow)
			}
			if contrast != 0 {
				v = (v-0.5)*cFactor + 0.5
			}
			if brightness != 0 {
				v += bOffset
			}
			if v < 0 {
				v = 0
			} else if v > 1 {
				v = 1
			}
			lut[i] = uint8(v*255.0 + 0.5)
		}
	}

	useSat := saturation != 0
	satFixed := int32(((saturation + 100) * 256) / 100) // 256 == 1.0x
	srcPix := src.Pix
	dstPix := dst.Pix
	sStride := src.Stride
	dStride := dst.Stride

	for sy := range sh {
		sRow := sy * sStride
		for sx := range sw {
			si := sRow + sx*4
			r := srcPix[si]
			g := srcPix[si+1]
			b := srcPix[si+2]
			a := srcPix[si+3]

			if useLUT {
				r = lut[r]
				g = lut[g]
				b = lut[b]
			}
			if useSat {
				ri, gi, bi := int32(r), int32(g), int32(b)
				// Rec.709 integer luma scaled by 256
				luma := (54*ri + 183*gi + 19*bi) >> 8
				r = clampInt32(luma + (((ri - luma) * satFixed) >> 8))
				g = clampInt32(luma + (((gi - luma) * satFixed) >> 8))
				b = clampInt32(luma + (((bi - luma) * satFixed) >> 8))
			}

			var dx, dy int
			switch rotate {
			case 90:
				dx = sh - 1 - sy
				dy = sx
			case 180:
				dx = sw - 1 - sx
				dy = sh - 1 - sy
			case 270:
				dx = sy
				dy = sw - 1 - sx
			default:
				dx = sx
				dy = sy
			}
			di := dy*dStride + dx*4
			dstPix[di] = r
			dstPix[di+1] = g
			dstPix[di+2] = b
			dstPix[di+3] = a
		}
	}
	return dst
}

func clampInt32(v int32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}
