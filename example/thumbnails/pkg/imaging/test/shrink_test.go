package imaging_test

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"

	"github.com/yourorg/thumbnails/pkg/imaging"
)

func TestShrinkAverages(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 6, 4))
	for y := range 4 {
		for x := range 6 {
			v := uint8(0)
			if x >= 3 {
				v = 255
			}
			src.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	// A sub-image whose bounds do not start at zero: x 1-5, y 1-3.
	sub := src.SubImage(image.Rect(1, 1, 5, 3))
	got, err := imaging.Shrink(t.Context(), sub, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	left, right := got.RGBAAt(0, 0), got.RGBAAt(1, 0)
	if left != (color.RGBA{0, 0, 0, 255}) || right != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("left %v, right %v", left, right)
	}
	if mid, _ := imaging.Shrink(t.Context(), sub, 1, 1); mid.RGBAAt(0, 0) != (color.RGBA{128, 128, 128, 255}) {
		t.Fatalf("average of 4 black and 4 white pixels: %v", mid.RGBAAt(0, 0))
	}
}

func TestShrinkStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := imaging.Shrink(
		ctx,
		image.NewRGBA(image.Rect(0, 0, 100, 100)),
		10,
		10,
	); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("got %v", err)
	}
}
