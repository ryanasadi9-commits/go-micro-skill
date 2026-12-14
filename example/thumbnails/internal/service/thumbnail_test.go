package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yourorg/thumbnails/internal/domain"
	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
)

func sample(t *testing.T, f domain.Format, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	var err error
	switch f {
	case domain.PNG:
		err = png.Encode(&buf, img)
	case domain.JPEG:
		err = jpeg.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pngHeader is a PNG that declares a width x height image and holds no
// pixels: the start of a decompression bomb.
func pngHeader(width, height uint32) []byte {
	ihdr := binary.BigEndian.AppendUint32(nil, width)
	ihdr = binary.BigEndian.AppendUint32(ihdr, height)
	ihdr = append(ihdr, 8, 6, 0, 0, 0) // 8-bit RGBA, no interlace
	chunk := append([]byte("IHDR"), ihdr...)
	out := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13) // the length of the IHDR data
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func thumbnail(t *testing.T, s *ThumbnailService, data []byte, w, h int) (commands.MakeThumbnailResult, error) {
	t.Helper()
	return s.MakeThumbnail(t.Context(), commands.MakeThumbnailCommand{Image: bytes.NewReader(data), Width: w, Height: h})
}

func TestMakeThumbnailFitsTheBoxAndKeepsTheFormat(t *testing.T) {
	s := NewThumbnailService(2, time.Second)
	tests := []struct {
		format       domain.Format
		iw, ih       int
		wantW, wantH int
		contentType  string
	}{
		{domain.PNG, 400, 200, 100, 50, "image/png"},
		{domain.JPEG, 300, 600, 50, 100, "image/jpeg"},
		{domain.PNG, 20, 10, 20, 10, "image/png"}, // never enlarged
	}
	for _, tt := range tests {
		res, err := thumbnail(t, s, sample(t, tt.format, tt.iw, tt.ih), 100, 100)
		if err != nil {
			t.Fatalf("%s %dx%d: %v", tt.format, tt.iw, tt.ih, err)
		}
		cfg, name, err := image.DecodeConfig(bytes.NewReader(res.Image))
		if err != nil || cfg.Width != tt.wantW || cfg.Height != tt.wantH || res.ContentType != tt.contentType {
			t.Errorf("%s %dx%d: got %s %dx%d (%s), %v", tt.format, tt.iw, tt.ih, name, cfg.Width, cfg.Height, res.ContentType, err)
		}
	}
}

type failReader struct{ t *testing.T }

func (r failReader) Read([]byte) (int, error) {
	r.t.Error("the upload was read")
	return 0, io.EOF
}

func TestMakeThumbnailChecksTheSizeBeforeReading(t *testing.T) {
	s := NewThumbnailService(1, time.Second)
	for _, size := range [][2]int{{0, 10}, {10, domain.MaxEdge + 1}} {
		_, err := s.MakeThumbnail(t.Context(), commands.MakeThumbnailCommand{Image: failReader{t}, Width: size[0], Height: size[1]})
		if !errors.Is(err, domain.ErrInvalidSize) {
			t.Errorf("%v: %v", size, err)
		}
	}
}

func TestMakeThumbnailRefusesBadImages(t *testing.T) {
	s := NewThumbnailService(1, time.Second)
	whole := sample(t, domain.JPEG, 64, 64)
	exif := []byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00GPS:52N13E") // SOI, then an APP1 segment
	tests := []struct {
		name string
		data []byte
		want error
	}{
		// The header alone fails to decode, so this error proves the
		// dimensions were checked first.
		{"declares too many pixels", pngHeader(5000, 5000), domain.ErrImageTooLarge},
		{"text", []byte("not an image"), domain.ErrUnsupportedImage},
		{"GIF, which is not registered", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), domain.ErrUnsupportedImage},
		{"lossless JPEG", []byte("\xff\xd8\xff\xc3\x00\x0b\x08\x00\x01\x00\x01\x01\x01\x11\x00"), domain.ErrUnsupportedImage},
		{"truncated JPEG", whole[:len(whole)/2], domain.ErrCorruptImage},
		{"header without pixels", pngHeader(10, 10), domain.ErrCorruptImage},
		{"JPEG that ends after its metadata", exif, domain.ErrCorruptImage},
	}
	for _, tt := range tests {
		if _, err := thumbnail(t, s, tt.data, 100, 100); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestMakeThumbnailDropsMetadata(t *testing.T) {
	img := sample(t, domain.JPEG, 64, 64)
	// Insert an APP1 (EXIF) segment with a location right after SOI.
	segment := []byte("\xff\xe1\x00\x14Exif\x00\x00GPS:52N13E\x00\x00")
	withExif := append(append(append([]byte{}, img[:2]...), segment...), img[2:]...)
	res, err := thumbnail(t, NewThumbnailService(1, time.Second), withExif, 32, 32)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(res.Image, []byte("Exif")) || bytes.Contains(res.Image, []byte("GPS")) {
		t.Fatal("the thumbnail kept the upload's metadata")
	}
}

type blockingReader struct{ hold chan struct{} }

func (r blockingReader) Read([]byte) (int, error) {
	<-r.hold
	return 0, io.EOF
}

func TestBusyAfterMaxWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewThumbnailService(1, 2*time.Second)
		hold := make(chan struct{})
		first := make(chan error, 1)
		go func() {
			_, err := s.MakeThumbnail(t.Context(), commands.MakeThumbnailCommand{Image: blockingReader{hold}, Width: 10, Height: 10})
			first <- err
		}()
		synctest.Wait() // the first job holds the only slot while it reads
		began := time.Now()
		if _, err := thumbnail(t, s, sample(t, domain.PNG, 8, 8), 10, 10); !errors.Is(err, domain.ErrBusy) {
			t.Fatalf("got %v, want ErrBusy", err)
		}
		if waited := time.Since(began); waited != 2*time.Second {
			t.Fatalf("waited %v for a slot, want the 2s maxWait", waited)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := s.MakeThumbnail(ctx, commands.MakeThumbnailCommand{Image: failReader{t}, Width: 10, Height: 10})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a caller's earlier deadline must win: %v", err)
		}
		close(hold)
		if err := <-first; !errors.Is(err, domain.ErrUnsupportedImage) {
			t.Fatalf("the empty upload: %v", err)
		}
		if _, err := thumbnail(t, s, sample(t, domain.PNG, 8, 8), 10, 10); err != nil {
			t.Fatalf("the slot was not released: %v", err)
		}
	})
}

func TestFreeSlotNeverWaits(t *testing.T) {
	s := NewThumbnailService(1, 0)
	img := sample(t, domain.PNG, 8, 8)
	for range 200 { // a select between a free slot and an expired timer would fail about half the time
		if _, err := thumbnail(t, s, img, 4, 4); err != nil {
			t.Fatal(err)
		}
	}
}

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
	got, err := shrink(t.Context(), sub, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	left, right := got.RGBAAt(0, 0), got.RGBAAt(1, 0)
	if left != (color.RGBA{0, 0, 0, 255}) || right != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("left %v, right %v", left, right)
	}
	if mid, _ := shrink(t.Context(), sub, 1, 1); mid.RGBAAt(0, 0) != (color.RGBA{128, 128, 128, 255}) {
		t.Fatalf("average of 4 black and 4 white pixels: %v", mid.RGBAAt(0, 0))
	}
}

func TestShrinkStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := shrink(ctx, image.NewRGBA(image.Rect(0, 0, 100, 100)), 10, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
