// SPDX-License-Identifier: Apache-2.0

package link

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/gotool"
)

// Options say how a program is linked.
type Options struct {
	// MaxProcs is how many processors the compiler and the linker use at once.
	MaxProcs int
	// Variables give a value to each string variable the linker set in the released program.
	Variables []Variable
}

// Variable is a string variable of a program, such as main.version, and its value.
type Variable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// WriteProgram links inputs into the new file programFile and writes its record beside it, or leaves neither.
func WriteProgram(ctx context.Context, inputs *Inputs, programFile string, opts Options) (Record, error) {
	folder, name := filepath.Split(programFile)
	folder, pathErr := filelist.RealPath(folder)
	programFile = filepath.Join(folder, name)
	variables, err := inputs.store.sortedVariables(opts.Variables)
	if err := cmp.Or(pathErr, err, checkOptions(inputs.store, opts)); err != nil {
		return Record{}, fmt.Errorf("link: %w", err)
	}
	workFolder, err := os.MkdirTemp(folder, "link-")
	if err == nil {
		defer func() { _ = os.RemoveAll(workFolder) }()
		err = createRecord(programFile)
	}
	if err != nil {
		return Record{}, fmt.Errorf("link: %w", err)
	}
	opts.Variables = variables
	record := newRecord(inputs, variables)
	err = inputs.linkProgram(ctx, workFolder, programFile, opts)
	if err == nil {
		record.ProgramChecksum, err = filelist.Checksum(programFile)
		err = cmp.Or(err, record.write(programFile))
	}
	if err != nil {
		_, _ = os.Remove(programFile), os.Remove(recordFile(programFile))
		return Record{}, fmt.Errorf("link: %w", err)
	}
	return record, nil
}

// sortedVariables returns variables in the order the released program got them, or rejects others than those.
func (s *Store) sortedVariables(variables []Variable) ([]Variable, error) {
	var names []string
	valuesByName := map[string][]string{}
	for _, variable := range variables {
		names = append(names, variable.Name)
		valuesByName[variable.Name] = append(valuesByName[variable.Name], variable.Value)
	}
	releasedNames := s.list.VariableNames
	if !slices.Equal(slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(releasedNames))) {
		return nil, fmt.Errorf("the variables %q are given a value, and the released program needs one for each of %q",
			names, releasedNames)
	}
	var sortedVariables []Variable
	for _, name := range releasedNames {
		sortedVariables = append(sortedVariables, Variable{Name: name, Value: valuesByName[name][0]})
		valuesByName[name] = valuesByName[name][1:]
	}
	return sortedVariables, nil
}

// checkOptions rejects opts with no processor and a store for another platform than this machine.
func checkOptions(store *Store, opts Options) error {
	if opts.MaxProcs < 1 {
		return fmt.Errorf("MaxProcs is %d, and a link needs one processor at least", opts.MaxProcs)
	}
	if platform := runtime.GOOS + "/" + runtime.GOARCH; store.Platform != platform {
		return fmt.Errorf("the store is for %s, and this machine is %s", store.Platform, platform)
	}
	return nil
}

// linkProgram compiles the main package with the plugins in workFolder and links it into programFile.
func (i *Inputs) linkProgram(ctx context.Context, workFolder, programFile string, opts Options) error {
	mainPackage, err := writeMainPackage(i, workFolder)
	if err != nil {
		return err
	}
	list, archives, mainArchive := i.store.list, i.archives(), filepath.Join(workFolder, "main.a")
	tools := gotool.Tools{
		Folder: filepath.Join(list.Folder, filelist.ToolsFolder), WorkFolder: workFolder,
		Settings: list.BuildInfo.Settings, MaxProcs: opts.MaxProcs,
	}
	if err := tools.Compile(ctx, mainPackage, archives, mainArchive); err != nil {
		return err
	}
	source := gotool.ProgramSource{MainArchive: mainArchive, Archives: archives, BuildInfo: i.buildInfo()}
	for _, variable := range opts.Variables {
		source.Variables = append(source.Variables, variable.Name+"="+variable.Value)
	}
	if err := tools.Link(ctx, source, programFile); err != nil {
		return err
	}
	return i.checkFiles(ctx)
}
