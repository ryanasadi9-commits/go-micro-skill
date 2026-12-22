package store

import (
	"fmt"

	e "github.com/yourorg/common/errs"

	"example.com/shared/web"
)

var (
	_ *e.Error // a type, not a classification
	_ = web.ErrTooLarge
)

func classify(err error) error { return fmt.Errorf("%w: %w", e.ErrUnavailable, err) }
