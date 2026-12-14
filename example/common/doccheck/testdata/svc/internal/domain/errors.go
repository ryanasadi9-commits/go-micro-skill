package domain

import "github.com/yourorg/common/errs"

const MaxItems = 3

type Status string

const (
	Open   Status = "OPEN"
	Closed Status = "CLOSED"
)

const (
	first = iota
	second
)

var (
	ErrInvalidItems = errs.New(errs.Invalid, "INVALID_ITEMS", "1 to 3 items")
	ErrBroken       = errs.New(errs.Internal, "BROKEN", "broken")
)
