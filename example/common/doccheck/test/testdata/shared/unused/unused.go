package unused

import "github.com/yourorg/common/errs"

var ErrNever = errs.New(errs.Invalid, "NEVER_IMPORTED", "not reachable")
