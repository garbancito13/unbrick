// Package snapshot captures and persists point-in-time system state:
// installed packages, enabled systemd services, and hashes of tracked
// config files.
package snapshot

import "time"

// Package is one dpkg-tracked package and its installed version.
type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Service is one systemd unit and the enablement state it was captured in.
// Today only "enabled" units are captured, but the field is kept generic so
// disabled/masked tracking can be added later without a manifest format
// change.
type Service struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// ConfigFile is one tracked file's content fingerprint at snapshot time.
type ConfigFile struct {
	Path   string    `json:"path"` // absolute path
	SHA256 string    `json:"sha256"`
	Mtime  time.Time `json:"mtime"`
	Size   int64     `json:"size"`
}

// Manifest is the full state captured by `unbrick save`.
type Manifest struct {
	ID        string       `json:"id"`
	Timestamp time.Time    `json:"timestamp"`
	Label     string       `json:"label,omitempty"`
	Packages  []Package    `json:"packages"`
	Services  []Service    `json:"services"`
	Configs   []ConfigFile `json:"configs"`
}

// Summary is the lightweight stats shown by `unbrick list`.
type Summary struct {
	ID        string
	Timestamp time.Time
	Label     string
	Packages  int
	Services  int
	Configs   int
}
