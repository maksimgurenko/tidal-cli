//go:build !validation

package main

import "tidal-cli/internal/cli"

// Signed-off service routes only. See dev/T52.md for variant coverage.
// No approval, retry or mutation path and no live edit capacity.
func buildPolicy() cli.Gates {
	return cli.Gates{Enabled: map[string]bool{
		"auth setup": true, "auth login": true, "auth status": true,
		"search track": true, "search track --isrc": true, "search artist": true,
		"search album": true, "search playlist": true, "suggest": true, "show": true,
		"artist releases": true, "album tracks": true,
		"similar": true, "similar track": true, "recommend": true,
		"mix list": true, "mix tracks": true, "mix tracks new-release": true,
		"playlist list": true, "playlist entries": true,
		"select": true, "select album": true,
	}}
}
