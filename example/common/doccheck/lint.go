package doccheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type lintRule struct {
	Allow []string `yaml:"allow"`
	Deny  []struct {
		Pkg string `yaml:"pkg"`
	} `yaml:"deny"`
}

func (r lintRule) entries() []string {
	entries := slices.Clone(r.Allow)
	for _, d := range r.Deny {
		entries = append(entries, d.Pkg)
	}
	return entries
}

// serviceEntries are the paths of one service that each depguard rule of the
// shared lint config has to name. A rule that names none of them lets the
// service through.
var serviceEntries = map[string][]string{
	"outbound-ports":       {"internal/domain", "internal/port/outbound"},
	"service":              {"internal/domain", "internal/port"},
	"cmd":                  {"internal/application"},
	"inbound-adapters":     {"internal/domain", "internal/service", "internal/port/outbound", "internal/adapter/outbound"},
	"outbound-adapters":    {"internal/service", "internal/port/inbound", "internal/adapter/inbound"},
	"pkg-knows-no-service": {"internal", "configs", "cmd"},
}

// LintCoversService fails when the lint config above the module does not name
// the module in one of its layer rules.
func LintCoversService(t testing.TB) {
	t.Helper()
	root := Root(t)
	config, path := lintConfigAbove(t, root)
	var doc struct {
		Linters struct {
			Settings struct {
				Depguard struct {
					Rules map[string]lintRule `yaml:"rules"`
				} `yaml:"depguard"`
			} `yaml:"settings"`
		} `yaml:"linters"`
	}
	if err := yaml.Unmarshal(config, &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	module := modulePath(t, root)
	for name, suffixes := range serviceEntries {
		entries := doc.Linters.Settings.Depguard.Rules[name].entries()
		for _, suffix := range suffixes {
			if want := module + "/" + suffix; !slices.Contains(entries, want) {
				Errorf(t, "%s: depguard rule %s does not name %s", path, name, want)
			}
		}
	}
}

func lintConfigAbove(t testing.TB, dir string) ([]byte, string) {
	t.Helper()
	for {
		config, err := fs.ReadFile(os.DirFS(dir), ".golangci.yml")
		if err == nil {
			return config, filepath.Join(dir, ".golangci.yml")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no .golangci.yml in the module or above it")
		}
		dir = parent
	}
}

func modulePath(t testing.TB, root string) string {
	t.Helper()
	mod, err := fs.ReadFile(os.DirFS(root), "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(mod)) {
		if path, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
			return strings.TrimSpace(path)
		}
	}
	t.Fatal("go.mod names no module")
	return ""
}
