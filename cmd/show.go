package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/garbancito13/unbrick/internal/snapshot"
)

var showJSON bool

var showCmd = &cobra.Command{
	Use:   "show [<snapshot-id>]",
	Short: "Print full manifest details for one snapshot",
	Long:  `Prints a snapshot's full contents. Defaults to the latest snapshot if no ID is given.`,
	Args:  cobra.MaximumNArgs(1),
	RunE:  runShow,
}

func init() {
	showCmd.Flags().BoolVar(&showJSON, "json", false, "output the raw manifest JSON")
	rootCmd.AddCommand(showCmd)
}

func runShow(cmd *cobra.Command, args []string) error {
	ref := ""
	if len(args) == 1 {
		ref = args[0]
	}

	m, err := snapshot.Resolve(ref)
	if err != nil {
		return err
	}

	if showJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(m)
	}

	fmt.Printf("Snapshot:  %s\n", m.ID)
	fmt.Printf("Timestamp: %s\n", m.Timestamp.Local().Format("2006-01-02 15:04:05 MST"))
	if m.Label != "" {
		fmt.Printf("Label:     %s\n", m.Label)
	}
	fmt.Println()

	fmt.Printf("Packages (%d):\n", len(m.Packages))
	for _, p := range m.Packages {
		fmt.Printf("  %s %s\n", p.Name, p.Version)
	}
	fmt.Println()

	fmt.Printf("Services enabled (%d):\n", len(m.Services))
	for _, s := range m.Services {
		fmt.Printf("  %s\n", s.Name)
	}
	fmt.Println()

	fmt.Printf("Tracked config files (%d):\n", len(m.Configs))
	for _, c := range m.Configs {
		fmt.Printf("  %s  %s  %s\n", c.Path, c.SHA256[:min(12, len(c.SHA256))], c.Mtime.Local().Format("2006-01-02 15:04:05"))
	}

	return nil
}
