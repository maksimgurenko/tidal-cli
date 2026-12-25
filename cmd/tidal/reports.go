package main

import (
	"context"

	"tidal-cli/internal/cli"
)

func init() {
	for _, name := range []string{"summary", "tempo", "artists", "releases", "compare", "reuse", "coverage"} {
		register("analyze "+name, func(ctx context.Context, rt *runtime, in cli.Input) error {
			return withAnalysis(ctx, rt, in, cli.Reports)
		})
	}
}
