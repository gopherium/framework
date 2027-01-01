// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"slices"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

// buildProgram writes the source of greeter 1.4.0 and builds the program from it.
func (w *world) buildProgram() error {
	source, err := linktest.NewStoreSource(w.t.TempDir(), "1.4.0")
	w.storeSource = source
	return err
}

// buildProgramWithFlags writes the source of greeter 1.4.0 and builds the program from it with flags.
func (w *world) buildProgramWithFlags(flags ...string) error {
	return errors.Join(
		w.buildProgram(), linktest.BuildGreeter(w.storeSource.ModuleFolder, w.storeSource.ProgramFile, flags...),
	)
}

// buildProgramWithUnlistedVariable builds greeter with two variables, of which the source of its store lists one.
func (w *world) buildProgramWithUnlistedVariable() error {
	w.errorTexts["the program"] = []string{"greeter"}
	err := w.buildProgram()
	w.storeSource.Variables = linktest.Variables[:1]
	return err
}

// requireNewerLibrary has the source of the program ask for version 0.3.0 of the library words.
func (w *world) requireNewerLibrary() error {
	w.errorTexts["both versions"] = []string{"v0.2.0", "v0.3.0"}
	return linktest.RunGo(w.storeSource.ModuleFolder, "get", "example.com/words@v0.3.0")
}

// addExtraPackages has the store of the program hold the package path and all below it, for plugins.
func (w *world) addExtraPackages(path string) {
	w.storeSource.ExtraPackages = append(w.storeSource.ExtraPackages, path+"/...")
}

// makeStore makes a store of the program and keeps its checksum.
func (w *world) makeStore(ctx context.Context) {
	w.storeFolder = w.newPath("store")
	w.err = compile.WriteStore(ctx, w.storeSource, w.storeFolder)
	if store, err := link.ReadStore(w.storeFolder); err == nil {
		w.checksums = append(w.checksums, store.Checksum)
	}
}

// makeStoreTwice makes two stores of the program.
func (w *world) makeStoreTwice(ctx context.Context) {
	w.makeStore(ctx)
	if w.err == nil {
		w.makeStore(ctx)
	}
}

// checkStoreIdentity checks that the store names version and the commit and the platform of the program.
func (w *world) checkStoreIdentity(version string) error {
	if w.err != nil {
		return w.err
	}
	store, err := link.ReadStore(w.storeFolder)
	if err != nil {
		return err
	}
	got := []string{store.Version, store.Commit, store.Platform}
	want := []string{version, w.storeSource.Commit, runtime.GOOS + "/" + runtime.GOARCH}
	if !slices.Equal(got, want) {
		return fmt.Errorf("the store names %q, want %q", got, want)
	}
	return nil
}

// checkPackageInStore checks that the package importPath is in the store when isWanted, and that it is not otherwise.
func (w *world) checkPackageInStore(importPath string, isWanted bool) error {
	if w.err != nil {
		return w.err
	}
	store, err := filelist.ReadStore(w.storeFolder)
	if err != nil {
		return err
	}
	if isInStore := store.Archives[importPath] != ""; isInStore != isWanted {
		return fmt.Errorf("the package %s is in the store: %t, want %t", importPath, isInStore, isWanted)
	}
	return nil
}

// checkNoStore checks that the folder of the store is gone.
func (w *world) checkNoStore() error {
	if _, err := os.Stat(w.storeFolder); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the folder of the store answers %w, want %w", err, fs.ErrNotExist)
	}
	return nil
}

// bindStoreSteps binds the steps that make a store.
func bindStoreSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the program "greeter" 1\.4\.0 and its source$`, w.buildProgram)
	sc.Step(`^the program "greeter" built with debug information$`,
		func() error { return w.buildProgramWithFlags("-trimpath", "-buildvcs=false") })
	sc.Step(`^the program "greeter" built with a variable that is not listed for its store$`,
		w.buildProgramWithUnlistedVariable)
	sc.Step(`^the program "greeter" built with version 0\.2\.0 of the library "words"$`, w.buildProgram)
	sc.Step(`^its source asks for version 0\.3\.0 of "words" since then$`, w.requireNewerLibrary)
	sc.Step(`^a plugin may import "([^"]*)" and all packages below it$`, w.addExtraPackages)
	sc.Step(`^its store is made$`, w.makeStore)
	sc.Step(`^its store is made twice$`, w.makeStoreTwice)
	sc.Step(`^the store names the version ([0-9.]+), the commit and the platform of the program$`, w.checkStoreIdentity)
	sc.Step(`^the store holds "([^"]*)"(?:, which "[^"]*" imports)?$`,
		func(importPath string) error { return w.checkPackageInStore(importPath, true) })
	sc.Step(`^the store does not hold "([^"]*)"$`,
		func(importPath string) error { return w.checkPackageInStore(importPath, false) })
	sc.Step(`^there is no store$`, w.checkNoStore)
}
