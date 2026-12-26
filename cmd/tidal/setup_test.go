package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

const fakeAppSecret = "synthetic-app-secret"
const fakeAppToken = "synthetic-catalog-token"
const setupArgs = "auth setup --country MX --client-id demo"

func setupRuntime(t *testing.T, h http.HandlerFunc) *runtime {
	t.Helper()
	profile := t.TempDir()
	t.Setenv("XDG_STATE_HOME", profile)
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	rt, err := fixtureRuntime(profile, server.URL, time.Unix(1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.HTTP.CloseIdleConnections)
	return rt
}

func noService(t *testing.T) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) { t.Error("unexpected HTTP request") }
}

func terminals(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close(); slave.Close() })
	return master, slave
}

func readTerminal(t *testing.T, f *os.File) string {
	t.Helper()
	fds := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLIN}}
	deadline := time.Now().Add(3 * time.Second)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatal("terminal timeout")
		}
		timeout := unix.NsecToTimespec(remaining.Nanoseconds())
		n, err := unix.Ppoll(fds, &timeout, nil)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			t.Fatalf("terminal poll: %v", err)
		}
		if n == 0 {
			t.Fatal("terminal timeout")
		}
		break
	}
	buf := make([]byte, 4096)
	n, err := f.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	return string(buf[:n])
}

