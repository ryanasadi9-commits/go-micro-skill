package errs_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/yourorg/common/errs"
)

var errNotFound = errs.New(errs.NotFound, "THING_NOT_FOUND", "thing not found")

func TestWrappingKeepsTheBusinessError(t *testing.T) {
	err := fmt.Errorf("load thing: %w", errNotFound)
	var e *errs.Error
	if !errors.As(err, &e) || e != errNotFound {
		t.Fatalf("errors.As did not find the business error in %v", err)
	}
	if !errors.Is(err, errNotFound) {
		t.Fatal("errors.Is failed through a wrap")
	}
	if e.Error() != "thing not found" || e.Kind() != errs.NotFound || e.Reason() != "THING_NOT_FOUND" {
		t.Fatalf("unexpected fields: %q %v %q", e.Error(), e.Kind(), e.Reason())
	}
}

func TestClassificationComesFirst(t *testing.T) {
	inner := fmt.Errorf("query: %w", errNotFound) // something deeper also carries a business error
	err := fmt.Errorf("%w: %w", errs.ErrUnavailable, inner)
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() != errs.Unavailable {
		t.Fatalf("want the leading classification, got %v", e)
	}
}

func TestZeroKindIsInternal(t *testing.T) {
	var k errs.Kind
	if k != errs.Internal {
		t.Fatal("the zero Kind must be Internal so unknown errors stay internal")
	}
}
