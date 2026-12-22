package mailclient_test

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"testing"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
)

var (
	statusCode = regexp.MustCompile(`\b[1-5]\d\d\b`)
	reasonName = regexp.MustCompile(`^[A-Z][A-Z_]+$`)
)

func TestProviderAnswersTableMatchesTheClient(t *testing.T) {
	section := doccheck.Section(t, doccheck.Read(t, "docs/operations.md"), "The mail provider's API")
	for _, row := range doccheck.Table(t, section) {
		want := "none"
		for _, span := range doccheck.CodeSpans(row["Reason"]) {
			if reasonName.MatchString(span) {
				want = span
				break
			}
		}
		for _, code := range statusCode.FindAllString(row["Provider answer"], -1) {
			status, _ := strconv.Atoi(code)
			c := provider(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"id":"msg-1"}`)
			})
			_, err := c.Send(t.Context(), notification(t))
			if got := reasonOf(err); got != want {
				doccheck.Errorf(t, "docs/operations.md: the client gives %s for a %d answer, not %s", got, status, want)
			}
		}
	}
}

// reasonOf names err as the consumer does in the Dead-Letter-Reason header.
func reasonOf(err error) string {
	var e *errs.Error
	switch {
	case err == nil:
		return "none"
	case errors.As(err, &e) && e.Kind() != errs.Internal:
		return e.Reason()
	}
	return "INTERNAL"
}
