// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"cmp"
	"context"
	"debug/elf"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
)

// trialProgram is a program linked only to find out whether its store and its plugins give one.
type trialProgram struct {
	storeFolder   string
	pluginFolders []string
	variables     []link.Variable
}

// write links the program into a file in workFolder and returns that file and its checksum.
func (p trialProgram) write(ctx context.Context, workFolder string) (programFile, checksum string, err error) {
	inputs, err := p.readInputs()
	if err != nil {
		return "", "", err
	}
	programFile = filepath.Join(workFolder, "program")
	opts := link.Options{MaxProcs: runtime.GOMAXPROCS(0), Variables: p.variables}
	record, err := link.WriteProgram(ctx, inputs, programFile, opts)
	return programFile, record.ProgramChecksum, err
}

// readInputs reads the store and the plugins of the program.
func (p trialProgram) readInputs() (*link.Inputs, error) {
	store, err := link.ReadStore(p.storeFolder)
	var plugins []*link.Plugin
	for _, folder := range p.pluginFolders {
		plugin, pluginErr := link.ReadPlugin(folder)
		plugins, err = append(plugins, plugin), cmp.Or(err, pluginErr)
	}
	if err != nil {
		return nil, err
	}
	return link.NewInputs(store, plugins...)
}

// checkSameProgram rejects a store when the program linked from it, by its checksum, is not the one in programFile.
func checkSameProgram(programFile, linkedChecksum string) error {
	checksum, err := filelist.Checksum(programFile)
	if err == nil && checksum != linkedChecksum {
		return fmt.Errorf("the store gives another program than %s: the release has to give the linker -s -w -buildid=, "+
			"Variables has to hold each variable it set and its value, in the order of its flags, "+
			"and ModuleFolder has to be its source", programFile)
	}
	return err
}

// checkStaticallyLinked rejects a program that starts only on a machine with a loader and the libraries it names.
func checkStaticallyLinked(programFile string) error {
	program, err := elf.Open(programFile)
	if err != nil {
		return err
	}
	defer func() { _ = program.Close() }()
	isLoaderPath := func(p *elf.Prog) bool { return p.Type == elf.PT_INTERP }
	libraries, err := program.ImportedLibraries()
	if err == nil && slices.ContainsFunc(program.Progs, isLoaderPath) {
		return fmt.Errorf("the program needs the loader and the libraries %q of the machine it runs on", libraries)
	}
	return err
}
