package main

import (
	"context"

	"tidal-cli/internal/cli"
)

func init() {
	for _, path := range []string{"analyze duplicates", "analyze availability", "analyze alternatives"} {
		register(path, maintenance)
	}
}

func maintenance(ctx context.Context, rt *runtime, in cli.Input) error {
	return withAnalysis(ctx, rt, in, cli.Maintenance)
}
