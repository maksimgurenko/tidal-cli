package main

import (
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/cli"
)

// File-backed fake keyring in the test's temporary directory so sibling
// processes see the same synthetic credentials.
type fakeRing string

func (r fakeRing) file(service, user string) string {
	return filepath.Join(string(r), "fake-"+hex.EncodeToString([]byte(service))+"-"+hex.EncodeToString([]byte(user)))
}
func (r fakeRing) Get(s, u string) (string, error) {
	b, err := os.ReadFile(r.file(s, u))
	return string(b), err
}
func (r fakeRing) Set(s, u, v string) error { return os.WriteFile(r.file(s, u), []byte(v), 0600) }
func (r fakeRing) Delete(s, u string) error { return os.Remove(r.file(s, u)) }

type localOnly struct {
	origin    string
	transport *http.Transport
}

func (l localOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "http" || req.URL.Host != l.origin || req.URL.User != nil || req.Host != "" && req.Host != l.origin {
		return nil, errors.New("unexpected fixture request")
	}
	return l.transport.RoundTrip(req)
}
func (l localOnly) CloseIdleConnections() { l.transport.CloseIdleConnections() }

func fixtureRuntime(profile, base string, now time.Time) (*runtime, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("expected httptest origin")
	}
	if _, _, err := net.SplitHostPort(u.Host); err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid port")
	}
	client := &http.Client{
		Timeout:       30 * time.Second,
		Transport:     localOnly{u.Host, &http.Transport{}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("unexpected fixture redirect") },
	}
	enabled := map[string]bool{
		"search track --isrc": true, "auth login --access write": true, "playlist restricted fallback": true,
		"similar track": true, "similar artist": true, "similar album": true, "recommend playlist": true,
		"mix tracks daily": true, "mix tracks discovery": true, "mix tracks new-release": true, "mix tracks id": true,
		"select album": true, "select artist": true, "select favorites": true, "select similar": true, "select playlist": true,
	}
	for path := range registered {
		enabled[path] = true
	}
	return &runtime{Profile: profile, Now: func() time.Time { return now }, BaseURL: base, TokenURL: base + "/v1/oauth2/token", AuthURL: base + "/authorize", Browser: fixtureBrowser(base), HTTP: client, Secrets: fakeRing(profile), Gates: cli.Gates{Enabled: enabled, MaxEntries: 100, MaxRequests: 25}}, nil
}

// fixtureCommand runs real registered handlers in an isolated child. Supply a
// shared t.TempDir() and httptest.NewServer recorder for cross-process tests.
func fixtureCommand(t *testing.T, profile string, service *httptest.Server, now time.Time, args ...string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, append([]string{"-test.run=^TestFixtureCLI$", "--"}, args...)...)
	// Skip the race detector’s one-second exit delay for each fixture subprocess.
	cmd.Env = []string{"GORACE=atexit_sleep_ms=0", "TMPDIR=" + os.TempDir(), "HOME=" + profile, "XDG_STATE_HOME=" + profile, "FIXTURE_PROFILE=" + profile, "FIXTURE_URL=" + service.URL, "FIXTURE_NOW=" + now.Format(time.RFC3339Nano)}
	// Go sets this for instrumented children. Keep coverage output out of
	// both the synthetic profile and the CLI diagnostic stream.
	if dir := os.Getenv("GOCOVERDIR"); dir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	return cmd
}

// Manual single invocation:
// go test -c -o /tmp/tidal-fixture ./cmd/tidal
// /tmp/tidal-fixture -test.run='^TestFixtureCLI$' -- playlist add --help
func TestFixtureCLI(t *testing.T) {
	idx := slices.Index(os.Args, "--")
	if idx < 0 {
		t.Skip("subprocess only")
	}
	os.Exit(fixtureMain(os.Args[idx+1:]))
}

func fixtureMain(args []string) int {
	profile, base := os.Getenv("FIXTURE_PROFILE"), os.Getenv("FIXTURE_URL")
	now := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)
	if profile == "" {
		dir, err := os.MkdirTemp("", "tidal-fixture-*")
		if err != nil {
			return 1
		}
		defer os.RemoveAll(dir)
		profile = dir
		service := httptest.NewServer(http.NotFoundHandler())
		defer service.Close()
		base = service.URL
	} else {
		if !strings.HasPrefix(filepath.Clean(profile), filepath.Clean(os.TempDir())+string(os.PathSeparator)) {
			return 1
		}
		var err error
		now, err = time.Parse(time.RFC3339Nano, os.Getenv("FIXTURE_NOW"))
		if err != nil {
			return 1
		}
	}
	// This is a dedicated test process. Never inherit host settings, including
	// on manual invocations without a parent fixtureCommand.
	writeOption := os.Getenv("FIXTURE_WRITE")
	coverDir := os.Getenv("GOCOVERDIR")
	os.Clearenv()
	if coverDir != "" {
		if err := os.Setenv("GOCOVERDIR", coverDir); err != nil {
			return 1
		}
	}
	for _, key := range []string{"HOME", "XDG_STATE_HOME"} {
		if err := os.Setenv(key, profile); err != nil {
			return 1
		}
	}
	rt, err := fixtureRuntime(profile, base, now)
	if err != nil {
		return 1
	}
	defer rt.HTTP.CloseIdleConnections()
	configureWriteFixture(rt, writeOption)
	return process(rt, args)
}
