package doccheck

import (
	"io/fs"
	"path/filepath"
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
	root := Root(t)
	var files, pages []string // slash paths from the root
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
			if path != root && (strings.HasPrefix(d.Name(), ".") || hasGoMod(path)) {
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

func spanNamesAFile(files []string, span string) bool {
	for _, f := range files {
		if f == span || strings.HasSuffix(f, "/"+span) {
			return true
		}
	}
	return false
}
