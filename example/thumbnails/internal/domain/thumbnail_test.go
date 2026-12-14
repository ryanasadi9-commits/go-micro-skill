package domain

import (
	"errors"
	"testing"
)

func TestNewBox(t *testing.T) {
	tests := []struct {
		w, h int
		ok   bool
	}{
		{1, 1, true}, {MaxEdge, MaxEdge, true}, {0, 10, false}, {10, 0, false},
		{-1, 10, false}, {MaxEdge + 1, 10, false}, {10, MaxEdge + 1, false},
	}
	for _, tt := range tests {
		_, err := NewBox(tt.w, tt.h)
		if ok := err == nil; ok != tt.ok || (!ok && !errors.Is(err, ErrInvalidSize)) {
			t.Errorf("NewBox(%d, %d) = %v", tt.w, tt.h, err)
		}
	}
}

func TestFit(t *testing.T) {
	tests := []struct {
		name         string
		box          Box
		iw, ih       int
		wantW, wantH int
	}{
		{"landscape", Box{100, 100}, 400, 200, 100, 50},
		{"portrait", Box{100, 100}, 300, 600, 50, 100},
		{"wide box", Box{300, 100}, 400, 400, 100, 100},
		{"rounds to nearest", Box{100, 100}, 300, 200, 100, 67},
		{"never enlarges", Box{100, 100}, 20, 10, 20, 10},
		{"one side fits already", Box{100, 100}, 50, 400, 13, 100},
		{"at least one pixel", Box{100, 100}, 16_000_000, 1, 100, 1},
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
		{MaxPixels, 1, nil},
		{MaxPixels + 1, 1, ErrImageTooLarge},
		{4001, 4000, ErrImageTooLarge},
		{1 << 31, 1 << 31, ErrImageTooLarge}, // the product needs 62 bits
		{0, 100, ErrCorruptImage},
	}
	for _, tt := range tests {
		if err := CheckImageSize(tt.w, tt.h); !errors.Is(err, tt.want) {
			t.Errorf("CheckImageSize(%d, %d) = %v, want %v", tt.w, tt.h, err, tt.want)
		}
	}
}

func TestParseFormat(t *testing.T) {
	for name, want := range map[string]Format{"png": PNG, "jpeg": JPEG} {
		if f, err := ParseFormat(name); err != nil || f != want {
			t.Errorf("ParseFormat(%q) = %v, %v", name, f, err)
		}
	}
	if _, err := ParseFormat("gif"); !errors.Is(err, ErrUnsupportedImage) {
		t.Errorf("gif: %v", err)
	}
}
