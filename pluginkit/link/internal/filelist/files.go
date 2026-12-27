// SPDX-License-Identifier: Apache-2.0

package filelist

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// ErrFileDamaged reports a file that is missing or differs from its list, or a list that cannot be read.
var ErrFileDamaged = errors.New("a file is missing or damaged")

// Format is the number of the folder layout this package writes and reads.
const Format = 1

// The folders of a store and of a compiled plugin.
const (
	packagesFolder = "packages/"
	// SourceFolder holds the source files of a program that a link reads.
	SourceFolder = "source/"
	// ToolsFolder holds the compiler and the linker.
	ToolsFolder = "tools/"
)

// List is what every list holds and, once read, where its files are.
type List struct {
	Format int `json:"format"`
	// FileChecksums are the SHA-256 checksums in hex of the files of the folder, by slash path.
	FileChecksums map[string]string `json:"files"`

	Folder string `json:"-"`
	// Name and Checksum are the name of the list's own file in the folder and its SHA-256 in hex.
	Name     string `json:"-"`
	Checksum string `json:"-"`
	// Archives are the files of the packages by import path.
	Archives map[string]string `json:"-"`
}

// read reads the file called name in folder into list, which embeds l, and checks every file it names.
func (l *List) read(folder, name string, list any, requiredFiles ...string) error {
	folder, err := RealPath(folder)
	if err != nil {
		return err
	}
	data, err := readRegularFile(folder, name)
	if err := cmp.Or(err, json.Unmarshal(data, list)); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrFileDamaged, name, err)
	}
	if l.Format != Format {
		return fmt.Errorf("%s has the format %d, and this version reads the format %d", name, l.Format, Format)
	}
	for _, path := range requiredFiles {
		if l.FileChecksums[path] == "" {
			return fmt.Errorf("%s names no %s", name, path)
		}
	}
	sum := sha256.Sum256(data)
	l.Folder, l.Name, l.Checksum = folder, name, hex.EncodeToString(sum[:])
	if err := l.findArchives(); err != nil {
		return err
	}
	return l.CheckFiles(context.Background())
}

// readRegularFile returns the content of the file called name in folder, or rejects a link, a folder or a pipe.
func readRegularFile(folder, name string) ([]byte, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	if err := checkIsRegular(root, name); err != nil {
		return nil, err
	}
	return root.ReadFile(name)
}

// RealPath returns the path of folder from the root of the file system, with no symbolic link in it.
func RealPath(folder string) (string, error) {
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil || filepath.IsAbs(folder) {
		return folder, err
	}
	wd, err := syscall.Getwd()
	return filepath.Join(wd, folder), err
}

// archivePathPattern matches the slash path of a package's archive and takes the import path out of it.
var archivePathPattern = regexp.MustCompile(`^` + packagesFolder + `([A-Za-z0-9._~+/-]+)\.a$`)

// ArchivePath returns the slash path of the archive of the package importPath.
func ArchivePath(importPath string) string {
	return packagesFolder + importPath + ".a"
}

// findArchives fills Archives from FileChecksums and rejects a path under packages that names no package.
func (l *List) findArchives() error {
	l.Archives = map[string]string{}
	for _, path := range slices.Sorted(maps.Keys(l.FileChecksums)) {
		if !strings.HasPrefix(path, packagesFolder) {
			continue
		}
		match := archivePathPattern.FindStringSubmatch(path)
		if match == nil {
			return fmt.Errorf("%q is no path of a package", path)
		}
		l.Archives[match[1]] = filepath.Join(l.Folder, filepath.FromSlash(path))
	}
	return nil
}

// CheckFiles rejects a folder whose files or whose list changed since it was read, or returns why ctx ended.
func (l *List) CheckFiles(ctx context.Context) error {
	err := l.checkEachFile(ctx)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// checkEachFile rejects the first file by path, or else the list, that is missing or changed, and stops when ctx ends.
func (l *List) checkEachFile(ctx context.Context) error {
	root, err := os.OpenRoot(l.Folder)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrFileDamaged, err)
	}
	defer func() { _ = root.Close() }()
	for _, path := range slices.Sorted(maps.Keys(l.FileChecksums)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := checkFile(root, path, l.FileChecksums[path]); err != nil {
			return err
		}
	}
	return checkFile(root, l.Name, l.Checksum)
}

// checkFile rejects the file at the slash path path in root unless it is a regular one with expectedChecksum.
func checkFile(root *os.Root, path, expectedChecksum string) error {
	fileChecksum, err := regularFileChecksum(root, path)
	if err == nil && fileChecksum != expectedChecksum {
		err = errors.New("its checksum is not the expected one")
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrFileDamaged, path, err)
	}
	return nil
}

// regularFileChecksum returns the SHA-256 in hex of the regular file at the slash path path in root.
func regularFileChecksum(root *os.Root, path string) (string, error) {
	if !fs.ValidPath(path) {
		return "", errors.New("its path has to stay in the folder, with no . or .. in it")
	}
	if err := checkIsRegular(root, path); err != nil {
		return "", err
	}
	return checksum(root.Open(filepath.FromSlash(path)))
}

// checkIsRegular rejects a link, a folder or a pipe at the slash path path in root.
func checkIsRegular(root *os.Root, path string) error {
	info, err := root.Lstat(filepath.FromSlash(path))
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("it is not a regular file")
	}
	return err
}

// Checksum returns the SHA-256 of file in hex.
func Checksum(file string) (string, error) { return checksum(os.Open(file)) }

// checksum returns the SHA-256 in hex of an opened file, which it closes, or why the file did not open.
func checksum(file *os.File, err error) (string, error) {
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	return hex.EncodeToString(hash.Sum(nil)), errors.Join(err, file.Close())
}
