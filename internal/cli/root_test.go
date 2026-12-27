package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

type forbidden struct{}

func (forbidden) Read([]byte) (int, error) { panic("unexpected read") }

func invoke(args []string, g Gates, h map[string]Handler) (int, string, string) {
	var out, diag bytes.Buffer
	cmd := NewRoot(g, h)
	cmd.SetArgs(append([]string{}, args...))
	cmd.SetOut(&out)
	cmd.SetErr(&diag)
	cmd.SetIn(forbidden{})
	code := Status(&diag, cmd.ExecuteContext(context.Background()))
	return code, out.String(), diag.String()
}

func TestK12Help(t *testing.T) {
	doc, err := os.ReadFile("../../CLI.md")
	if err != nil {
		t.Fatal(err)
	}
	illustrated := []string{"", "playlist", "playlist add", "search", "search track"}
	groups := []string{"", "auth", "search", "playlist", "artist", "album", "mix", "collection", "analyze", "proposal"}
	paths := slices.Clone(groups)
	if len(commands) != 56 {
		t.Fatalf("got %d commands", len(commands))
	}
	for _, c := range commands {
		paths = append(paths, c.path)
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			forms := []string{"help " + path, path + " --help", path + " -h"}
			if slices.Contains(groups, path) {
				forms = append(forms, path)
			}
			var first string
			for idx, form := range forms {
				code, out, diag := invoke(strings.Fields(form), Gates{}, nil)
				if idx == 0 {
					first = out
				}
				if code != 0 || diag != "" || first != out || !strings.Contains(out, "Examples\n") || !strings.Contains(out, "--help") || !strings.Contains(out, "Usage  tidal "+path) {
					t.Fatalf("%s: %d %q %q", form, code, out, diag)
				}
				if slices.Contains(illustrated, path) && !strings.Contains(string(doc), "\n"+out+"```") {
					t.Fatalf("screen differs from CLI.md: %q", out)
				}
			}
		})
	}
}

func TestSyntax(t *testing.T) {
	examples := map[string]string{
		"playlst list":                     `error[UNKNOWN_COMMAND] Unknown "playlst". Try tidal playlist --help.`,
		"playlist add p8":                  "error[MISSING_INPUT] Supply TRACK... or --stdin. See tidal help playlist add.",
		"search track Run --all --limit 5": "error[OPTION_CONFLICT] Choose --all or --limit. See tidal help search track.",
		"search track Run --limit 0":       "error[INVALID_VALUE] --limit must be a positive integer. See tidal help search track.",
	}
	for _, s := range []string{
		"playlist nonsense", "help nonsense", "help playlist nonsense", "help playlist add extra",
		"search track", "search track a b", "search track a --isrc b", "search track --artist c --isrc b",
		"playlist add p8 --stdin 101", "playlist add p8 --at 0 101", "playlist add track:1 2", "playlist edit p8",
		"playlist move p8 --positions 2,02 --end", "playlist move p8 --positions 1 --before 1", "playlist move p8 --positions 1 --end --before 2",
		"playlist replace p8 --position 1 --entry e1 --with 1", "playlist merge p8 --name A", "playlist copy p8 --positions 1, --to p9",
		"playlist delete p8 --json --json", "playlist list --scope OWNED", "show 123", "show artist:1 --limit 2",
		"album tracks artist:1", "radio album:1", "similar playlist:1", "recommend artist:1", "suggest --bad", "collection check 101",
		"auth setup --country us --client-id ID", "auth login --access internal", "auth login --access user.read,",
		"select --from track:1", "select --from favorites --rules Gym", "select --from favorites --count 1 --duration 1m",
		"select --from favorites --section a:1m:1-2 --section a:2m:2-3", "select --from favorites --year 2020-2001",
		"select --from favorites --bpm 120-110", "select --from favorites --duration 9223372037s", "select --from favorites --duration 153722868m",
		"select --from favorites --section warm:1m:1-2 --bpm 1-2", "select --from favorites --max-popularity 1.01",
		"analyze coverage p7 --fields id,id", "analyze alternatives p7 --position -1",
	} {
		examples[s] = ""
	}
	for args, want := range examples {
		code, out, diag := invoke(strings.Fields(args), Gates{}, nil)
		if code != 2 || out != "" || strings.Count(diag, "error[") != 1 || want != "" && diag != want+"\n" {
			t.Errorf("%s: %d %q %q", args, code, out, diag)
		}
	}
}

