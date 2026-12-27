package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
)

func checkCandidate(t *testing.T, allowed ...string) {
	t.Helper()
	policy := buildPolicy()
	if len(policy.Enabled) != len(allowed) || policy.MaxEntries != 0 || policy.MaxRequests != 0 {
		t.Fatalf("unexpected build permissions: %+v", policy)
	}
	for _, op := range allowed {
		if !policy.Enabled[op] {
			t.Errorf("missing permission %s", op)
		}
	}
	ticket, err := os.ReadFile("../../tickets/T03.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(ticket), "## Handler handoffs")
	paths := regexp.MustCompile("`([a-z]+(?: [a-z]+)?)`").FindAllStringSubmatch(table, -1)
	if len(paths) != 56 || len(registered) != len(paths) {
		t.Fatalf("%d documented paths, %d handlers", len(paths), len(registered))
	}
	for _, match := range paths {
		path := match[1]
		if registered[path] == nil {
			t.Errorf("missing handler for %s", path)
		}
		err := policy.Check(cli.Input{Path: path})
		switch {
		case slices.Contains(allowed, path), path == "proposal list", path == "proposal show", path == "proposal reject", path == "auth logout":
			if err != nil {
				t.Errorf("%s: %v", path, err)
			}
		default:
			if err == nil || !strings.Contains(err.Error(), path+" is disabled") {
				t.Errorf("%s: %v", path, err)
			}
		}
	}
}

func TestT51OfflineReports(t *testing.T) {
	rt := reportRuntime(t)
	id := reportPreview(t, rt)
	rt.Gates = buildPolicy()
	for _, cmd := range []string{"proposal approve ", "proposal retry "} {
		_, diag := reportCommand(t, rt, 1, cmd+id)
		if !strings.Contains(diag, "error[UNAVAILABLE]") {
			t.Fatal(diag)
		}
	}
	for _, cmd := range []string{"proposal list", "proposal show " + id, "proposal reject " + id} {
		out, _ := reportCommand(t, rt, 0, cmd)
		if !strings.Contains(out, id) || !strings.Contains(out, `"kind":"proposal"`) {
			t.Fatal(out)
		}
	}
	reportCommand(t, rt, 4, "proposal show "+id)
}
