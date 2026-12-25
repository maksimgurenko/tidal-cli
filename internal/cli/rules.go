package cli

import (
	"context"
	"fmt"
	"strings"

	"tidal-cli/internal/library"
)

const ruleOptions = "exclude-artist key scale year max-popularity clean max-per-artist space-artists duplicates order bpm duration count section"

// RuleArgs keeps source interleaving, repeated filters and decimal spellings.
// Never persist a whole invocation, presentation settings or link parameters.
func (in Input) RuleArgs() []string {
	var args []string
	for _, s := range in.SelectionSources {
		key := "--from"
		if s.Excluded {
			key = "--exclude"
		}
		args = append(args, key, s.Source)
	}
	for _, key := range strings.Fields(ruleOptions) {
		for _, v := range in.Options[key] {
			args = append(args, "--"+key)
			if optionValues[key] != "" {
				if key == "exclude-artist" && strings.Contains(v, "://") {
					ref, _ := ParseRef(v, "artist")
					v = "artist:" + ref.ID
				}
				args = append(args, v)
			}
		}
	}
	return args
}

func (in Input) ResolveRules(ctx context.Context, repo library.RuleStore, account string) (Input, error) {
	name := in.Value("rules")
	if in.Has("save-rules") {
		name = in.Value("save-rules")
	}
	args, err := repo.LoadRules(ctx, account, name)
	if err != nil {
		return in, err
	}
	if in.Has("save-rules") {
		if args == nil {
			return in, nil
		}
		for n := 2; ; n++ {
			alternative := fmt.Sprintf("%s %d", name, n)
			used, err := repo.LoadRules(ctx, account, alternative)
			if err != nil {
				return in, err
			}
			if used == nil {
				return in, Fail(2, "RULES_EXIST", "Name already used on this account. Try --save-rules "+Quote(alternative)+".")
			}
		}
	}
	if args == nil {
		return in, Fail(4, "RULES_NOT_FOUND", "No saved rules by that name on this account.")
	}
	spec := command{path: "select", options: "from exclude " + ruleOptions}
	saved, help, err := spec.parse(args)
	if err != nil || help || saved.Has("json") || saved.Has("no-prompt") {
		return in, Fail(1, "INVALID_RULES", "Saved selection instructions are invalid.")
	}
	saved.Streams = in.Streams
	for _, key := range []string{"fields", "json", "no-prompt"} {
		if in.Has(key) {
			saved.Options[key] = in.Options[key]
		}
	}
	return saved, nil
}
