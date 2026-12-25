//go:build !validation

package main

import "tidal-cli/internal/cli"

// Enable individual operations and measured limits only after live sign-off.
func buildPolicy() cli.Gates { return cli.Gates{} }
