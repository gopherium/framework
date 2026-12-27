// SPDX-License-Identifier: Apache-2.0

package link

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// recordFormat is the number of the record layout this package writes and reads.
const recordFormat = 1

// Record says what a program was linked from, its checksums as SHA-256 in hex.
type Record struct {
	Format int `json:"format"`
	// Recipe is the version of the steps from the inputs to the program.
	Recipe         int            `json:"recipe"`
	Version        string         `json:"version"`
	Commit         string         `json:"commit"`
	Platform       string         `json:"platform"`
	StoreChecksum  string         `json:"store_checksum"`
	Plugins        []LinkedPlugin `json:"plugins"`
	InputsChecksum string         `json:"inputs_checksum"`
	// Variables are the string variables the linker set in the program.
	Variables []Variable `json:"variables"`
	// ProgramChecksum is that of the linked program, and another program that took its place has another one.
	ProgramChecksum string `json:"program_checksum"`
}

// LinkedPlugin is one plugin a program was linked with.
type LinkedPlugin struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Checksum string `json:"checksum"`
}

// recordSuffix ends the name of every record and of no program.
const recordSuffix = ".link-record.json"

// recordFile returns the file of the record of the program in programFile.
func recordFile(programFile string) string { return programFile + recordSuffix }

// createRecord creates the empty record of the new program programFile, which keeps a second link out of that file.
func createRecord(programFile string) error {
	if strings.HasSuffix(programFile, recordSuffix) {
		return fmt.Errorf("%s is the name of a record, which a program cannot have", programFile)
	}
	if _, err := os.Lstat(programFile); !errors.Is(err, fs.ErrNotExist) {
		return cmp.Or(err, fmt.Errorf("%s: %w", programFile, fs.ErrExist))
	}
	file, err := os.OpenFile(recordFile(programFile), os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return file.Close()
}

// newRecord returns the record of a program linked from inputs with variables, before there is a program.
func newRecord(inputs *Inputs, variables []Variable) Record {
	store, inputsChecksum := inputs.store, inputs.Checksum()
	record := Record{
		Format: recordFormat, Recipe: recipeVersion, Version: store.Version, Commit: store.Commit,
		Platform: store.Platform, StoreChecksum: store.Checksum, InputsChecksum: hex.EncodeToString(inputsChecksum[:]),
		Variables: variables,
	}
	for _, plugin := range inputs.plugins {
		record.Plugins = append(record.Plugins,
			LinkedPlugin{ID: plugin.ID, Version: plugin.Version, Checksum: plugin.Checksum})
	}
	return record
}

// write writes the record beside the program in programFile.
func (r Record) write(programFile string) error {
	data, _ := json.MarshalIndent(r, "", "\t")
	return os.WriteFile(recordFile(programFile), append(data, '\n'), 0o644)
}

// ReadRecord returns the record beside programFile, also when another program took the place of the linked one since.
func ReadRecord(programFile string) (Record, error) {
	file := recordFile(programFile)
	data, err := os.ReadFile(file)
	if err != nil {
		return Record{}, fmt.Errorf("link: %w", err)
	}
	if len(data) == 0 {
		return Record{}, fmt.Errorf("link: %s is empty, so the link that made it still runs or was killed", file)
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, fmt.Errorf("link: %s: %w", file, err)
	}
	if record.Format != recordFormat {
		return Record{}, fmt.Errorf("link: %s has the format %d, and this version reads the format %d",
			file, record.Format, recordFormat)
	}
	return record, nil
}
