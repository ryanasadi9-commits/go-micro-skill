package domain

import (
	"testing"

	"github.com/yourorg/common/errs"
)

var errTestOnly = errs.New(errs.Invalid, "TEST_ONLY", "only in tests")

func TestItemsAreBounded(*testing.T) {}
