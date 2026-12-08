package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// errQueuePathTraversal is returned when a queue deletion target would escape
// the data root.
var errQueuePathTraversal = errors.New("path traversal detected")

// safeDataSubPath joins a simple user-supplied name under dataRoot()/subdir and
// verifies that the resolved path stays inside that subdirectory. Both the
// subdirectory and the name must be single path components: no separators and
// no traversal sequences.
func safeDataSubPath(subdir, name string) (string, error) {
	if subdir == "" || subdir == "." || subdir == ".." || strings.ContainsAny(subdir, `/\`) || strings.Contains(subdir, "..") {
		return "", errQueuePathTraversal
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", errQueuePathTraversal
	}

	base, err := sub(subdir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Join(base, name))
	if err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	if abs == absBase || !strings.HasPrefix(abs, absBase+string(filepath.Separator)) {
		return "", errQueuePathTraversal
	}
	return abs, nil
}

// deletePathWithStats removes a file or directory tree and reports how many
// files and bytes were freed. existed is false when the path did not exist, so
// callers can report it as missing instead of failing.
func deletePathWithStats(path string) (files int, bytes int64, existed bool, err error) {
	info, statErr := os.Stat(path)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return 0, 0, false, nil
		}
		return 0, 0, false, statErr
	}

	if info.IsDir() {
		files, bytes, err = dirStats(path)
		if err != nil {
			return 0, 0, true, err
		}
		if err := os.RemoveAll(path); err != nil {
			return 0, 0, true, err
		}
		return files, bytes, true, nil
	}

	if err := os.Remove(path); err != nil {
		return 0, 0, true, err
	}
	return 1, info.Size(), true, nil
}

// dirStats sums the files and bytes contained in a directory tree.
func dirStats(dir string) (files int, bytes int64, err error) {
	err = filepath.Walk(dir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}
