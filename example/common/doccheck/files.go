package doccheck

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// GoFiles checks that every Go file the module's documentation names exists:
// each code span ending in ".go" outside fenced blocks, in README.md and in
// the Markdown files under docs/. A span may be a path from the module root
// or its end, such as "service/order_test.go", so a page can name a test
// briefly; a span with a "*" is a pattern and is skipped. A test that is
// renamed, moved or deleted then cannot stay in the documentation.
func GoFiles(t testing.TB) {
	t.Helper()
	files, pages := sources(t, Root(t))
	var missing []string // reported after the loops, so the failure points at the test
	for _, page := range pages {
		for l := range outsideFences(Read(t, page)) {
			for _, span := range CodeSpans(l.text) {
				if strings.HasSuffix(span, ".go") && !strings.ContainsAny(span, "* ") && !spanNamesAFile(files, span) {
					missing = append(missing, page+" names "+span)
				}
			}
		}
	}
	for _, m := range missing {
		Errorf(t, "%s, which is not a file of the module", m)
	}
}

var testName = regexp.MustCompile(`^Test[A-Z0-9_]\w*$`)

var testFunc = regexp.MustCompile(`(?m)^func (Test[A-Z0-9_]\w*)\(`)

// TestNames checks that every test the module's documentation names exists:
// each code span that has the form of a test's name, in README.md and in the
// Markdown files under docs/. A page that claims a guarantee names the test
// that proves it, and the claim then fails when the test is gone.
func TestNames(t testing.TB) {
	t.Helper()
	root := Root(t)
	declared := map[string]bool{}
	files, pages := sources(t, root)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			for _, m := range testFunc.FindAllStringSubmatch(Read(t, f), -1) {
				declared[m[1]] = true
			}
		}
	}
	var missing []string
	for _, page := range pages {
		for l := range outsideFences(Read(t, page)) {
			for _, span := range CodeSpans(l.text) {
				if testName.MatchString(span) && !declared[span] {
					missing = append(missing, page+" names "+span)
				}
			}
		}
	}
	for _, m := range missing {
		Errorf(t, "%s, which is not a test of the module", m)
	}
}

func spanNamesAFile(files []string, span string) bool {
	for _, f := range files {
		if f == span || strings.HasSuffix(f, "/"+span) {
			return true
		}
	}
	return false
}

// sources lists the module's Go files and documentation pages as slash paths
// from its root.
func sources(t testing.TB, root string) (files, pages []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			if path != root && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".") || hasGoMod(path)) {
				return filepath.SkipDir
			}
		case strings.HasSuffix(rel, ".go"):
			files = append(files, rel)
		case rel == "README.md" || strings.HasPrefix(rel, "docs/") && strings.HasSuffix(rel, ".md"):
			pages = append(pages, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files, pages
}
