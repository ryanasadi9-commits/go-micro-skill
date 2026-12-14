package domain

import (
	"fmt"

	"github.com/yourorg/common/errs"
)

// The limits are part of the API contract: relax them, but never tighten
// them without a new API version.
const (
	MaxEdge   = 1024 // the largest width or height a caller may ask for
	MaxPixels = 16_000_000
)

// Business errors. Reasons are published: never rename or reuse one.
var (
	ErrInvalidSize = errs.New(errs.Invalid, "INVALID_SIZE",
		fmt.Sprintf("width and height must be whole numbers from 1 to %d", MaxEdge))
	ErrImageTooLarge = errs.New(errs.Invalid, "IMAGE_TOO_LARGE",
		fmt.Sprintf("the image may have at most %d pixels", MaxPixels))
	ErrUnsupportedImage = errs.New(errs.Invalid, "UNSUPPORTED_IMAGE", "the image must be a PNG or JPEG file")
	ErrCorruptImage     = errs.New(errs.Invalid, "CORRUPT_IMAGE", "the image data is damaged or incomplete")
	ErrBusy             = errs.New(errs.Unavailable, "BUSY", "the service is busy, retry with backoff")
)
