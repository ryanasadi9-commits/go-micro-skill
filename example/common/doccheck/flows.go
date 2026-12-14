package doccheck

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

var (
	shownRoute = regexp.MustCompile(`\b(GET|HEAD|POST|PUT|PATCH|DELETE) (/[^\s,;)]*)`)
	upperSnake = regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b`)
)

// FlowPage is a page of business flows, or a section of one, that holds a
// section per use case. UseCaseByRoute holds the routes the use-case table
// binds (Bindings) and the routes the service calls, such as a provider's,
// under the use case that calls them. KnownNames holds the UPPER_SNAKE names
// a diagram may show (Names).
type FlowPage struct {
	Name           string
	Text           string
	UseCaseByRoute map[string]string
	KnownNames     map[string]bool
}

// Flow checks the diagrams of the use case's section against the code: they
// must name the use case, show only its routes, and show only names the code
// has. A diagram copied from another flow, or one that shows a route or a
// reason that no longer exists, fails; the wording around the names is free.
func Flow(t testing.TB, page FlowPage, useCase string) {
	t.Helper()
	where := page.Name + " § " + useCase
	blocks := Blocks(Section(t, page.Text, useCase), "mermaid")
	if len(blocks) == 0 {
		return // a use case on the common path is described in words
	}
	diagrams := strings.Join(blocks, "\n")
	if !regexp.MustCompile(`\b` + regexp.QuoteMeta(useCase) + `\b`).MatchString(diagrams) {
		Errorf(t, "%s: no diagram names %s", where, useCase)
	}
	for _, m := range shownRoute.FindAllStringSubmatch(diagrams, -1) {
		switch got := routeUseCase(page.UseCaseByRoute, m[1], m[2]); got {
		case useCase:
		case "":
			Errorf(t, "%s shows %s %s, which is not a route that %s is served by or calls", where, m[1], m[2], useCase)
		default:
			Errorf(t, "%s shows %s %s, which belongs to %s, not to %s", where, m[1], m[2], got, useCase)
		}
	}
	for _, name := range upperSnake.FindAllString(diagrams, -1) {
		if !page.KnownNames[name] {
			Errorf(t, "%s shows %s, which is neither a reason the code returns nor a setting", where, name)
		}
	}
}

func routeUseCase(bound map[string]string, method, path string) string {
	for pattern, useCase := range bound {
		if m, p, _ := strings.Cut(pattern, " "); m == method && sameRoute(p, path) {
			return useCase
		}
	}
	return ""
}

// sameRoute reports whether path matches pattern segment by segment. A
// wildcard such as {id} matches any segment, so a diagram may show a
// concrete ID.
func sameRoute(pattern, path string) bool {
	want, got := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if want[i] != got[i] && !strings.HasPrefix(want[i], "{") {
			return false
		}
	}
	return true
}

// Names returns the reasons the module's code returns and the variables
// that the configuration struct cfg reads, from the env tags of its fields
// and of the structs they hold: the UPPER_SNAKE names a page may show.
func Names(t testing.TB, cfg any) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, r := range Reasons(t) {
		names[r.Name] = true
	}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for f := range typ.Fields() {
			if env := f.Tag.Get("env"); env != "" {
				names[env] = true
			} else if f.Type.Kind() == reflect.Struct {
				walk(f.Type)
			}
		}
	}
	walk(reflect.TypeOf(cfg))
	return names
}
