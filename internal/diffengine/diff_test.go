package diffengine

import (
	"testing"
	"time"

	"github.com/garbancito13/unbrick/internal/snapshot"
)

func mustFind[T any](t *testing.T, items []T, match func(T) bool) T {
	t.Helper()
	for _, it := range items {
		if match(it) {
			return it
		}
	}
	t.Fatalf("no matching item found")
	var zero T
	return zero
}

func TestDiffPackages(t *testing.T) {
	old := &snapshot.Manifest{
		ID: "old",
		Packages: []snapshot.Package{
			{Name: "bash", Version: "5.1-2"},
			{Name: "curl", Version: "7.88.1-1"},
			{Name: "vim", Version: "9.0-1"},
		},
	}
	new := &snapshot.Manifest{
		ID: "new",
		Packages: []snapshot.Package{
			{Name: "bash", Version: "5.1-2"},    // unchanged
			{Name: "curl", Version: "7.88.1-2"}, // version bump
			{Name: "htop", Version: "3.2.2-1"},  // newly added
			// vim removed
		},
	}

	d := Diff(old, new)

	if len(d.Packages.Added) != 1 || d.Packages.Added[0].Name != "htop" {
		t.Fatalf("expected htop added, got %+v", d.Packages.Added)
	}
	if len(d.Packages.Removed) != 1 || d.Packages.Removed[0].Name != "vim" {
		t.Fatalf("expected vim removed, got %+v", d.Packages.Removed)
	}
	if len(d.Packages.Changed) != 1 {
		t.Fatalf("expected 1 changed package, got %+v", d.Packages.Changed)
	}
	ch := d.Packages.Changed[0]
	if ch.Name != "curl" || ch.OldVersion != "7.88.1-1" || ch.NewVersion != "7.88.1-2" {
		t.Fatalf("unexpected package change: %+v", ch)
	}
	if !d.HasChanges() {
		t.Fatal("expected HasChanges to be true")
	}
}

func TestDiffPackagesNoChange(t *testing.T) {
	m := &snapshot.Manifest{Packages: []snapshot.Package{{Name: "bash", Version: "5.1-2"}}}
	d := Diff(m, m)
	if d.HasChanges() {
		t.Fatalf("expected no changes, got %+v", d)
	}
}

func TestDiffServices(t *testing.T) {
	old := &snapshot.Manifest{
		Services: []snapshot.Service{
			{Name: "ssh.service", State: "enabled"},
			{Name: "cron.service", State: "enabled"},
		},
	}
	new := &snapshot.Manifest{
		Services: []snapshot.Service{
			{Name: "ssh.service", State: "enabled"},
			{Name: "docker.service", State: "enabled"},
			// cron.service no longer enabled
		},
	}

	d := Diff(old, new)

	if len(d.Services.Enabled) != 1 || d.Services.Enabled[0] != "docker.service" {
		t.Fatalf("expected docker.service newly enabled, got %+v", d.Services.Enabled)
	}
	if len(d.Services.Disabled) != 1 || d.Services.Disabled[0] != "cron.service" {
		t.Fatalf("expected cron.service newly disabled, got %+v", d.Services.Disabled)
	}
}

func TestDiffConfigs(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	old := &snapshot.Manifest{
		Configs: []snapshot.ConfigFile{
			{Path: "/etc/hosts", SHA256: "aaa", Mtime: t1, Size: 10},
			{Path: "/etc/fstab", SHA256: "bbb", Mtime: t1, Size: 20},
			{Path: "/etc/removed.conf", SHA256: "ccc", Mtime: t1, Size: 5},
		},
	}
	new := &snapshot.Manifest{
		Configs: []snapshot.ConfigFile{
			{Path: "/etc/hosts", SHA256: "aaa", Mtime: t1, Size: 10},   // unchanged
			{Path: "/etc/fstab", SHA256: "zzz", Mtime: t2, Size: 22},   // modified
			{Path: "/etc/new.conf", SHA256: "ddd", Mtime: t2, Size: 8}, // added
			// removed.conf gone
		},
	}

	d := Diff(old, new)

	if len(d.Configs.Added) != 1 || d.Configs.Added[0].Path != "/etc/new.conf" {
		t.Fatalf("expected /etc/new.conf added, got %+v", d.Configs.Added)
	}
	if len(d.Configs.Removed) != 1 || d.Configs.Removed[0].Path != "/etc/removed.conf" {
		t.Fatalf("expected /etc/removed.conf removed, got %+v", d.Configs.Removed)
	}
	if len(d.Configs.Modified) != 1 {
		t.Fatalf("expected 1 modified config, got %+v", d.Configs.Modified)
	}
	mod := mustFind(t, d.Configs.Modified, func(c ConfigChange) bool { return c.Path == "/etc/fstab" })
	if mod.OldSHA256 != "bbb" || mod.NewSHA256 != "zzz" {
		t.Fatalf("unexpected modified hashes: %+v", mod)
	}
}

func TestDiffNilManifests(t *testing.T) {
	// A nil old manifest (e.g. no prior snapshot) should treat everything
	// in new as "added" rather than panicking.
	new := &snapshot.Manifest{
		Packages: []snapshot.Package{{Name: "bash", Version: "5.1-2"}},
	}
	d := Diff(nil, new)
	if len(d.Packages.Added) != 1 {
		t.Fatalf("expected 1 added package against nil old manifest, got %+v", d.Packages.Added)
	}

	d2 := Diff(new, nil)
	if len(d2.Packages.Removed) != 1 {
		t.Fatalf("expected 1 removed package against nil new manifest, got %+v", d2.Packages.Removed)
	}
}
