package snapshot

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/garbancito13/unbrick/internal/config"
)

const timestampFormat = "20060102-150405"

var idSanitizer = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// Capture builds a Manifest from live system state without touching disk
// under ~/.unbrick. Used by both `save` (to persist it) and `diff`/`restore`
// (to compare against it without saving).
func Capture(ctx context.Context, cfg config.Config, label string) (*Manifest, error) {
	pkgs, err := CapturePackages(ctx)
	if err != nil {
		return nil, fmt.Errorf("capturing packages: %w", err)
	}
	svcs, err := CaptureServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("capturing services: %w", err)
	}
	configs, err := CaptureConfigs(cfg)
	if err != nil {
		return nil, fmt.Errorf("capturing config files: %w", err)
	}

	now := time.Now().UTC()
	id := now.Format(timestampFormat)
	if label != "" {
		id += "-" + idSanitizer.ReplaceAllString(label, "-")
	}

	return &Manifest{
		ID:        id,
		Timestamp: now,
		Label:     label,
		Packages:  pkgs,
		Services:  svcs,
		Configs:   configs,
	}, nil
}

// Save captures current state and writes it to
// ~/.unbrick/snapshots/<id>/manifest.json, then prunes old snapshots per
// cfg.RetentionCount.
func Save(ctx context.Context, cfg config.Config, label string) (*Manifest, error) {
	m, err := Capture(ctx, cfg, label)
	if err != nil {
		return nil, err
	}

	snapDir, err := config.SnapshotsDir()
	if err != nil {
		return nil, err
	}

	dest := filepath.Join(snapDir, m.ID)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, fmt.Errorf("creating snapshot dir: %w", err)
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshaling manifest: %w", err)
	}

	tmp := filepath.Join(dest, "manifest.json.tmp")
	final := filepath.Join(dest, "manifest.json")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, fmt.Errorf("writing manifest: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return nil, fmt.Errorf("finalizing manifest: %w", err)
	}

	if err := prune(snapDir, cfg.RetentionCount); err != nil {
		// Prune failures shouldn't fail the save itself — the snapshot
		// that matters just got written successfully.
		fmt.Fprintf(os.Stderr, "warning: pruning old snapshots: %v\n", err)
	}

	return m, nil
}

// prune keeps only the newest `keep` snapshots in dir, deleting the rest.
// keep <= 0 means unlimited (no pruning).
func prune(dir string, keep int) error {
	if keep <= 0 {
		return nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids) // timestamp-prefixed IDs sort chronologically

	if len(ids) <= keep {
		return nil
	}

	toRemove := ids[:len(ids)-keep]
	for _, id := range toRemove {
		if err := os.RemoveAll(filepath.Join(dir, id)); err != nil {
			return fmt.Errorf("removing snapshot %s: %w", id, err)
		}
	}
	return nil
}

// List returns summaries of all stored snapshots, newest first.
func List() ([]Summary, error) {
	snapDir, err := config.SnapshotsDir()
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(snapDir)
	if err != nil {
		return nil, err
	}

	var out []Summary
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := Load(e.Name())
		if err != nil {
			continue // skip corrupt/partial snapshot dirs
		}
		out = append(out, Summary{
			ID:        m.ID,
			Timestamp: m.Timestamp,
			Label:     m.Label,
			Packages:  len(m.Packages),
			Services:  len(m.Services),
			Configs:   len(m.Configs),
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.After(out[j].Timestamp) })
	return out, nil
}

// Load reads a snapshot's manifest.json by its exact ID.
func Load(id string) (*Manifest, error) {
	snapDir, err := config.SnapshotsDir()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(filepath.Join(snapDir, id, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("reading snapshot %s: %w", id, err)
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parsing snapshot %s: %w", id, err)
	}
	return &m, nil
}

// Resolve turns a user-supplied snapshot reference into a full manifest.
// "" or "latest" resolves to the most recent snapshot; anything else is
// matched as an exact ID or, failing that, a unique prefix.
func Resolve(ref string) (*Manifest, error) {
	if ref == "" || ref == "latest" {
		summaries, err := List()
		if err != nil {
			return nil, err
		}
		if len(summaries) == 0 {
			return nil, fmt.Errorf("no snapshots found — run 'unbrick save' first")
		}
		return Load(summaries[0].ID)
	}

	if m, err := Load(ref); err == nil {
		return m, nil
	}

	summaries, err := List()
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, s := range summaries {
		if strings.HasPrefix(s.ID, ref) {
			matches = append(matches, s.ID)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no snapshot matching %q", ref)
	case 1:
		return Load(matches[0])
	default:
		return nil, fmt.Errorf("ambiguous snapshot reference %q, matches: %s", ref, strings.Join(matches, ", "))
	}
}
