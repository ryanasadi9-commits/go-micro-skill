package store

import (
	"fmt"

	e "github.com/yourorg/common/errs"
)

var _ *e.Error // a type, not a classification

func classify(err error) error { return fmt.Errorf("%w: %w", e.ErrUnavailable, err) }
