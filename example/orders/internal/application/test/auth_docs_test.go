package application_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/orders/pkg/auth"
)

func TestAuthenticationSectionNamesWhatTheVerifierChecks(t *testing.T) {
	section := doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Authentication")
	spans := doccheck.CodeSpans(section)
	read := []string{"iss", "aud", "exp", "iat", "nbf", "sub"} // registered claims that the parser checks
	for f := range reflect.TypeFor[auth.Claims]().Fields() {
		if name, ok := f.Tag.Lookup("json"); ok {
			read = append(read, name)
		}
	}
	for _, claim := range read {
		if !slices.Contains(spans, claim) {
			doccheck.Errorf(t, "docs/api.md § Authentication does not name the claim %s", claim)
		}
	}
	for _, alg := range auth.SigningMethods() {
		if !strings.Contains(section, alg) {
			doccheck.Errorf(t, "docs/api.md § Authentication does not name the algorithm %s", alg)
		}
	}
}
