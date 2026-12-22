package doccheck

import (
	"go/ast"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// sharedPackages returns the directories of the packages that the module
// imports, directly or indirectly, from modules that its go.mod replaces with
// a local directory. Their reasons reach the module's callers too.
func sharedPackages(t testing.TB) []string {
	t.Helper()
	root := Root(t)
	replaced := localReplaces(t, root)
	var queue []string
	seen := map[string]bool{}
	add := func(file *ast.File) {
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if dir, ok := localDir(replaced, path); ok && path != errsPath && !seen[dir] {
				seen[dir] = true
				queue = append(queue, dir)
			}
		}
	}
	for _, file := range handWrittenGoFiles(t, root) {
		add(file)
	}
	for i := 0; i < len(queue); i++ {
		for file := range packageFiles(t, queue[i]) {
			add(file)
		}
	}
	return queue
}

// localReplaces maps module paths to the directories that replace them.
func localReplaces(t testing.TB, root string) map[string]string {
	t.Helper()
	mod, err := fs.ReadFile(os.DirFS(root), "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	replaced := map[string]string{}
	for line := range strings.Lines(string(mod)) {
		module, target, found := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "replace "), "=>")
		from, to := strings.Fields(module), strings.Fields(target)
		if !found || len(from) == 0 || len(to) != 1 || !strings.HasPrefix(to[0], ".") {
			continue
		}
		replaced[from[0]] = filepath.Join(root, filepath.FromSlash(to[0]))
	}
	return replaced
}

func localDir(replaced map[string]string, importPath string) (string, bool) {
	for module, dir := range replaced {
		if rest, ok := strings.CutPrefix(importPath, module); ok && (rest == "" || rest[0] == '/') {
			return filepath.Join(dir, filepath.FromSlash(rest)), true
		}
	}
	return "", false
}
