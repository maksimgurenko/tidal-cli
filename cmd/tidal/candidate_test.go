package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
)

func TestT51OfflineCandidate(t *testing.T) {
	policy := buildPolicy()
	if len(policy.Enabled) != 0 || policy.MaxEntries != 0 || policy.MaxRequests != 0 {
		t.Fatalf("unexpected live permissions before T52: %+v", policy)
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
		switch path {
		case "proposal list", "proposal show", "proposal reject", "auth logout":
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
