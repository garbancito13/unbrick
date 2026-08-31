package cmd

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/garbancito13/unbrick/internal/config"
	"github.com/garbancito13/unbrick/internal/diffengine"
	"github.com/garbancito13/unbrick/internal/output"
	"github.com/garbancito13/unbrick/internal/snapshot"
)

var (
	diffAgainst string
	diffJSON    bool
)

var diffCmd = &cobra.Command{
	Use:   "diff [<snapshot-id>]",
	Short: "Show what changed",
	Long: `Compares two states and shows package, service, and config differences.

With no arguments, diffs the latest snapshot against current live system
state. Pass a snapshot ID to diff that snapshot against live state instead,
or add --against to compare two stored snapshots without touching live
state at all.

diff never modifies anything — it's purely read-only.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runDiff,
}

func init() {
	diffCmd.Flags().StringVar(&diffAgainst, "against", "", "compare against this stored snapshot instead of live state")
	diffCmd.Flags().BoolVar(&diffJSON, "json", false, "output machine-readable JSON")
	rootCmd.AddCommand(diffCmd)
}

func runDiff(cmd *cobra.Command, args []string) error {
	ref := ""
	if len(args) == 1 {
		ref = args[0]
	}

	oldManifest, err := snapshot.Resolve(ref)
	if err != nil {
		return err
	}

	var newManifest *snapshot.Manifest
	if diffAgainst != "" {
		newManifest, err = snapshot.Resolve(diffAgainst)
		if err != nil {
			return err
		}
	} else {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		newManifest, err = snapshot.Capture(cmd.Context(), cfg, "")
		if err != nil {
			return err
		}
		newManifest.ID = "live"
	}

	result := diffengine.Diff(oldManifest, newManifest)

	if diffJSON {
		return output.PrintDiffJSON(os.Stdout, result)
	}
	output.PrintDiff(os.Stdout, result)
	return nil
}
