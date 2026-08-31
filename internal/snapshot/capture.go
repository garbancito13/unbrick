package snapshot

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/garbancito13/unbrick/internal/config"
	"github.com/garbancito13/unbrick/internal/ignore"
	"github.com/garbancito13/unbrick/internal/objectstore"
)

// CapturePackages runs `dpkg -l` and parses installed packages into
// name+version pairs, sorted by name.
func CapturePackages(ctx context.Context) ([]Package, error) {
	cmd := exec.CommandContext(ctx, "dpkg-query", "-W", "-f", "${Status}\t${Package}\t${Version}\n")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("running dpkg-query: %w", err)
	}

	var pkgs []Package
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			continue
		}
		status, name, version := fields[0], fields[1], fields[2]
		// Only count packages that are actually installed (dpkg keeps
		// entries for purged/removed packages too).
		if !strings.Contains(status, "installed") {
			continue
		}
		pkgs = append(pkgs, Package{Name: name, Version: version})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("parsing dpkg-query output: %w", err)
	}

	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].Name < pkgs[j].Name })
	return pkgs, nil
}

// CaptureServices runs `systemctl list-unit-files --state=enabled` and
// returns the enabled unit names, sorted.
func CaptureServices(ctx context.Context) ([]Service, error) {
	cmd := exec.CommandContext(ctx, "systemctl", "list-unit-files",
		"--state=enabled", "--no-legend", "--no-pager", "--plain")
	out, err := cmd.Output()
	if err != nil {
		// systemctl may be unavailable (containers, non-systemd systems);
		// treat that as "no services tracked" rather than a hard failure.
		if _, ok := err.(*exec.Error); ok {
			return nil, nil
		}
		return nil, fmt.Errorf("running systemctl: %w", err)
	}

	var svcs []Service
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		svcs = append(svcs, Service{Name: fields[0], State: fields[1]})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("parsing systemctl output: %w", err)
	}

	sort.Slice(svcs, func(i, j int) bool { return svcs[i].Name < svcs[j].Name })
	return svcs, nil
}

// hashJob is one file queued for hashing.
type hashJob struct {
	path string
	info os.FileInfo
}

// CaptureConfigs walks cfg.TrackedPaths, hashing every file that isn't
// excluded by ignore patterns, isn't binary, and isn't over
// cfg.MaxFileSizeBytes. Hashing is parallelized across GOMAXPROCS workers.
func CaptureConfigs(cfg config.Config) ([]ConfigFile, error) {
	var jobs []hashJob
	seen := map[string]bool{}

	for _, rawPath := range cfg.TrackedPaths {
		root := config.ExpandHome(rawPath)
		root = filepath.Clean(root)

		info, err := os.Lstat(root)
		if err != nil {
			// Tracked path doesn't exist on this system — skip quietly,
			// it's a valid config choice (e.g. ~/.config before it exists).
			continue
		}

		rootMatcher := ignore.NewMatcher(root, cfg.IgnorePatterns)

		walkErr := walkTree(root, info, rootMatcher, func(path string, fi os.FileInfo) {
			if seen[path] {
				return
			}
			seen[path] = true
			jobs = append(jobs, hashJob{path: path, info: fi})
		})
		if walkErr != nil {
			return nil, walkErr
		}
	}

	return hashFiles(jobs, cfg.MaxFileSizeBytes)
}

// walkTree walks root, applying m plus any .unbrickignore files found along
// the way, and calls visit for every regular file that survives.
func walkTree(root string, rootInfo os.FileInfo, m *ignore.Matcher, visit func(string, os.FileInfo)) error {
	if !rootInfo.IsDir() {
		if !m.Match(root, false) {
			visit(root, rootInfo)
		}
		return nil
	}

	return walkDir(root, m, visit)
}

func walkDir(dir string, parentMatcher *ignore.Matcher, visit func(string, os.FileInfo)) error {
	// Clone the parent matcher's patterns plus this directory's own
	// .unbrickignore, if any.
	m := &ignore.Matcher{}
	*m = *parentMatcher
	if err := m.LoadUnbrickIgnoreFile(dir); err != nil {
		return fmt.Errorf("reading .unbrickignore in %s: %w", dir, err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		// Permission errors are common under /etc for a non-root run;
		// skip unreadable directories rather than aborting the snapshot.
		return nil
	}

	for _, entry := range entries {
		full := filepath.Join(dir, entry.Name())

		info, err := entry.Info()
		if err != nil {
			continue
		}
		// Don't follow symlinks — avoids cycles and hashing targets
		// outside the tracked tree.
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}

		if m.Match(full, info.IsDir()) {
			continue
		}

		if info.IsDir() {
			if err := walkDir(full, m, visit); err != nil {
				return err
			}
			continue
		}

		if info.Mode().IsRegular() {
			visit(full, info)
		}
	}
	return nil
}

// hashFiles hashes jobs in parallel using a worker pool sized to
// GOMAXPROCS, skipping files over maxSize or detected as binary.
func hashFiles(jobs []hashJob, maxSize int64) ([]ConfigFile, error) {
	if len(jobs) == 0 {
		return nil, nil
	}

	workers := runtime.GOMAXPROCS(0)
	if workers > len(jobs) {
		workers = len(jobs)
	}
	if workers < 1 {
		workers = 1
	}

	jobCh := make(chan hashJob)
	resultCh := make(chan ConfigFile, len(jobs))
	errCh := make(chan error, workers)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobCh {
				cf, ok, err := hashOne(j, maxSize)
				if err != nil {
					errCh <- err
					continue
				}
				if ok {
					resultCh <- cf
				}
			}
		}()
	}

	go func() {
		for _, j := range jobs {
			jobCh <- j
		}
		close(jobCh)
	}()

	wg.Wait()
	close(resultCh)
	close(errCh)

	if err := <-errCh; err != nil {
		return nil, err
	}

	results := make([]ConfigFile, 0, len(resultCh))
	for cf := range resultCh {
		results = append(results, cf)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Path < results[j].Path })
	return results, nil
}

// hashOne hashes a single file and stores its content in the object store,
// returning ok=false if it was skipped (too large or binary).
func hashOne(j hashJob, maxSize int64) (ConfigFile, bool, error) {
	if maxSize > 0 && j.info.Size() > maxSize {
		return ConfigFile{}, false, nil
	}

	f, err := os.Open(j.path)
	if err != nil {
		// Unreadable file (permissions) — skip rather than fail the whole
		// snapshot.
		return ConfigFile{}, false, nil
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	f.Close()
	if looksBinary(head[:n]) {
		return ConfigFile{}, false, nil
	}

	// WriteFile re-opens the file itself: it needs its own full read to
	// hash and gzip in one streamed pass, and we've already closed our
	// peek handle above.
	hash, err := objectstore.WriteFile(j.path)
	if err != nil {
		// Content couldn't be stored (e.g. permissions, race with the file
		// being deleted) — record the file was seen but skip it rather
		// than fail the whole snapshot; it just won't be diffable/
		// restorable by content.
		return ConfigFile{}, false, nil
	}

	return ConfigFile{
		Path:   j.path,
		SHA256: hash,
		Mtime:  j.info.ModTime().UTC(),
		Size:   j.info.Size(),
	}, true, nil
}

// looksBinary applies the common "contains a NUL byte" heuristic used by
// tools like git and grep to distinguish text from binary content.
func looksBinary(sample []byte) bool {
	return bytes.IndexByte(sample, 0) != -1
}
