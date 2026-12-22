package web

import "github.com/yourorg/common/errs"

var ErrTooLarge = errs.New(errs.Invalid, "TOO_LARGE", "too large")
