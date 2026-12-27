// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
)

// world is what one scenario makes and finds.
type world struct {
	t *testing.T
	// storeSource is what a store is made from, and storeFolder holds the store in use.
	storeSource compile.StoreSource
	storeFolder string
	// pluginSource names the plugin a scenario compiles.
	pluginSource compile.PluginSource
	// pluginFolders are the folders of the compiled plugins by name, and pluginVersions the versions of their modules.
	pluginFolders, pluginVersions map[string]string
	// machineEnv holds the environment variables the program is linked under.
	machineEnv map[string]string
	// checksums are those of the stores or of the plugins the scenario made twice.
	checksums []string
	programs  []linkedProgram
	// err is why the last step under test was rejected.
	err error
	// errorTexts are what an error holds when it mentions a thing, such as the library.
	errorTexts map[string][]string
}

// linkedProgram is one program a scenario linked, with its record.
type linkedProgram struct {
	file   string
	record link.Record
}

// newWorld returns the world of one scenario, whose folders are gone after t.
func newWorld(t *testing.T) *world {
	return &world{
		t: t, pluginFolders: map[string]string{}, pluginVersions: map[string]string{}, errorTexts: map[string][]string{},
	}
}

// newPath returns the path of a file or folder that does not exist yet, in a folder of its own.
func (w *world) newPath(name string) string { return filepath.Join(w.t.TempDir(), name) }

// linkPlugins links the plugins called names in that order, with variables, under the environment of the machine.
func (w *world) linkPlugins(ctx context.Context, variables []link.Variable, names ...string) {
	program := linkedProgram{file: w.newPath("greeter")}
	defer setEnv(w.machineEnv)()
	inputs, err := w.readInputs(names)
	if err == nil {
		opts := link.Options{MaxProcs: 1, Variables: variables}
		program.record, err = link.WriteProgram(ctx, inputs, program.file, opts)
	}
	w.programs, w.err = append(w.programs, program), err
}

// readInputs reads the store and the plugins called names and returns them as the inputs of one program.
func (w *world) readInputs(names []string) (*link.Inputs, error) {
	store, err := link.ReadStore(w.storeFolder)
	var plugins []*link.Plugin
	for _, name := range names {
		plugin, pluginErr := link.ReadPlugin(w.pluginFolders[name])
		plugins, err = append(plugins, plugin), errors.Join(err, pluginErr)
	}
	if err != nil {
		return nil, err
	}
	return link.NewInputs(store, plugins...)
}

// checkProgramPrints checks that the last linked program runs and prints each of texts.
func (w *world) checkProgramPrints(texts ...string) error {
	if w.err != nil {
		return w.err
	}
	out, err := exec.Command(w.programs[len(w.programs)-1].file).Output()
	if err != nil {
		return err
	}
	for _, text := range texts {
		if !strings.Contains(string(out), text) {
			return fmt.Errorf("the program prints %q, want %q in it", out, text)
		}
	}
	return nil
}

// checkSameChecksum checks that what the scenario made twice has one checksum.
func (w *world) checkSameChecksum() error {
	if w.err != nil {
		return w.err
	}
	if len(w.checksums) != 2 || w.checksums[0] != w.checksums[1] {
		return fmt.Errorf("the checksums are %q, want the same one twice", w.checksums)
	}
	return nil
}

// mentionPattern matches one mention in a list such as: "hello", 1.3.0 and the library.
var mentionPattern = regexp.MustCompile(`"[^"]*"|[0-9][0-9.]*|(?:the|both) [a-z]+`)

// checkErrorMentions checks that the last step was rejected with an error that holds each mention in list.
func (w *world) checkErrorMentions(list string) error {
	if w.err == nil {
		return errors.New("it was not rejected")
	}
	for _, mention := range mentionPattern.FindAllString(list, -1) {
		for _, text := range w.textsOfMention(mention) {
			if !strings.Contains(w.err.Error(), text) {
				return fmt.Errorf("the error does not hold %q: %w", text, w.err)
			}
		}
	}
	return nil
}

// textsOfMention returns what an error holds when it mentions a thing, which is mention itself for any other thing.
func (w *world) textsOfMention(mention string) []string {
	if texts, isKnown := w.errorTexts[mention]; isKnown {
		return texts
	}
	return []string{strings.Trim(mention, `"`)}
}

// checkDamageError checks that the last step was rejected as damaged, with file named.
func (w *world) checkDamageError(file string) error {
	if !errors.Is(w.err, link.ErrFileDamaged) {
		return fmt.Errorf("the error is %w, want %w", w.err, link.ErrFileDamaged)
	}
	return w.checkErrorMentions(file)
}

// bindSharedSteps binds the steps that more than one feature uses.
func bindSharedSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^it is rejected, and the error names (.*)$`, w.checkErrorMentions)
	sc.Step(`^it is rejected as damaged, and the error names (.*)$`, w.checkDamageError)
	sc.Step(`^both have the same checksum$`, w.checkSameChecksum)
}
