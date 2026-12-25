package store

import (
	"slices"
	"testing"
)

func TestT19RulesIsolation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := t.Context()
	p, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, id := range []string{"u1", "u2"} {
		if err := p.SaveRules(ctx, id, "Gym", []string{"--from", "album:" + id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.SaveRules(ctx, "u1", "Gym", []string{"--from", "favorites"}); err == nil {
		t.Fatal("overwrote existing rules")
	}
	for _, id := range []string{"u1", "u2"} {
		got, err := p.LoadRules(ctx, id, "Gym")
		if err != nil || !slices.Equal(got, []string{"--from", "album:" + id}) {
			t.Fatal(got, err)
		}
	}
}
