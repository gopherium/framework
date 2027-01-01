// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	// walSuffix ends the name of the write-ahead log SQLite keeps beside a database file.
	walSuffix = "-wal"
	// sharedMemorySuffix ends the name of the shared memory file SQLite keeps beside a write-ahead log.
	sharedMemorySuffix = "-shm"
)

// resolvedFile returns the path of the file at path with every link followed, and the facts of that file.
func resolvedFile(path string) (string, fs.FileInfo, error) {
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		resolvedPath = path
	}
	info, err := os.Stat(resolvedPath)
	return resolvedPath, info, err
}

// checkExistingFile returns the error when the file at resolvedPath, which path names, cannot be the database file.
func checkExistingFile(path, resolvedPath string, info fs.FileInfo) error {
	if info.IsDir() {
		return fmt.Errorf("dbkit: the database path %s is a folder, not a database file", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("dbkit: the database path %s is not a regular file", path)
	}
	if err := checkWritable(resolvedPath); err != nil {
		return fmt.Errorf("dbkit: this process cannot write the database file %s: %w", path, err)
	}
	if hasLogFiles(resolvedPath) {
		return nil
	}
	return checkFolderWritable(filepath.Dir(resolvedPath), path)
}

// hasLogFiles reports whether the write-ahead log and its shared memory file exist beside the database file at path.
func hasLogFiles(path string) bool {
	for _, suffix := range []string{walSuffix, sharedMemorySuffix} {
		if _, err := os.Stat(path + suffix); err != nil {
			return false
		}
	}
	return true
}

// checkFolderWritable returns the error for a folder of the database file at path that this process cannot write.
func checkFolderWritable(folder, path string) error {
	if err := checkWritable(folder); err != nil {
		return fmt.Errorf("dbkit: this process cannot write the folder %s of the database file %s: %w", folder, path, err)
	}
	return nil
}
