package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

const (
	maxDepth    = 24
	maxEntries  = 100000
	maxProjects = 100
)

func skipTree(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", ".ina", ".cache", ".venv", "venv", ".tox",
		"node_modules", "vendor", "bower_components", "deps", "third_party",
		"build", "dist", "out", "bin", "obj", "target", "coverage",
		".next", ".nuxt", ".gradle",
		".build", "deriveddata", "__pycache__", ".terraform", ".yarn", "pods",
		".pnpm", ".nuget", ".m2", ".bundle", "site-packages", "third-party":
		return true
	}
	return false
}

// Read directories in batches so even one very wide directory is bounded.
func discover(base string, out io.Writer) []string {
	var roots []string
	var excluded, links, unreadable, deep int
	remaining := maxEntries
	var walk func(string, int)
	walk = func(path string, depth int) {
		if depth > maxDepth {
			deep++
			return
		}
		dir, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
		if err != nil {
			unreadable++
			return
		}
		defer dir.Close()
		marker, err := os.Lstat(filepath.Join(path, ".git"))
		if err == nil && (marker.IsDir() || marker.Mode().IsRegular()) {
			roots = append(roots, path)
		} else if err != nil && !os.IsNotExist(err) {
			unreadable++
		}
		for remaining > 0 && len(roots) < maxProjects {
			entries, err := dir.ReadDir(min(128, remaining))
			remaining -= len(entries)
			for _, entry := range entries {
				if entry.Type()&os.ModeSymlink != 0 {
					links++
					continue
				}
				if skipTree(entry.Name()) {
					excluded++
					continue
				}
				if entry.IsDir() {
					if remaining == 0 || len(roots) >= maxProjects {
						return
					}
					walk(filepath.Join(path, entry.Name()), depth+1)
				}
			}
			if err != nil {
				if err != io.EOF {
					unreadable++
				}
				return
			}
		}
	}
	if skipTree(filepath.Base(base)) {
		excluded++
	} else {
		walk(base, 0)
	}
	sort.Strings(roots)
	fmt.Fprintf(out, "Skipped %d metadata, dependency or build entries, "+
		"%d symlinks, %d unreadable, %d beyond depth %d.\n",
		excluded, links, unreadable, deep, maxDepth)
	if remaining == 0 || len(roots) >= maxProjects {
		fmt.Fprintf(out, "Search stopped at a limit (%d entries or %d projects). "+
			"Run again in a smaller directory.\n", maxEntries, maxProjects)
	}
	return roots
}

func selectRoots(line string, roots []string) ([]string, bool) {
	switch strings.ToLower(line) {
	case "all":
		return roots, true
	case "", "cancel", "q":
		return nil, true
	}
	var chosen []string
	seen := map[int]bool{}
	for _, field := range strings.Fields(strings.ReplaceAll(line, ",", " ")) {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > len(roots) {
			return nil, false
		}
		if !seen[n] {
			chosen = append(chosen, roots[n-1])
			seen[n] = true
		}
	}
	return chosen, len(chosen) > 0
}
