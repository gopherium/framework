// SPDX-License-Identifier: Apache-2.0

package filelist

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Writer writes the files of a new folder and keeps the checksum of each, up to the first failure.
type Writer struct {
	folder    string
	checksums map[string]string
	err       error
}

// NewWriter makes folder, which must not exist yet, and returns the writer of its files.
func NewWriter(folder string) (*Writer, error) {
	if err := os.Mkdir(folder, 0o755); err != nil {
		return nil, err
	}
	return &Writer{folder: folder, checksums: map[string]string{}}, nil
}

// WriteFile has writeFile write the file at the slash path path and keeps its checksum, unless an earlier file failed.
func (w *Writer) WriteFile(path string, writeFile func(file string) error) {
	if w.err != nil {
		return
	}
	file := filepath.Join(w.folder, filepath.FromSlash(path))
	if w.err = os.MkdirAll(filepath.Dir(file), 0o755); w.err != nil {
		return
	}
	if w.err = writeFile(file); w.err != nil {
		return
	}
	w.checksums[path], w.err = Checksum(file)
}

// Copy writes a copy of the file source with mode at the slash path path, unless an earlier file failed.
func (w *Writer) Copy(path, source string, mode fs.FileMode) {
	w.WriteFile(path, func(file string) error {
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		return writeFileWithoutForks(file, data, mode)
	})
}

// writeFileWithoutForks writes data into file while no process starts, which would inherit the file and keep it busy.
func writeFileWithoutForks(file string, data []byte, mode fs.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(file, data, mode)
}

// FinishStore writes the list of store with the files written so far and returns the first failure.
func (w *Writer) FinishStore(store Store) error {
	store.Format, store.FileChecksums = Format, w.checksums
	return w.finish(storeFile, store)
}

// FinishPlugin writes the list of plugin with the files written so far and returns the first failure.
func (w *Writer) FinishPlugin(plugin Plugin) error {
	plugin.Format, plugin.FileChecksums = Format, w.checksums
	return w.finish(pluginFile, plugin)
}

// finish writes list into the file called name and returns the first failure, after which the folder is gone.
func (w *Writer) finish(name string, list any) error {
	data, _ := json.MarshalIndent(list, "", "\t")
	if w.err == nil {
		w.err = os.WriteFile(filepath.Join(w.folder, name), append(data, '\n'), 0o644)
	}
	if w.err != nil {
		_ = os.RemoveAll(w.folder)
	}
	return w.err
}
