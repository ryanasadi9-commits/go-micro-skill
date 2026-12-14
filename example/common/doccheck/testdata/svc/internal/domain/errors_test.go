package domain

import "github.com/yourorg/common/errs"

var errTestOnly = errs.New(errs.Invalid, "TEST_ONLY", "only in tests")
