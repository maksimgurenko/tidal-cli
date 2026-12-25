package store

import (
	"bufio"
	"database/sql"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func isolate(t *testing.T) string {
	t.Helper()
	base := filepath.Join(t.TempDir(), "state ?#%")
	t.Setenv("XDG_STATE_HOME", base)
	t.Setenv("HOME", t.TempDir())
	return filepath.Join(base, "tidal-cli")
}

func openProfile(t *testing.T) *Profile {
	t.Helper()
	p, err := Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	return p
}

func TestStateDir(t *testing.T) {
	dir := isolate(t)
	if got, err := stateDir(); err != nil || got != dir {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, value := range []string{"", "relative"} {
		t.Setenv("XDG_STATE_HOME", value)
		want := filepath.Join(os.Getenv("HOME"), ".local", "state", "tidal-cli")
		if got, err := stateDir(); err != nil || got != want {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	t.Setenv("HOME", "")
	if _, err := stateDir(); err == nil {
		t.Fatal("missing HOME accepted")
	}
}

func checkModes(t *testing.T, dir string) {
	t.Helper()
	for name, mode := range map[string]os.FileMode{dir: 0700, filepath.Join(dir, "state.db"): 0600} {
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("%s mode %v, want %v", name, info.Mode(), mode)
		}
	}
}

func TestMigrations(t *testing.T) {
	dir := isolate(t)
	t.Run("initialize", func(t *testing.T) {
		p := openProfile(t)
		checkModes(t, dir)
		if err := p.migrate(t.Context(), migrations); err != nil {
			t.Fatal(err)
		}
		steps := append([]string{}, migrations...)
		steps = append(steps, "CREATE TABLE injected(x)", "invalid SQL")
		if err := p.migrate(t.Context(), steps); err == nil {
			t.Fatal("failed migration succeeded")
		}
	})
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "state.db"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Run("reopen", func(t *testing.T) {
		p := openProfile(t)
		checkModes(t, dir)
		var version, count int
		if err := p.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != len(migrations) {
			t.Fatalf("version %d, %v", version, err)
		}
		if err := p.db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='injected'").Scan(&count); err != nil || count != 0 {
			t.Fatalf("injected tables %d, %v", count, err)
		}
		if _, err := p.db.Exec("PRAGMA user_version=2147483647"); err != nil {
			t.Fatal(err)
		}
	})
	if p, err := Open(t.Context()); err == nil {
		p.Close()
		t.Fatal("future schema accepted")
	}
}

func TestJ11FailedCommitPreservesPriorState(t *testing.T) {
	isolate(t)
	t.Run("record", func(t *testing.T) {
		p := openProfile(t)
		ctx := t.Context()
		if err := p.atomic(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "CREATE TABLE marker(value TEXT); INSERT INTO marker VALUES('checking')")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("injected failure")
		err := p.atomic(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, "UPDATE marker SET value='stale'"); err != nil {
				return err
			}
			return failure
		})
		if !errors.Is(err, failure) {
			t.Fatal(err)
		}
	})
	p := openProfile(t)
	var got string
	if err := p.db.QueryRow("SELECT value FROM marker").Scan(&got); err != nil || got != "checking" {
		t.Fatalf("marker %q, %v", got, err)
	}
}

func TestStorageFailureUnlocks(t *testing.T) {
	dir := isolate(t)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "state.db")
	if err := os.Symlink(filepath.Join(dir, "other"), file); err != nil {
		t.Fatal(err)
	}
	if p, err := Open(t.Context()); err == nil || errors.Is(err, ErrBusy) {
		if p != nil {
			p.Close()
		}
		t.Fatalf("unexpected error %v", err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	openProfile(t)
}

func TestK16Contention(t *testing.T) {
	for _, holder := range []string{"profile", "sqlite"} {
		t.Run(holder, func(t *testing.T) {
			dir := isolate(t)
			t.Run("create", func(t *testing.T) { openProfile(t) })
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHolder$")
			cmd.Env = []string{"XDG_STATE_HOME=" + filepath.Dir(dir), "TIDAL_CLI_TEST_LOCK_HOLDER=" + holder}
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stderr = os.Stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			defer func() {
				if cmd.ProcessState == nil {
					cmd.Process.Kill()
					cmd.Wait()
				}
			}()
			if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
				t.Fatalf("holder %q, %v", line, err)
			}
			// Release even if a regression makes acquisition block indefinitely.
			watchdog := time.AfterFunc(5*time.Second, func() { cmd.Process.Kill() })
			defer watchdog.Stop()
			start := time.Now()
			if p, err := Open(t.Context()); !errors.Is(err, ErrBusy) {
				if p != nil {
					p.Close()
				}
				t.Fatalf("want BUSY, got %v", err)
			}
			if time.Since(start) > time.Second {
				t.Fatal("waited for contention")
			}
			if holder == "profile" {
				if err := cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				if err := cmd.Wait(); err == nil {
					t.Fatal("expected killed holder")
				}
			} else {
				in.Close()
				if err := cmd.Wait(); err != nil {
					t.Fatal(err)
				}
			}
			openProfile(t)
			checkModes(t, dir)
		})
	}
}

func TestHolder(t *testing.T) {
	switch os.Getenv("TIDAL_CLI_TEST_LOCK_HOLDER") {
	case "profile":
		openProfile(t)
	case "sqlite":
		dir, err := stateDir()
		if err != nil {
			t.Fatal(err)
		}
		u := url.URL{Scheme: "file", Path: filepath.Join(dir, "state.db"), RawQuery: "mode=rw"}
		db, err := sql.Open("sqlite", u.String())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("ROLLBACK")
	default:
		t.Skip("subprocess only")
	}
	os.Stdout.WriteString("ready\n")
	io.Copy(io.Discard, os.Stdin)
}
