// Package doccheck reads a service's documentation for the tests that
// compare it with the code, so that a change which makes the docs wrong
// fails a test instead of misleading the next reader. Only tests import it.
//
// It understands the little the checks need: headings, tables and fenced
// code blocks in Markdown, YAML contracts, HTTP exchanges written as pairs
// of ```http blocks, and the error reasons and constants declared in the
// module's Go code. Paths are slash-separated and relative to the root of
// the module under test, the directory that holds its go.mod.
package doccheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func Read(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Root(t), filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read the documentation: %v", err)
	}
	return string(b)
}

func YAML(t testing.TB, name string, v any) {
	t.Helper()
	if err := yaml.Unmarshal([]byte(Read(t, name)), v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// Lookup follows keys through a document decoded into maps, such as
// doc["components"]["schemas"], and fails the test if a key is missing.
func Lookup(t testing.TB, doc any, keys ...string) any {
	t.Helper()
	v := doc
	for i, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%s is not a map", strings.Join(keys[:i], "."))
		}
		if v, ok = m[k]; !ok {
			t.Fatalf("%s is missing", strings.Join(keys[:i+1], "."))
		}
	}
	return v
}

func Root(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = parent
	}
}

// Errorf adds the hint that every mismatch between the docs and the code needs.
func Errorf(t testing.TB, format string, args ...any) {
	t.Helper()
	t.Errorf("%s; update the documentation and the code together", fmt.Sprintf(format, args...))
}
