// Package ignore implements a small, gitignore-flavored pattern matcher used
// to skip files during config-file scanning. It intentionally supports only
// a practical subset of gitignore syntax (no negation, no full "**"): plain
// globs match a path's basename at any depth, globs containing "/" are
// anchored to the root they were declared under, and a trailing "/" marks a
// directory (matches everything beneath it).
package ignore

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Pattern is a single ignore rule anchored to the root directory it came
// from (the tracked path for config-level patterns, or the directory
// containing the .unbrickignore file it was read from).
type Pattern struct {
	root    string // absolute directory the pattern is anchored to
	glob    string // the raw pattern text
	anyDep  bool   // true if glob has no "/" (matches basename at any depth)
	dirOnly bool   // true if glob ends with "/"
}

// Matcher holds an ordered set of patterns. Later patterns don't override
// earlier ones (no negation support) — a match on any pattern excludes the
// path.
type Matcher struct {
	patterns []Pattern
}

// NewMatcher builds a Matcher from plain pattern strings anchored to root.
// Blank lines and lines starting with "#" are ignored.
func NewMatcher(root string, patterns []string) *Matcher {
	m := &Matcher{}
	m.Add(root, patterns)
	return m
}

// Add appends more patterns anchored to root.
func (m *Matcher) Add(root string, patterns []string) {
	for _, raw := range patterns {
		p := strings.TrimSpace(raw)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		dirOnly := strings.HasSuffix(p, "/")
		p = strings.TrimSuffix(p, "/")
		m.patterns = append(m.patterns, Pattern{
			root:    root,
			glob:    p,
			anyDep:  !strings.Contains(p, "/"),
			dirOnly: dirOnly,
		})
	}
}

// LoadUnbrickIgnoreFile reads a .unbrickignore file from dir (if present)
// and adds its patterns anchored to dir. It's a no-op if the file doesn't
// exist.
func (m *Matcher) LoadUnbrickIgnoreFile(dir string) error {
	f, err := os.Open(filepath.Join(dir, ".unbrickignore"))
	if os.IsNotExist(err) || os.IsPermission(err) {
		// Missing or unreadable — treat like "no extra ignore rules here"
		// rather than aborting the whole scan, consistent with how
		// unreadable directories are skipped during the walk itself.
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	m.Add(dir, lines)
	return nil
}

// Match reports whether absPath should be ignored.
func (m *Matcher) Match(absPath string, isDir bool) bool {
	base := filepath.Base(absPath)
	for _, p := range m.patterns {
		if p.anyDep {
			if ok, _ := filepath.Match(p.glob, base); ok {
				return true
			}
			continue
		}

		rel, err := filepath.Rel(p.root, absPath)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		rel = filepath.ToSlash(rel)

		if ok, _ := filepath.Match(p.glob, rel); ok {
			if !p.dirOnly || isDir {
				return true
			}
		}
		// Directory pattern: also match anything nested beneath it.
		if p.dirOnly {
			if ok, _ := filepath.Match(p.glob, rel); ok {
				return true
			}
			if strings.HasPrefix(rel, p.glob+"/") {
				return true
			}
		}
	}
	return false
}
