// Package cmd implements unbrick's CLI commands via cobra.
package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var verbose bool

var rootCmd = &cobra.Command{
	Use:     "unbrick",
	Short:   "System state snapshot/diff/restore for Debian/Ubuntu — git status for your whole system",
	Version: "dev",
	Long: `unbrick tracks what changed on your system: installed packages, enabled
systemd services, and the contents of config files you care about.

It never touches the filesystem beyond ~/.unbrick — no Btrfs/LVM snapshots
required, just cheap, fast state comparisons.`,
	SilenceUsage: true,
}

// SetVersion overrides the version shown by `unbrick --version`. Called
// from main.go with a value injected at build time via -ldflags.
func SetVersion(v string) {
	rootCmd.Version = v
}

// Execute runs the root command. Called from main.go.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "print detailed output")
}
