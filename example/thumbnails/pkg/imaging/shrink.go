// Package imaging holds image operations that know nothing about thumbnails.
package imaging

import (
	"context"
	"image"
	"image/draw"
)

// Shrink scales src down to w x h, which must not exceed its size. Each
// target pixel is the average of the source pixels under it, so fine detail
// blurs instead of turning into noise. One band of source rows is converted
// at a time, so the extra memory is one band, and ctx is checked between
// bands, because a large image takes a while.
func Shrink(ctx context.Context, src image.Image, w, h int) (*image.RGBA, error) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	band := image.NewRGBA(image.Rect(0, 0, sw, (sh+h-1)/h)) // the most source rows under one target row
	for y := range h {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		y0, y1 := span(y, shrinkSizes{source: sh, target: h})
		rows := y1 - y0
		draw.Draw(band, image.Rect(0, 0, sw, rows), src, image.Pt(sb.Min.X, sb.Min.Y+y0), draw.Src)
		for x := range w {
			x0, x1 := span(x, shrinkSizes{source: sw, target: w})
			var sum [4]uint64
			for row := range rows {
				p := band.Pix[row*band.Stride+x0*4 : row*band.Stride+x1*4]
				for i := 0; i < len(p); i += 4 {
					sum[0] += uint64(p[i])
					sum[1] += uint64(p[i+1])
					sum[2] += uint64(p[i+2])
					sum[3] += uint64(p[i+3])
				}
			}
			n := uint64((x1 - x0) * rows) //nolint:gosec // both factors are positive
			o := dst.PixOffset(x, y)
			for c := range sum {
				dst.Pix[o+c] = uint8((sum[c] + n/2) / n) //nolint:gosec // the average of bytes fits in a byte
			}
		}
	}
	return dst, nil
}

// span returns the source range [lo, hi) under one target pixel. Each range
// holds at least one pixel, because a thumbnail never has more pixels than its
// source.
func span(target int, sizes shrinkSizes) (lo, hi int) {
	n, m := int64(sizes.source), int64(sizes.target)
	return int(int64(target) * n / m), int(int64(target+1) * n / m)
}

type shrinkSizes struct{ source, target int }
