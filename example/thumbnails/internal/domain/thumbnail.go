package domain

type Box struct {
	Width, Height int
}

func NewBox(width, height int) (Box, error) {
	if width < 1 || width > MaxEdge || height < 1 || height > MaxEdge {
		return Box{}, ErrInvalidSize
	}
	return Box{Width: width, Height: height}, nil
}

// Fit returns the size of the thumbnail of a width x height image: the
// largest size with the image's aspect ratio that fits in b. It never
// enlarges the image and never returns a side shorter than one pixel.
func (b Box) Fit(width, height int) (w, h int) {
	if width <= b.Width && height <= b.Height {
		return width, height
	}
	bw, bh, iw, ih := int64(b.Width), int64(b.Height), int64(width), int64(height)
	if iw*bh >= ih*bw { // the width is the tighter limit
		return b.Width, int(max(1, (ih*bw+iw/2)/iw))
	}
	return int(max(1, (iw*bh+ih/2)/ih)), b.Height
}

// CheckImageSize refuses an image by the dimensions in its header, before
// any pixel is decoded: a small file can declare a huge image.
func CheckImageSize(width, height int) error {
	switch {
	case width < 1 || height < 1:
		return ErrCorruptImage
	case int64(width)*int64(height) > MaxPixels:
		return ErrImageTooLarge
	}
	return nil
}

type Format string

const (
	PNG  Format = "PNG"
	JPEG Format = "JPEG"
)

func ParseFormat(name string) (Format, error) {
	switch name {
	case "png":
		return PNG, nil
	case "jpeg":
		return JPEG, nil
	}
	return "", ErrUnsupportedImage
}

func (f Format) ContentType() string {
	if f == PNG {
		return "image/png"
	}
	return "image/jpeg"
}
