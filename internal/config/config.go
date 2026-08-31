// Package config handles unbrick's persistent configuration at
// ~/.unbrick/config.yaml: which paths get tracked for config-file hashing,
// which patterns are ignored, and how many snapshots to retain.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config is the on-disk shape of ~/.unbrick/config.yaml.
type Config struct {
	// TrackedPaths are files/directories walked on `save` to hash config
	// files. Supports "~" expansion.
	TrackedPaths []string `yaml:"tracked_paths"`
	// IgnorePatterns are gitignore-style globs applied in addition to any
	// .unbrickignore file found under a tracked directory.
	IgnorePatterns []string `yaml:"ignore_patterns"`
	// RetentionCount is how many snapshots `save` keeps before pruning the
	// oldest. Zero or negative means unlimited.
	RetentionCount int `yaml:"retention_count"`
	// MaxFileSizeBytes is the size above which a tracked file is skipped
	// (treated as "too large to bother hashing/diffing").
	MaxFileSizeBytes int64 `yaml:"max_file_size_bytes"`
}

// Default returns the built-in defaults used when no config file exists yet.
func Default() Config {
	return Config{
		TrackedPaths: []string{
			"/etc",
			"~/.bashrc",
			"~/.profile",
			"~/.config",
		},
		IgnorePatterns: []string{
			"*.log",
			"*.sock",
			"*.pid",
			"*/cache/*",
			"*/Cache/*",
		},
		RetentionCount:   10,
		MaxFileSizeBytes: 2 * 1024 * 1024, // 2MB
	}
}

// Dir returns ~/.unbrick, creating it if necessary.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	dir := filepath.Join(home, ".unbrick")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

// SnapshotsDir returns ~/.unbrick/snapshots, creating it if necessary.
func SnapshotsDir() (string, error) {
	base, err := Dir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "snapshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

// BackupDir returns ~/.unbrick/pre-restore-backup, creating it if necessary.
func BackupDir() (string, error) {
	base, err := Dir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "pre-restore-backup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

// path returns ~/.unbrick/config.yaml.
func path() (string, error) {
	base, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "config.yaml"), nil
}

// Load reads ~/.unbrick/config.yaml, writing and returning the defaults if
// it doesn't exist yet.
func Load() (Config, error) {
	p, err := path()
	if err != nil {
		return Config{}, err
	}

	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		cfg := Default()
		if writeErr := Save(cfg); writeErr != nil {
			return Config{}, writeErr
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("reading %s: %w", p, err)
	}

	cfg := Default()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parsing %s: %w", p, err)
	}
	return cfg, nil
}

// Save writes cfg to ~/.unbrick/config.yaml.
func Save(cfg Config) error {
	p, err := path()
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", p, err)
	}
	return nil
}

// ExpandHome replaces a leading "~" in p with the user's home directory.
func ExpandHome(p string) string {
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if len(p) >= 2 && p[0] == '~' && p[1] == '/' {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
