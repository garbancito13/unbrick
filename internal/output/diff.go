// Package output renders diffengine results as colored terminal text or
// JSON.
package output

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/fatih/color"

	"github.com/garbancito13/unbrick/internal/diffengine"
)

var (
	added    = color.New(color.FgGreen)
	removed  = color.New(color.FgRed)
	modified = color.New(color.FgYellow)
	bold     = color.New(color.Bold)
)

// PrintDiffJSON writes r as indented JSON to w.
func PrintDiffJSON(w io.Writer, r diffengine.Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// PrintDiff writes r as colored, human-readable sections to w.
func PrintDiff(w io.Writer, r diffengine.Result) {
	if !r.HasChanges() {
		fmt.Fprintln(w, "No changes.")
		return
	}

	printPackages(w, r.Packages)
	printServices(w, r.Services)
	printConfigs(w, r.Configs)
}

func printPackages(w io.Writer, d diffengine.PackageDiff) {
	if len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Changed) == 0 {
		return
	}
	bold.Fprintln(w, "Packages:")
	for _, p := range d.Added {
		added.Fprintf(w, "  + %s %s\n", p.Name, p.Version)
	}
	for _, p := range d.Removed {
		removed.Fprintf(w, "  - %s %s\n", p.Name, p.Version)
	}
	for _, c := range d.Changed {
		modified.Fprintf(w, "  ~ %s %s -> %s\n", c.Name, c.OldVersion, c.NewVersion)
	}
	fmt.Fprintln(w)
}

func printServices(w io.Writer, d diffengine.ServiceDiff) {
	if len(d.Enabled) == 0 && len(d.Disabled) == 0 {
		return
	}
	bold.Fprintln(w, "Services:")
	for _, s := range d.Enabled {
		added.Fprintf(w, "  + %s (newly enabled)\n", s)
	}
	for _, s := range d.Disabled {
		removed.Fprintf(w, "  - %s (no longer enabled)\n", s)
	}
	fmt.Fprintln(w)
}

func printConfigs(w io.Writer, d diffengine.ConfigDiff) {
	if len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Modified) == 0 {
		return
	}
	bold.Fprintln(w, "Configs:")
	for _, f := range d.Added {
		added.Fprintf(w, "  + %s\n", f.Path)
	}
	for _, f := range d.Removed {
		removed.Fprintf(w, "  - %s\n", f.Path)
	}
	for _, c := range d.Modified {
		modified.Fprintf(w, "  ~ %s\n", c.Path)
		modified.Fprintf(w, "      %s (%s) -> %s (%s)\n", shortHash(c.OldSHA256), c.OldMtime, shortHash(c.NewSHA256), c.NewMtime)
	}
	fmt.Fprintln(w)
}

// shortHash returns the first 12 hex chars of a sha256 for compact display,
// or the whole string if it's shorter than that.
func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}
