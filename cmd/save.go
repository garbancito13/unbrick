package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/garbancito13/unbrick/internal/config"
	"github.com/garbancito13/unbrick/internal/snapshot"
)

var saveLabel string

var saveCmd = &cobra.Command{
	Use:   "save",
	Short: "Snapshot current system state",
	Long: `Captures installed packages, enabled systemd services, and hashes of
tracked config files, then stores the result under ~/.unbrick/snapshots/.

save never modifies anything else on the system.`,
	RunE: runSave,
}

func init() {
	saveCmd.Flags().StringVar(&saveLabel, "name", "", "label for this snapshot (e.g. --name pre-upgrade)")
	rootCmd.AddCommand(saveCmd)
}

func runSave(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	start := time.Now()
	m, err := snapshot.Save(cmd.Context(), cfg, saveLabel)
	if err != nil {
		return err
	}
	elapsed := time.Since(start)

	fmt.Printf("Saved snapshot %s (%d packages, %d services, %d config files) in %s\n",
		m.ID, len(m.Packages), len(m.Services), len(m.Configs), elapsed.Round(time.Millisecond))
	if verbose {
		fmt.Printf("  stored at ~/.unbrick/snapshots/%s/manifest.json\n", m.ID)
	}
	return nil
}
