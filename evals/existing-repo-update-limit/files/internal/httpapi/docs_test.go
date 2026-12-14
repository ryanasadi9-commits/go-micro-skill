package httpapi

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/acme/wishlists/internal/wishlist"
)

// These tests keep README.md and api/openapi.yaml true to the code. When one
// fails, update the documentation and the code together.

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLimitsAreDocumented(t *testing.T) {
	readme := read(t, "README.md")
	for _, c := range []struct {
		row   string
		value int
	}{
		{"Items per wishlist", wishlist.MaxItems},
		{"Characters in a note", wishlist.MaxNoteRunes},
	} {
		m := regexp.MustCompile(`(?m)^\| ` + c.row + ` \| at most (\d+) `).FindStringSubmatch(readme)
		if m == nil || m[1] != strconv.Itoa(c.value) {
			t.Errorf("README.md § Limits: %q should say at most %d", c.row, c.value)
		}
	}
	openAPI := read(t, "api/openapi.yaml")
	if m := regexp.MustCompile(`maxItems: (\d+)`).FindStringSubmatch(openAPI); m == nil || m[1] != strconv.Itoa(wishlist.MaxItems) {
		t.Errorf("api/openapi.yaml: Wishlist.items should have maxItems: %d", wishlist.MaxItems)
	}
	if m := regexp.MustCompile(`maxLength: (\d+)`).FindStringSubmatch(openAPI); m == nil || m[1] != strconv.Itoa(wishlist.MaxNoteRunes) {
		t.Errorf("api/openapi.yaml: Item.note should have maxLength: %d", wishlist.MaxNoteRunes)
	}
}

func TestReasonsAreDocumented(t *testing.T) {
	readme := read(t, "README.md")
	for _, err := range []*wishlist.Error{wishlist.ErrWishlistFull, wishlist.ErrInvalidSKU, wishlist.ErrNoteTooLong, wishlist.ErrNotFound} {
		row := regexp.MustCompile(`(?m)^\| ` + "`" + err.Reason + "`" + ` \| (\d+) \|`).FindStringSubmatch(readme)
		if row == nil {
			t.Errorf("README.md § Errors does not list %s", err.Reason)
			continue
		}
		if row[1] != strconv.Itoa(statusOf(err)) {
			t.Errorf("README.md § Errors: %s is %s, the handler answers %d", err.Reason, row[1], statusOf(err))
		}
		if !strings.Contains(readme, `"message": "`+err.Message+`"`) && err == wishlist.ErrWishlistFull {
			t.Errorf("README.md: the example of %s should show its message %q", err.Reason, err.Message)
		}
	}
}
