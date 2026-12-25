package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestT19Instructions(t *testing.T) {
	c := commands[slices.IndexFunc(commands, func(c command) bool { return c.path == "select" })]
	if !strings.Contains(c.help(), "cannot be removed, renamed or overwritten") {
		t.Fatal(c.help())
	}
	args := strings.Fields(" --from artist:7 --exclude favorites --from playlist:p4 --max-popularity .5 --clean --exclude-artist https://tidal.com/artist/8?tracking=discard --exclude-artist artist:9 --duplicates keep --space-artists --section warm:1m:90-110 --section cool:4m:80-90 --order bpm --save-rules Gym --fields title --json --no-prompt")
	in, _, err := c.parse(args)
	if err != nil {
		t.Fatal(err)
	}
	stored := in.RuleArgs()
	if strings.Contains(strings.Join(stored, " "), "tracking") || !slices.Contains(stored, "artist:8") {
		t.Fatal(stored)
	}
	restored, _, err := c.parse(stored)
	if err != nil || restored.Has("save-rules") || restored.Has("fields") || restored.Has("json") || restored.Has("no-prompt") {
		t.Fatal(stored, err)
	}
	a, err := in.SelectionRules()
	if err != nil {
		t.Fatal(err)
	}
	b, err := restored.SelectionRules()
	if err != nil || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(in.SelectionSources, restored.SelectionSources) {
		t.Fatal(stored, err)
	}
}
