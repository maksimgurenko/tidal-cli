//go:build validation

package main

import "tidal-cli/internal/cli"

// Separate real-adapter validation build. Populate only with the authorized
// check and its proven prerequisites during T52. No runtime override.
func buildPolicy() cli.Gates { return cli.Gates{} }
