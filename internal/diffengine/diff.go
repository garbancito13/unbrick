// Package diffengine computes the difference between two snapshot
// manifests. It's pure and side-effect free so it can back both `diff` and
// the restore plan shown by `restore` before anything is touched.
package diffengine

import (
	"sort"

	"github.com/garbancito13/unbrick/internal/snapshot"
)

// PackageChange is a package whose version differs between the two states.
type PackageChange struct {
	Name       string
	OldVersion string
	NewVersion string
}

// PackageDiff summarizes package-level differences.
type PackageDiff struct {
	Added   []snapshot.Package // present in new, absent in old
	Removed []snapshot.Package // present in old, absent in new
	Changed []PackageChange    // present in both, different version
}

// ServiceDiff summarizes systemd enablement differences. Both slices are
// unit names.
type ServiceDiff struct {
	Enabled  []string // enabled in new, not in old
	Disabled []string // enabled in old, not in new
}

// ConfigChange is a tracked file whose content changed between the two
// states.
type ConfigChange struct {
	Path      string
	OldSHA256 string
	NewSHA256 string
	OldMtime  string
	NewMtime  string
}

// ConfigDiff summarizes tracked config file differences.
type ConfigDiff struct {
	Added    []snapshot.ConfigFile // newly tracked/created files
	Removed  []snapshot.ConfigFile // files that were tracked, now gone
	Modified []ConfigChange        // same path, different hash
}

// Result is the full diff between two manifests: "Old" -> "New".
type Result struct {
	OldID    string      `json:"old_id"`
	NewID    string      `json:"new_id"`
	Packages PackageDiff `json:"packages"`
	Services ServiceDiff `json:"services"`
	Configs  ConfigDiff  `json:"configs"`
}

// HasChanges reports whether any section of the diff is non-empty.
func (r Result) HasChanges() bool {
	return len(r.Packages.Added) > 0 || len(r.Packages.Removed) > 0 || len(r.Packages.Changed) > 0 ||
		len(r.Services.Enabled) > 0 || len(r.Services.Disabled) > 0 ||
		len(r.Configs.Added) > 0 || len(r.Configs.Removed) > 0 || len(r.Configs.Modified) > 0
}

// Diff compares old against new and returns everything that changed,
// oriented as "what would restoring `old` undo / what would applying `new`
// bring in".
func Diff(old, new *snapshot.Manifest) Result {
	oldID, newID := "", ""
	if old != nil {
		oldID = old.ID
	}
	if new != nil {
		newID = new.ID
	}

	return Result{
		OldID:    oldID,
		NewID:    newID,
		Packages: diffPackages(manifestPackages(old), manifestPackages(new)),
		Services: diffServices(manifestServices(old), manifestServices(new)),
		Configs:  diffConfigs(manifestConfigs(old), manifestConfigs(new)),
	}
}

func manifestPackages(m *snapshot.Manifest) []snapshot.Package {
	if m == nil {
		return nil
	}
	return m.Packages
}

func manifestServices(m *snapshot.Manifest) []snapshot.Service {
	if m == nil {
		return nil
	}
	return m.Services
}

func manifestConfigs(m *snapshot.Manifest) []snapshot.ConfigFile {
	if m == nil {
		return nil
	}
	return m.Configs
}

func diffPackages(oldPkgs, newPkgs []snapshot.Package) PackageDiff {
	oldByName := make(map[string]snapshot.Package, len(oldPkgs))
	for _, p := range oldPkgs {
		oldByName[p.Name] = p
	}
	newByName := make(map[string]snapshot.Package, len(newPkgs))
	for _, p := range newPkgs {
		newByName[p.Name] = p
	}

	var d PackageDiff
	for name, np := range newByName {
		op, existed := oldByName[name]
		if !existed {
			d.Added = append(d.Added, np)
			continue
		}
		if op.Version != np.Version {
			d.Changed = append(d.Changed, PackageChange{Name: name, OldVersion: op.Version, NewVersion: np.Version})
		}
	}
	for name, op := range oldByName {
		if _, existed := newByName[name]; !existed {
			d.Removed = append(d.Removed, op)
		}
	}

	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i].Name < d.Added[j].Name })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i].Name < d.Removed[j].Name })
	sort.Slice(d.Changed, func(i, j int) bool { return d.Changed[i].Name < d.Changed[j].Name })
	return d
}

func diffServices(oldSvcs, newSvcs []snapshot.Service) ServiceDiff {
	oldEnabled := make(map[string]bool, len(oldSvcs))
	for _, s := range oldSvcs {
		oldEnabled[s.Name] = true
	}
	newEnabled := make(map[string]bool, len(newSvcs))
	for _, s := range newSvcs {
		newEnabled[s.Name] = true
	}

	var d ServiceDiff
	for name := range newEnabled {
		if !oldEnabled[name] {
			d.Enabled = append(d.Enabled, name)
		}
	}
	for name := range oldEnabled {
		if !newEnabled[name] {
			d.Disabled = append(d.Disabled, name)
		}
	}

	sort.Strings(d.Enabled)
	sort.Strings(d.Disabled)
	return d
}

func diffConfigs(oldFiles, newFiles []snapshot.ConfigFile) ConfigDiff {
	oldByPath := make(map[string]snapshot.ConfigFile, len(oldFiles))
	for _, f := range oldFiles {
		oldByPath[f.Path] = f
	}
	newByPath := make(map[string]snapshot.ConfigFile, len(newFiles))
	for _, f := range newFiles {
		newByPath[f.Path] = f
	}

	var d ConfigDiff
	for path, nf := range newByPath {
		of, existed := oldByPath[path]
		if !existed {
			d.Added = append(d.Added, nf)
			continue
		}
		if of.SHA256 != nf.SHA256 {
			d.Modified = append(d.Modified, ConfigChange{
				Path:      path,
				OldSHA256: of.SHA256,
				NewSHA256: nf.SHA256,
				OldMtime:  of.Mtime.Format("2006-01-02T15:04:05Z07:00"),
				NewMtime:  nf.Mtime.Format("2006-01-02T15:04:05Z07:00"),
			})
		}
	}
	for path, of := range oldByPath {
		if _, existed := newByPath[path]; !existed {
			d.Removed = append(d.Removed, of)
		}
	}

	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i].Path < d.Added[j].Path })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i].Path < d.Removed[j].Path })
	sort.Slice(d.Modified, func(i, j int) bool { return d.Modified[i].Path < d.Modified[j].Path })
	return d
}
