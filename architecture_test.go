package architecture_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestImports checks production imports for the current build configuration.
// Keep the allowed local edges in sync with Architecture.md.
func TestImports(t *testing.T) {
	allowed := map[string][]string{
		"tidal-cli/cmd/tidal": {"cli", "library", "review", "session", "store", "tidal"},
		"cli":                 {"library", "review", "session", "music", "selection", "edit"},
		"library":             {"music", "selection"},
		"selection":           {"music"},
		"music":               {},
		"edit":                {"music"},
		"review":              {"music", "edit"},
		"tidal":               {"music", "library", "edit", "review"},
		"store":               {"music", "selection", "review"},
		"session":             {"music"},
	}
	pureImports := []string{"cmp", "errors", "fmt", "math", "math/big", "slices", "sort", "strings", "time"}

	out, err := exec.Command("go", "list", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if fields[0] == "tidal-cli" && len(fields) == 1 { // This test-only package.
			continue
		}
		from := strings.TrimPrefix(fields[0], "tidal-cli/internal/")
		edges, ok := allowed[from]
		if !ok {
			t.Errorf("unclassified package %s", fields[0])
			continue
		}
		delete(allowed, from)
		for _, dep := range fields[1:] {
			if dep == "tidal-cli" || strings.HasPrefix(dep, "tidal-cli/") {
				if !slices.Contains(edges, strings.TrimPrefix(dep, "tidal-cli/internal/")) {
					t.Errorf("%s must not import %s", from, dep)
				}
			} else if from == "music" || from == "selection" || from == "edit" {
				if !slices.Contains(pureImports, dep) {
					t.Errorf("review external dependency %s in pure package %s", dep, from)
				}
			}
		}
	}
	for missing := range allowed {
		t.Errorf("missing package %s", missing)
	}
}
