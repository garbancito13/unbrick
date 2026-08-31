package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/garbancito13/unbrick/internal/config"
	"github.com/garbancito13/unbrick/internal/output"
	"github.com/garbancito13/unbrick/internal/restore"
	"github.com/garbancito13/unbrick/internal/snapshot"
)

var (
	restoreDryRun bool
	restoreYes    bool
	restoreOnly   []string
)

var restoreCmd = &cobra.Command{
	Use:   "restore [<snapshot-id>]",
	Short: "Restore system state to match a snapshot",
	Long: `Shows a full plan of what would change to bring the live system back to a
snapshot's state, then asks for confirmation before touching anything.

Packages: missing ones are installed (pinned to the snapshot's version where
possible); packages present now but absent from the snapshot are listed and
require confirmation before removal - never removed automatically.

Configs: for each changed or missing tracked file you choose restore, skip,
or diff, one file at a time. The current version is always backed up to
~/.unbrick/pre-restore-backup/ before being overwritten.

Services: re-enables/disables systemd units to match the snapshot.

Package installs/removals and service changes need root - run restore
itself with sudo, or just review the plan with --dry-run first.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runRestore,
}

func init() {
	restoreCmd.Flags().BoolVar(&restoreDryRun, "dry-run", false, "show the plan without changing anything")
	restoreCmd.Flags().BoolVar(&restoreYes, "yes", false, "don't prompt for confirmation (still lists removals before acting)")
	restoreCmd.Flags().StringSliceVar(&restoreOnly, "only", nil, "restrict to one or more of: packages,services,configs")
	rootCmd.AddCommand(restoreCmd)
}

func runRestore(cmd *cobra.Command, args []string) error {
	ref := ""
	if len(args) == 1 {
		ref = args[0]
	}

	var only []restore.Category
	for _, c := range restoreOnly {
		cat := restore.Category(strings.TrimSpace(c))
		switch cat {
		case restore.CategoryPackages, restore.CategoryServices, restore.CategoryConfigs:
			only = append(only, cat)
		default:
			return fmt.Errorf("invalid --only value %q (want packages, services, or configs)", c)
		}
	}

	target, err := snapshot.Resolve(ref)
	if err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	fmt.Printf("Building restore plan against snapshot %s...\n", target.ID)
	plan, err := restore.BuildPlan(cmd.Context(), cfg, target)
	if err != nil {
		return err
	}

	if !plan.Diff.HasChanges() {
		fmt.Println("Live state already matches this snapshot — nothing to do.")
		return nil
	}

	fmt.Println()
	output.PrintDiff(os.Stdout, plan.Diff)

	if restoreDryRun {
		fmt.Println("(dry run — no changes made)")
		return nil
	}

	reader := bufio.NewReader(os.Stdin)
	runID := time.Now().UTC().Format("20060102-150405")

	if restore.Includes(only, restore.CategoryPackages) {
		if err := applyPackages(reader, plan); err != nil {
			return err
		}
	}
	if restore.Includes(only, restore.CategoryServices) {
		if err := applyServices(reader, plan); err != nil {
			return err
		}
	}
	if restore.Includes(only, restore.CategoryConfigs) {
		if err := applyConfigs(reader, runID, plan); err != nil {
			return err
		}
	}

	return nil
}

func applyPackages(reader *bufio.Reader, plan *restore.Plan) error {
	pd := plan.Diff.Packages
	if len(pd.Added) == 0 && len(pd.Changed) == 0 && len(pd.Removed) == 0 {
		return nil
	}

	var toInstall []string
	for _, p := range pd.Added {
		toInstall = append(toInstall, fmt.Sprintf("%s=%s", p.Name, p.Version))
	}
	for _, c := range pd.Changed {
		toInstall = append(toInstall, fmt.Sprintf("%s=%s", c.Name, c.NewVersion))
	}

	if len(toInstall) > 0 {
		fmt.Printf("\nWill install/pin %d package(s):\n", len(toInstall))
		for _, p := range toInstall {
			fmt.Printf("  %s\n", p)
		}
		ok := restoreYes
		if !ok {
			var err error
			ok, err = restore.Confirm(reader, os.Stdout, "Proceed with package install?")
			if err != nil {
				return err
			}
		}
		if ok {
			if err := restore.InstallPackages(toInstall); err != nil {
				fmt.Fprintf(os.Stderr, "warning: package install failed: %v\n", err)
			}
		} else {
			fmt.Println("Skipped package install.")
		}
	}

	if len(pd.Removed) > 0 {
		fmt.Printf("\n%d package(s) are installed now but weren't in this snapshot:\n", len(pd.Removed))
		var names []string
		for _, p := range pd.Removed {
			fmt.Printf("  %s %s\n", p.Name, p.Version)
			names = append(names, p.Name)
		}
		ok := false
		if restoreYes {
			// --yes still requires an explicit, separate confirmation for
			// removals — this is the one thing restore never does
			// silently even non-interactively.
			fmt.Println("(--yes does not auto-remove packages; skipping removal. Re-run interactively to remove.)")
		} else {
			var err error
			ok, err = restore.Confirm(reader, os.Stdout, "Remove these packages to match the snapshot?")
			if err != nil {
				return err
			}
		}
		if ok {
			if err := restore.RemovePackages(names); err != nil {
				fmt.Fprintf(os.Stderr, "warning: package removal failed: %v\n", err)
			}
		} else if !restoreYes {
			fmt.Println("Skipped package removal.")
		}
	}

	return nil
}

func applyServices(reader *bufio.Reader, plan *restore.Plan) error {
	sd := plan.Diff.Services
	if len(sd.Enabled) == 0 && len(sd.Disabled) == 0 {
		return nil
	}

	fmt.Println("\nService changes:")
	for _, s := range sd.Enabled {
		fmt.Printf("  enable  %s\n", s)
	}
	for _, s := range sd.Disabled {
		fmt.Printf("  disable %s\n", s)
	}

	ok := restoreYes
	if !ok {
		var err error
		ok, err = restore.Confirm(reader, os.Stdout, "Apply service changes?")
		if err != nil {
			return err
		}
	}
	if !ok {
		fmt.Println("Skipped service changes.")
		return nil
	}
	if err := restore.EnableServices(sd.Enabled); err != nil {
		fmt.Fprintf(os.Stderr, "warning: enabling services failed: %v\n", err)
	}
	if err := restore.DisableServices(sd.Disabled); err != nil {
		fmt.Fprintf(os.Stderr, "warning: disabling services failed: %v\n", err)
	}
	return nil
}

func applyConfigs(reader *bufio.Reader, runID string, plan *restore.Plan) error {
	cd := plan.Diff.Configs
	if len(cd.Added) == 0 && len(cd.Modified) == 0 {
		if len(cd.Removed) > 0 {
			fmt.Printf("\n%d tracked file(s) exist now but weren't in this snapshot (left untouched):\n", len(cd.Removed))
			for _, f := range cd.Removed {
				fmt.Printf("  %s\n", f.Path)
			}
		}
		return nil
	}

	fmt.Println("\nConfig files to restore (one at a time):")
	restoreOne := func(path, hash string) error {
		if err := restore.BackupFile(runID, path); err != nil {
			return fmt.Errorf("backing up %s: %w", path, err)
		}
		if err := restore.RestoreConfigFile(path, hash); err != nil {
			return err
		}
		fmt.Printf("    restored %s (previous version backed up)\n", path)
		return nil
	}

	for _, c := range cd.Modified {
		targetHash := c.NewSHA256
		wantRestore, err := restore.PromptFileChoice(reader, os.Stdout, c.Path, func() (string, error) {
			return restore.TextDiff(c.Path, targetHash)
		})
		if err != nil {
			return err
		}
		if wantRestore {
			if err := restoreOne(c.Path, targetHash); err != nil {
				fmt.Fprintf(os.Stderr, "warning: %v\n", err)
			}
		}
	}
	for _, f := range cd.Added {
		hash := f.SHA256
		wantRestore, err := restore.PromptFileChoice(reader, os.Stdout, f.Path, func() (string, error) {
			return restore.TextDiff(f.Path, hash)
		})
		if err != nil {
			return err
		}
		if wantRestore {
			if err := restoreOne(f.Path, hash); err != nil {
				fmt.Fprintf(os.Stderr, "warning: %v\n", err)
			}
		}
	}

	if len(cd.Removed) > 0 {
		fmt.Printf("\n%d tracked file(s) exist now but weren't in this snapshot (left untouched):\n", len(cd.Removed))
		for _, f := range cd.Removed {
			fmt.Printf("  %s\n", f.Path)
		}
	}

	return nil
}
