// Package restore applies a snapshot's package, service, and config state
// onto the live system. It never acts without a plan being shown first, and
// package removals / config overwrites always require explicit
// confirmation (or --yes).
package restore

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/garbancito13/unbrick/internal/config"
	"github.com/garbancito13/unbrick/internal/diffengine"
	"github.com/garbancito13/unbrick/internal/objectstore"
	"github.com/garbancito13/unbrick/internal/snapshot"
)

// Category selects which parts of a plan to act on, via --only.
type Category string

const (
	CategoryPackages Category = "packages"
	CategoryServices Category = "services"
	CategoryConfigs  Category = "configs"
)

// Plan is a diff oriented for restore: Diff(live, target) so that "Added"
// means "the target snapshot has this, live doesn't — needs applying" and
// "Removed" means "live has this, the target snapshot didn't".
type Plan struct {
	Target *snapshot.Manifest
	Live   *snapshot.Manifest
	Diff   diffengine.Result
}

// BuildPlan captures live state and diffs it against the target snapshot.
func BuildPlan(ctx context.Context, cfg config.Config, target *snapshot.Manifest) (*Plan, error) {
	live, err := snapshot.Capture(ctx, cfg, "")
	if err != nil {
		return nil, err
	}
	live.ID = "live"

	return &Plan{
		Target: target,
		Live:   live,
		Diff:   diffengine.Diff(live, target),
	}, nil
}

// Includes reports whether cat should be acted on given an --only filter
// (empty filter means "everything").
func Includes(filter []Category, cat Category) bool {
	if len(filter) == 0 {
		return true
	}
	for _, c := range filter {
		if c == cat {
			return true
		}
	}
	return false
}

// InstallPackages runs `apt-get install` for the given packages, pinning
// versions where known. Requires root.
func InstallPackages(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	args := append([]string{"install", "-y"}, pkgs...)
	return runInherited("apt-get", args...)
}

// RemovePackages runs `apt-get remove` for the given package names.
// Requires root. Callers must have already confirmed with the user —
// this function does not prompt.
func RemovePackages(names []string) error {
	if len(names) == 0 {
		return nil
	}
	args := append([]string{"remove", "-y"}, names...)
	return runInherited("apt-get", args...)
}

// EnableServices runs `systemctl enable` for the given unit names.
func EnableServices(names []string) error {
	if len(names) == 0 {
		return nil
	}
	args := append([]string{"enable"}, names...)
	return runInherited("systemctl", args...)
}

// DisableServices runs `systemctl disable` for the given unit names.
func DisableServices(names []string) error {
	if len(names) == 0 {
		return nil
	}
	args := append([]string{"disable"}, names...)
	return runInherited("systemctl", args...)
}

func runInherited(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// BackupFile copies path's current content into
// ~/.unbrick/pre-restore-backup/<runID>/<path-with-slashes-escaped> before
// it gets overwritten. Missing files (nothing to back up) are a no-op.
func BackupFile(runID, path string) error {
	backupBase, err := config.BackupDir()
	if err != nil {
		return err
	}
	dest := filepath.Join(backupBase, runID, escapePath(path))

	src, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer src.Close()

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, src)
	return err
}

// escapePath turns an absolute path into a flat, collision-free filename
// component for the backup directory (slashes replaced, leading slash
// stripped).
func escapePath(p string) string {
	return strings.ReplaceAll(strings.TrimPrefix(p, "/"), "/", "__")
}

// RestoreConfigFile writes the stored content for hash back to path,
// creating parent directories as needed and preserving the mode of an
// existing file where possible.
func RestoreConfigFile(path, hash string) error {
	content, err := objectstore.ReadAll(hash)
	if err != nil {
		return fmt.Errorf("reading stored content for %s: %w", path, err)
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode()
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, mode)
}

// DeleteConfigFile removes a file that the target snapshot doesn't track,
// after the caller has confirmed. Missing files are a no-op.
func DeleteConfigFile(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// TextDiff returns a unified diff between the live file at path and the
// stored content for targetHash, using the system `diff` tool if available.
// Falls back to a short summary if `diff` isn't installed or either side
// is missing content.
func TextDiff(path, targetHash string) (string, error) {
	newContent, err := objectstore.ReadAll(targetHash)
	if err != nil {
		return "", err
	}

	oldContent, readErr := os.ReadFile(path)
	oldExists := readErr == nil

	if _, err := exec.LookPath("diff"); err != nil {
		return summaryDiff(oldContent, oldExists, newContent), nil
	}

	tmpDir, err := os.MkdirTemp("", "unbrick-diff-*")
	if err != nil {
		return summaryDiff(oldContent, oldExists, newContent), nil
	}
	defer os.RemoveAll(tmpDir)

	oldPath := filepath.Join(tmpDir, "current")
	newPath := filepath.Join(tmpDir, "snapshot")
	if !oldExists {
		oldContent = nil
	}
	if err := os.WriteFile(oldPath, oldContent, 0o644); err != nil {
		return summaryDiff(oldContent, oldExists, newContent), nil
	}
	if err := os.WriteFile(newPath, newContent, 0o644); err != nil {
		return summaryDiff(oldContent, oldExists, newContent), nil
	}

	out, _ := exec.Command("diff", "-u", oldPath, newPath).Output()
	// diff exits 1 when files differ — that's expected, not an error.
	text := strings.ReplaceAll(string(out), oldPath, path+" (current)")
	text = strings.ReplaceAll(text, newPath, path+" (snapshot)")
	if text == "" {
		return "(no textual difference)", nil
	}
	return text, nil
}

func summaryDiff(oldContent []byte, oldExists bool, newContent []byte) string {
	oldHash := "n/a"
	if oldExists {
		sum := sha256.Sum256(oldContent)
		oldHash = hex.EncodeToString(sum[:])[:12]
	}
	sum := sha256.Sum256(newContent)
	newHash := hex.EncodeToString(sum[:])[:12]
	return fmt.Sprintf("('diff' not available for a line-by-line view)\n  current: %s, %d bytes\n  snapshot: %s, %d bytes\n",
		oldHash, len(oldContent), newHash, len(newContent))
}

// PromptFileChoice asks restore/skip/diff for one config file and returns
// the user's choice. It loops on "diff" until restore or skip is chosen.
func PromptFileChoice(r *bufio.Reader, w io.Writer, path string, showDiff func() (string, error)) (restore bool, err error) {
	for {
		fmt.Fprintf(w, "  %s — [r]estore / [s]kip / [d]iff? ", path)
		line, readErr := r.ReadString('\n')
		if readErr != nil && line == "" {
			return false, readErr
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "r", "restore":
			return true, nil
		case "s", "skip", "":
			return false, nil
		case "d", "diff":
			text, err := showDiff()
			if err != nil {
				fmt.Fprintf(w, "    (couldn't diff: %v)\n", err)
				continue
			}
			fmt.Fprintln(w, text)
		default:
			fmt.Fprintln(w, "    please answer r, s, or d")
		}
	}
}

// Confirm asks a yes/no question and returns the answer. Empty input (bare
// enter) counts as "no".
func Confirm(r *bufio.Reader, w io.Writer, question string) (bool, error) {
	fmt.Fprintf(w, "%s [y/N] ", question)
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}
