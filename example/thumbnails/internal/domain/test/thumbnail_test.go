package domain_test

import (
	"errors"
	"testing"

	"github.com/yourorg/thumbnails/internal/domain"
)

func TestNewBox(t *testing.T) {
	tests := []struct {
		w, h int
		ok   bool
	}{
		{1, 1, true}, {domain.MaxEdge, domain.MaxEdge, true}, {0, 10, false}, {10, 0, false},
		{-1, 10, false}, {domain.MaxEdge + 1, 10, false}, {10, domain.MaxEdge + 1, false},
	}
	for _, tt := range tests {
		_, err := domain.NewBox(tt.w, tt.h)
		if ok := err == nil; ok != tt.ok || (!ok && !errors.Is(err, domain.ErrInvalidSize)) {
			t.Errorf("NewBox(%d, %d) = %v", tt.w, tt.h, err)
		}
	}
}

func TestFit(t *testing.T) {
	tests := []struct {
		name         string
		box          domain.Box
		iw, ih       int
		wantW, wantH int
	}{
		{"landscape", domain.Box{Width: 100, Height: 100}, 400, 200, 100, 50},
		{"portrait", domain.Box{Width: 100, Height: 100}, 300, 600, 50, 100},
		{"wide box", domain.Box{Width: 300, Height: 100}, 400, 400, 100, 100},
		{"rounds to nearest", domain.Box{Width: 100, Height: 100}, 300, 200, 100, 67},
		{"never enlarges", domain.Box{Width: 100, Height: 100}, 20, 10, 20, 10},
		{"one side fits already", domain.Box{Width: 100, Height: 100}, 50, 400, 13, 100},
		{"at least one pixel", domain.Box{Width: 100, Height: 100}, 16_000_000, 1, 100, 1},
	}
	for _, tt := range tests {
		if w, h := tt.box.Fit(tt.iw, tt.ih); w != tt.wantW || h != tt.wantH {
			t.Errorf("%s: Fit(%d, %d) = %d x %d, want %d x %d", tt.name, tt.iw, tt.ih, w, h, tt.wantW, tt.wantH)
		}
	}
}

func TestCheckImageSize(t *testing.T) {
	tests := []struct {
		w, h int
		want error
	}{
		{4000, 4000, nil},
		{domain.MaxPixels, 1, nil},
		{domain.MaxPixels + 1, 1, domain.ErrImageTooLarge},
		{4001, 4000, domain.ErrImageTooLarge},
		{1 << 31, 1 << 31, domain.ErrImageTooLarge}, // the product needs 62 bits
		{0, 100, domain.ErrCorruptImage},
	}
	for _, tt := range tests {
		if err := domain.CheckImageSize(tt.w, tt.h); !errors.Is(err, tt.want) {
			t.Errorf("CheckImageSize(%d, %d) = %v, want %v", tt.w, tt.h, err, tt.want)
		}
	}
}

func TestParseFormat(t *testing.T) {
	for name, want := range map[string]domain.Format{"png": domain.PNG, "jpeg": domain.JPEG} {
		if f, err := domain.ParseFormat(name); err != nil || f != want {
			t.Errorf("ParseFormat(%q) = %v, %v", name, f, err)
		}
	}
	if _, err := domain.ParseFormat("gif"); !errors.Is(err, domain.ErrUnsupportedImage) {
		t.Errorf("gif: %v", err)
	}
}