func TestReferences(t *testing.T) {
	for _, s := range []string{"xyz-00", "track:xyz-00", "https://tidal.com/track/xyz-00?query=1#frag", "https://listen.tidal.com/browse/track/xyz-00"} {
		ref, err := ParseRef(s, "track")
		if err != nil || ref != (Ref{Kind: "track", ID: "xyz-00"}) {
			t.Error(s, ref, err)
		}
	}
	for _, s := range []string{"album:1", "https://tidal.com/artist/1", "https://tidal.com/track/1/2", "https://tidal.com/track/1%2F2", "http://tidal.com/track/1", "https://tidal.com.evil/track/1", "https://evil@tidal.com/track/1", "name:A"} {
		if _, err := ParseRef(s, "track"); err == nil {
			t.Error(s)
		}
	}
}

func TestInputsAndGates(t *testing.T) {
	g := Gates{Enabled: map[string]bool{"search track": true, "select": true, "collection list": true, "select favorites": true}}
	var calls []Input
	spy := func(ctx context.Context, in Input) error {
		calls = append(calls, in)
		_, err := io.WriteString(in.Streams.Out, "ok")
		return err
	}
	h := map[string]Handler{"search track": spy, "select": spy, "playlist add": spy, "proposal show": spy}
	for args, op := range map[string]string{"playlist add p7 --stdin": "playlist add", "select --from favorites --exclude similar:101": "similar", "search track --isrc XX": "search track --isrc"} {
		code, out, diag := invoke(strings.Fields(args), g, h)
		if code != 1 || out != "" || !strings.Contains(diag, op+" is disabled") || len(calls) != 0 {
			t.Error(args, code, out, diag)
		}
	}
	for _, args := range [][]string{{"search", "track", "--artist", "--help", "--", "-Run Me"}, {"select", "--from", "favorites", "--from", "favorites"}, {"proposal", "show", "ID"}} {
		code, out, diag := invoke(args, g, h)
		if code != 0 || out != "ok" || diag != "" {
			t.Fatal(args, code, out, diag)
		}
	}
	if len(calls) != 3 || calls[0].Value("artist") != "--help" || calls[0].Args[0] != "-Run Me" || len(calls[1].Options["from"]) != 2 {
		t.Error(calls)
	}
}

func TestExamples(t *testing.T) {
	for _, c := range commands {
		args := strings.Fields(c.example)
		switch c.path {
		case "search artist", "search playlist":
			args = []string{strings.Trim(c.example, `"`)}
		case "playlist edit":
			args = []string{"p8", "--name", "Morning Gym"}
		}
		_, wantHelp, err := c.parse(args)
		if err != nil || wantHelp {
			t.Errorf("%s %s: %v", c.path, c.example, err)
		}
	}
}

func TestStatus(t *testing.T) {
	for _, code := range []int{1, 2, 3, 4, 5, 6, 7, 8, 130} {
		if Status(io.Discard, Fail(code, "STOP", "Stopped.")) != code {
			t.Error(code)
		}
	}
	var diag bytes.Buffer
	if Status(&diag, errors.New("unsafe value")) != 1 || strings.Contains(diag.String(), "unsafe") {
		t.Error(diag.String())
	}
	if Status(io.Discard, context.Canceled) != 130 {
		t.Fail()
	}
}

func TestHelpReferenceExamplesParse(t *testing.T) {
	for _, c := range commands {
		if !strings.HasPrefix(c.usage, "REF") {
			continue
		}
		screen := help(c.path)
		_, tail, ok := strings.Cut(screen, "(")
		examples, _, end := strings.Cut(tail, ")")
		if !ok || !end {
			t.Fatal(screen)
		}
		for ref := range strings.SplitSeq(examples, ", ") {
			if _, _, err := c.parse([]string{ref}); err != nil {
				t.Fatal(c.path, ref, err)
			}
		}
		if c.path == "recommend" && (!strings.Contains(screen, "--exclude-artist accepts") || strings.Contains(screen, "album")) {
			t.Fatal(screen)
		}
	}
}
