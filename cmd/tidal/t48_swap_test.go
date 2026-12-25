package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/library"
	"tidal-cli/internal/review"
)

// Wrap ReadPage above its per-request timeout. No HTTP call is active at
// the barrier. Both ends of the handshake are private inherited descriptors.
type pausedPages struct {
	library.Reader
	paused bool
}

func (p *pausedPages) ReadPage(ctx context.Context, q library.Query, link string) (library.Page, error) {
	if !p.paused && q.Path == "/v2/playlists/p7/relationships/items" && link != "" {
		p.paused = true
		ready, resume := os.NewFile(3, "ready"), os.NewFile(4, "resume")
		defer ready.Close()
		defer resume.Close()
		if _, err := ready.Write([]byte{1}); err != nil {
			return library.Page{}, err
		}
		var b [1]byte
		if _, err := io.ReadFull(resume, b[:]); err != nil || b[0] != 1 {
			return library.Page{}, errors.New("swap not verified")
		}
	}
	return p.Reader.ReadPage(ctx, q, link)
}

func pauseApproval(a *review.Approval) {
	live := a.Live
	a.Live = func(ctx context.Context) (review.Observation, error) {
		o, err := live(ctx)
		if err == nil {
			e := o.Evidence.(library.Evidence)
			e.Personal.Reader = &pausedPages{Reader: e.Personal.Reader}
			o.Evidence = e
		}
		return o, err
	}
}

func (f *editRecorder) swap(t *testing.T) {
	other := f.disposable.editor(t)
	if other.profile == f.profile {
		t.Fatal("shared profile")
	}
	const ab = a48 + " " + b48
	const ba = b48 + " " + a48
	p := f.preview(t, "remove p7 --positions 3", "remove", ab)
	ready, signal, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	defer signal.Close()
	wait, resume, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer wait.Close()
	defer resume.Close()
	f.Lock()
	f.pages = nil
	sent := len(f.writes)
	f.Unlock()
	checkEditGrants(t, f.catalogFixture, p.Target)
	start := time.Now()
	cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", p.ID, "--json")
	cmd.Env = append(cmd.Env, "FIXTURE_WRITE=pause-page")
	cmd.ExtraFiles = []*os.File{signal, wait}
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	signal.Close()
	wait.Close()
	if err := ready.SetReadDeadline(start.Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := io.ReadFull(ready, b[:]); err != nil || b[0] != 1 {
		t.Fatal("no pause", err)
	}
	f.Lock()
	first := slices.Clone(f.pages)
	f.Unlock()
	if !slices.Equal(first, []string{ab}) {
		t.Fatal(first)
	}
	change := other.preview(t, "move p7 --positions 2 --before 1", "move", ba+" 101/slot-3")
	other.verify(t, change, "approve "+change.ID, ba+" 101/slot-3")
	if time.Since(start) >= time.Hour {
		t.Fatal("swap missed deadline")
	}
	if _, err := resume.Write(b[:]); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || cmd.ProcessState.ExitCode() != 5 || out.Len() != 0 || !strings.Contains(diag.String(), "error[STALE]") {
		t.Fatal(err, out.String(), diag.String())
	}
	f.Lock()
	pages := slices.Clone(f.pages)
	sends := len(f.writes) - sent
	f.Unlock()
	if sends != 0 || !slices.Equal(pages, []string{ab, "101/slot-3", ba, "101/slot-3"}) {
		t.Fatal(sends, pages)
	}
	t.Logf("stale %s, pages %q, %d sends in %s", p.ID, pages, sends, time.Since(start))
	restore := other.preview(t, "move p7 --positions 2 --before 1", "move", aba48)
	other.verify(t, restore, "approve "+restore.ID, aba48)
	f.run(t, 4, "proposal", "approve", p.ID)
	f.run(t, 4, "proposal", "retry", p.ID)
	readOrder(t, f.catalogFixture, "p7", aba48)
}
