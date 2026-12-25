package plan

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func Contains(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && filepath.IsLocal(rel)
}

func excluded(name string) bool {
	switch name {
	case "vendor", "node_modules", "secrets", "keys", "Library", "proc", "sys", "dev", "Volumes", "Applications", "System":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func resolve(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil || Contains(real, home) || real == "/" {
		return "", os.ErrInvalid
	}
	for _, part := range strings.Split(real, "/") {
		if excluded(part) {
			return "", os.ErrInvalid
		}
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", os.ErrInvalid
	}
	return real, nil
}

func Roots(paths []string, under string) ([]string, error) {
	if under != "" {
		if len(paths) != 0 {
			return nil, os.ErrInvalid
		}
		parent, err := resolve(under)
		if err != nil {
			return nil, err
		}
		err = filepath.WalkDir(parent, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				return nil
			}
			if excluded(entry.Name()) {
				return fs.SkipDir
			}
			marker, err := os.Lstat(filepath.Join(path, ".git"))
			if err == nil {
				if marker.IsDir() {
					paths = append(paths, path)
				} else {
					return fs.SkipDir
				}
			} else if !os.IsNotExist(err) {
				return err
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var roots []string
	seen := map[string]bool{}
	for _, path := range paths {
		real, err := resolve(path)
		if err != nil {
			return nil, err
		}
		if !seen[real] {
			roots = append(roots, real)
			seen[real] = true
		}
	}
	if len(roots) == 0 {
		return nil, os.ErrInvalid
	}
	return roots, nil
}

func Outside(path string, roots []string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	parent := absolute
	for {
		_, err := os.Lstat(parent)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent = filepath.Dir(parent)
	}
	real, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	tail, _ := filepath.Rel(parent, absolute)
	dest := filepath.Join(real, tail)
	for _, root := range roots {
		if Contains(root, dest) {
			return "", os.ErrInvalid
		}
	}
	for current := real; current != "/"; current = filepath.Dir(current) {
		if _, err := os.Lstat(filepath.Join(current, ".git")); !os.IsNotExist(err) {
			return "", os.ErrInvalid
		}
	}
	return dest, nil
}