func TestK13SetupTerminal(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	master, slave := terminals(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, test := range []struct {
		input string
		code  int
		want  string
	}{
		{"\n", 3, "error[SECRET]"},
		{fakeAppSecret + "\n", 0, "Catalog configured · MX"},
		{"", 130, "error[INTERRUPTED]"},
	} {
		done := make(chan int, 1)
		go func() {
			done <- run(ctx, rt, cli.Streams{In: slave, Out: slave, Err: slave}, strings.Fields(setupArgs))
		}()
		if prompt := readTerminal(t, master); !strings.Contains(prompt, "Client secret (hidden)") {
			t.Fatal("missing prompt")
		}
		if test.input == "" {
			cancel()
		} else if _, err := io.WriteString(master, test.input); err != nil {
			t.Fatal(err)
		}
		select {
		case code := <-done:
			if code != test.code {
				t.Fatalf("exit %d", code)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("setup did not finish")
		}
		out := readTerminal(t, master)
		if !strings.Contains(out, test.want) || strings.Contains(out, fakeAppSecret) {
			t.Fatal("wrong output or secret echoed")
		}
		state, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
		if err != nil || state.Lflag&unix.ECHO == 0 {
			t.Fatal("echo not restored")
		}
	}
	if secret, err := rt.Secrets.Get(session.AppService, "demo"); err != nil || secret != fakeAppSecret {
		t.Fatal("missing keyring entry")
	}
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	app, err := session.LoadApp(t.Context(), p)
	if err != nil || app != (session.App{ClientID: "demo", Country: "MX"}) {
		t.Fatal("setup not persisted")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	checkPrivate(t, rt)
}

func checkPrivate(t *testing.T, rt *runtime) {
	t.Helper()
	files, err := os.ReadDir(filepath.Join(rt.Profile, "tidal-cli"))
	if err != nil || len(files) == 0 {
		t.Fatal("no private profile")
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(rt.Profile, "tidal-cli", f.Name()))
		if err != nil || bytes.Contains(b, []byte(fakeAppSecret)) || bytes.Contains(b, []byte(fakeAppToken)) {
			t.Fatal("unexpected private file or credential")
		}
	}
}

type unreadable struct{}

func (unreadable) Read([]byte) (int, error) { panic("read redirected input") }

func TestK13SetupNonInteractive(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	_, slave := terminals(t)
	for _, which := range []string{"stdin", "stdout", "stderr", "--json", "--no-prompt", "--secret", "--secret-file"} {
		s := cli.Streams{In: slave, Out: slave, Err: slave}
		args := strings.Fields(setupArgs)
		want := 3
		switch which {
		case "stdin":
			s.In = unreadable{}
		case "stdout":
			s.Out = io.Discard
		case "stderr":
			s.Err = io.Discard
		case "--secret", "--secret-file":
			args = append(args, which, fakeAppSecret)
			want = 2
		default:
			args = append(args, which)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		code := run(ctx, rt, s, args)
		cancel()
		if code != want {
			t.Errorf("%s exit %d", which, code)
		}
	}
	if entries, err := os.ReadDir(rt.Profile); err != nil || len(entries) != 0 {
		t.Fatal("unexpected local changes")
	}
}

func TestK13RedirectedSetupSmoke(t *testing.T) {
	dir := t.TempDir()
	service := httptest.NewServer(noService(t))
	defer service.Close()
	cmd := fixtureCommand(t, dir, service, time.Unix(100, 0), strings.Fields(setupArgs)...)
	stdin, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	defer writer.Close()
	if _, err := io.WriteString(writer, fakeAppSecret+"\n"); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	cmd.Stdin = stdin
	var diag bytes.Buffer
	cmd.Stderr = &diag
	output, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || len(output) > 0 || !strings.Contains(diag.String(), "interactive terminal") || strings.Contains(diag.String(), fakeAppSecret) {
		t.Fatal("unexpected setup result")
	}
	if b, err := io.ReadAll(stdin); err != nil || string(b) != fakeAppSecret+"\n" {
		t.Fatal("secret consumed")
	}
}

type withAccount struct {
	*store.Profile
	country string
}

func (a withAccount) AccountCountry(context.Context) (string, error) { return a.country, nil }

func TestK13K01Catalog(t *testing.T) {
	var tokens, reads atomic.Int32
	rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/oauth2/token" {
			tokens.Add(1)
			id, secret, ok := r.BasicAuth()
			if !ok || id != "demo" || secret != fakeAppSecret || r.Method != "POST" || r.PostFormValue("grant_type") != "client_credentials" || len(r.PostForm) != 1 {
				t.Error("wrong credential route")
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"access_token":"synthetic-catalog-token","token_type":"Bearer","expires_in":60}`)
			return
		}
		n := reads.Add(1)
		expected := "MX"
		if n > 3 {
			expected = "CA"
		}
		if r.Header.Get("Authorization") != "Bearer "+fakeAppToken || r.URL.Query().Get("countryCode") != expected {
			t.Error("wrong catalog authorization or region")
		}
	})
	ctx := t.Context()
	p, err := store.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	_, _, err = catalog(ctx, rt, p)
	var failure *cli.Failure
	if !errors.As(err, &failure) || failure.Exit != 3 || !strings.Contains(err.Error(), "tidal auth setup --help") {
		t.Fatal("missing setup guidance")
	}
	app := session.App{ClientID: "demo", Country: "MX"}
	if err := session.Setup(ctx, p, rt.Secrets, app, fakeAppSecret); err != nil {
		t.Fatal(err)
	}
	app.Redirect = "http://127.0.0.1:9876/login"
	if err := session.Setup(ctx, p, rt.Secrets, app, fakeAppSecret); err != nil {
		t.Fatal(err)
	}
	account := withAccount{p, "CA"}
	if err := session.Setup(ctx, account, rt.Secrets, app, "changed"); err != session.ErrSignedIn {
		t.Fatal("replaced signed-in credentials")
	}
	now := rt.Now()
	rt.Now = func() time.Time { return now }
	for _, signedIn := range []bool{false, true} {
		var c *http.Client
		var region string
		if signedIn {
			c, region, err = session.Catalog(ctx, account, rt.Secrets, rt.HTTP, rt.BaseURL, rt.BaseURL+"/v1/oauth2/token", rt.Now)
		} else {
			c, region, err = catalog(ctx, rt, p)
		}
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := c.Get("https://invalid.example/"); err == nil {
			resp.Body.Close()
			t.Fatal("foreign origin accepted")
		}
		for i, path := range []string{"/searchResults?filter[query]=run", "/tracks?filter[id]=1,2", "/tracks?filter[isrc]=demo"} {
			if i == 2 {
				now = now.Add(time.Minute)
			}
			resp, err := c.Get(rt.BaseURL + path + "&countryCode=" + region)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
		}
	}
	if tokens.Load() != 4 || reads.Load() != 6 {
		t.Fatal("unexpected requests")
	}
	checkPrivate(t, rt)
}

type locked struct{ session.Keyring }

func (locked) Get(string, string) (string, error) { return "", errors.New(fakeAppSecret) }
func (locked) Set(string, string, string) error   { return errors.New(fakeAppSecret) }

func TestK13Locked(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	ctx := t.Context()
	p, err := store.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	app := session.App{ClientID: "demo", Country: "MX"}
	if err := session.Setup(ctx, p, rt.Secrets, app, fakeAppSecret); err != nil {
		t.Fatal(err)
	}
	rt.Secrets = locked{}
	app.Country = "CA"
	_, _, readErr := catalog(ctx, rt, p)
	for _, err := range []error{readErr, sessionError(session.Setup(ctx, p, rt.Secrets, app, "different"))} {
		var diag bytes.Buffer
		if cli.Status(&diag, err) != 3 || strings.Contains(diag.String(), fakeAppSecret) {
			t.Fatal("expected sanitized access failure")
		}
	}
	if saved, err := session.LoadApp(ctx, p); err != nil || saved.Country != "MX" {
		t.Fatal("changed settings after keyring failure")
	}
}

func TestK13IssuerFailure(t *testing.T) {
	for _, status := range []int{307, 401, 500} {
		var calls atomic.Int32
		rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Path != "/v1/oauth2/token" {
				t.Error("unexpected dependent request")
			}
			w.Header().Set("Location", "/unexpected")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, `{"error":"invalid_client","error_description":"synthetic-app-secret"}`)
		})
		ctx := t.Context()
		p, err := store.Open(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Setup(ctx, p, rt.Secrets, session.App{ClientID: "demo", Country: "MX"}, fakeAppSecret); err != nil {
			t.Fatal(err)
		}
		c, _, err := catalog(ctx, rt, p)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Get(rt.BaseURL + "/tracks")
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil || strings.Contains(err.Error(), fakeAppSecret) || calls.Load() != 1 {
			t.Fatal("unsafe issuer failure")
		}
		if status == 401 && cli.Status(io.Discard, sessionError(err)) != 3 {
			t.Fatal("missing access failure")
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
