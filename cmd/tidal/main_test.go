package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
)

type closeFunc func() error

func (f closeFunc) Close() error { return f() }

func TestLifetime(t *testing.T) {
	prev := registered
	defer func() { registered = prev }()
	for _, exit := range []int{0, 3, 8, 130} {
		registered = map[string]handler{}
		ctx, cancel := context.WithCancel(context.Background())
		closed := false
		register("show", func(received context.Context, rt *runtime, in cli.Input) error {
			if received != ctx {
				t.Fatal("missing caller context")
			}
			rt.OnClose(closeFunc(func() error { closed = true; return nil }))
			if exit == 0 {
				return nil
			}
			cancel()
			if exit == 130 {
				return received.Err()
			}
			return cli.Fail(exit, "STOP", "Stopped.")
		})
		var diag bytes.Buffer
		rt := &runtime{Gates: cli.Gates{Enabled: map[string]bool{"show": true}}}
		code := run(ctx, rt, cli.Streams{In: strings.NewReader(""), Out: io.Discard, Err: &diag}, []string{"show", "track:1"})
		cancel()
		if !closed || code != exit || strings.Count(diag.String(), "error[") != min(exit, 1) {
			t.Fatal(exit, code, closed, diag.String())
		}
	}
}

func TestFixtureService(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	now := time.Unix(100, 0)
	rt, err := fixtureRuntime(dir, server.URL, now)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.HTTP.CloseIdleConnections()
	if !rt.Now().Equal(now) {
		t.Fatal("clock mismatch")
	}
	if _, err := rt.Secrets.Get("demo", "user"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("nonempty profile")
	}
	if err := rt.Secrets.Set("demo", "user", "synthetic"); err != nil {
		t.Fatal(err)
	}
	if value, err := fakeRing(dir).Get("demo", "user"); value != "synthetic" || err != nil {
		t.Fatal("missing fake credential")
	}
	for _, target := range []string{server.URL + "/redirect", "https://invalid.example/", "http://127.0.0.1:1/"} {
		if resp, err := rt.HTTP.Get(target); err == nil {
			resp.Body.Close()
			t.Fatal("unexpected request accepted")
		}
	}
	if calls.Load() != 1 {
		t.Error("unexpected request count")
	}
	if _, err := fixtureRuntime(dir, "https://invalid.example/", now); err == nil {
		t.Fatal("accepted remote fixture")
	}
}

func TestFixtureSubprocess(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	dir := t.TempDir()
	var first string
	for _, args := range [][]string{{"help", "playlist", "add"}, {"playlist", "add", "--help"}} {
		cmd := fixtureCommand(t, dir, server, time.Unix(100, 0), args...)
		var diag bytes.Buffer
		cmd.Stderr = &diag
		cmd.Stdin = strings.NewReader("never approve\n")
		out, err := cmd.Output()
		if err != nil || diag.Len() > 0 || !bytes.Contains(out, []byte("30-minute")) || first != "" && first != string(out) {
			t.Fatalf("%v %q %q", err, diag.String(), out)
		}
		first = string(out)
	}
}
