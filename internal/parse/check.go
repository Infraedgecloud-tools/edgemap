package parse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Check explains a directory without Terraform files, which is usually the one
// above the right one. It returns nil when there are such files.
func Check(root string) error {
	if _, err := os.ReadDir(root); err != nil || hasConfiguration(root) {
		return nil // Load reports a directory that cannot be read
	}
	var found []string
	more := false
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case !entry.IsDir():
			return nil
		case path != root && strings.HasPrefix(entry.Name(), "."), entry.Name() == "node_modules":
			return fs.SkipDir
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || strings.Count(relative, string(filepath.Separator)) > 3 {
			return fs.SkipDir
		}
		if hasConfiguration(path) {
			if len(found) == 5 {
				more = true
				return fs.SkipAll
			}
			found = append(found, relative)
		}
		return nil
	})
	if len(found) == 0 {
		return errors.New("no Terraform files in this directory")
	}
	list := strings.Join(found, ", ")
	if more {
		list += " and more"
	}
	return fmt.Errorf("no Terraform files in this directory; there are some in %s", list)
}

// hasConfiguration reports whether a directory directly holds Terraform files.
func hasConfiguration(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return !entry.IsDir() && configuration(entry.Name())
	})
}
