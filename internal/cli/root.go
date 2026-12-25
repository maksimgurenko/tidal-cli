// Package cli owns argument parsing, terminal streams and exit conventions.
package cli

import "github.com/spf13/cobra"

// NewRoot builds the help-only command until the first use case is wired.
func NewRoot() *cobra.Command {
	return &cobra.Command{
		Use:           "tidal",
		Short:         "TIDAL CLI scaffold. Only help is available.",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
}
