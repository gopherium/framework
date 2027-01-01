// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"bytes"
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

// linkname is a go:linkname line that has a name of its package stand for the symbol target.
type linkname struct {
	target   string
	position token.Position
}

// checkLinknames rejects a package with a go:linkname line for a symbol outside its module and the standard library.
func (c pluginCompiler) checkLinknames(pkg listedPackage) error {
	linknames, err := readLinknames(pkg)
	if err != nil {
		return err
	}
	for _, line := range linknames {
		if !c.isLinknameAllowed(line.target, pkg.Module.Path) {
			return fmt.Errorf("the package %s takes %s by a go:linkname line in %s, and such a line may name only "+
				"the standard library and the module it is in", pkg.ImportPath, line.target, line.position)
		}
	}
	return nil
}

// readLinknames returns the go:linkname lines with a target in the Go files of pkg.
func readLinknames(pkg listedPackage) ([]linkname, error) {
	var linknames []linkname
	for _, name := range pkg.GoFiles {
		text, err := os.ReadFile(filepath.Join(pkg.Dir, name))
		if err != nil {
			return nil, err
		}
		linknames = append(linknames, linknamesIn(name, text)...)
	}
	return linknames, nil
}

// linknamesIn returns the go:linkname lines with a target in text, which the Go file called name holds.
func linknamesIn(name string, text []byte) []linkname {
	tokenFile := token.NewFileSet().AddFile(name, -1, len(text))
	var s scanner.Scanner
	s.Init(tokenFile, text, nil, scanner.ScanComments)
	var linknames []linkname
	for pos, tok, _ := s.Scan(); tok != token.EOF; pos, tok, _ = s.Scan() {
		if tok != token.COMMENT {
			continue
		}
		line, _, _ := bytes.Cut(text[tokenFile.Offset(pos):], []byte("\n"))
		if fields := strings.Fields(string(line)); bytes.HasPrefix(line, []byte("//go:linkname")) && len(fields) > 2 {
			linknames = append(linknames, linkname{target: fields[2], position: tokenFile.PositionFor(pos, false)})
		}
	}
	return linknames
}

// isLinknameAllowed reports whether a go:linkname line in the module modulePath may name the symbol target.
func (c pluginCompiler) isLinknameAllowed(target, modulePath string) bool {
	importPath := importPathOfSymbol(target)
	if c.isStandard(strings.TrimSuffix(importPath, "_test")) {
		return true
	}
	return hasPathPrefix(importPath, modulePath) && !c.containsProgramPackage(target, modulePath)
}

// isStandard reports whether the store holds the package importPath as one of the standard library.
func (c pluginCompiler) isStandard(importPath string) bool {
	return c.store.Archives[importPath] != "" && c.programModulePathOf(importPath) == ""
}

// containsProgramPackage reports whether symbol contains the path of a package the program has outside modulePath.
func (c pluginCompiler) containsProgramPackage(symbol, modulePath string) bool {
	symbol = strings.ReplaceAll(symbol, escapedDot, ".")
	for importPath := range c.store.Archives {
		programModulePath := c.programModulePathOf(importPath)
		isOutside := programModulePath != "" && programModulePath != modulePath
		if isOutside && strings.Contains("."+symbol, "."+importPath+".") {
			return true
		}
	}
	return false
}

// programModulePathOf returns the path of the program's module with the package importPath, if any.
func (c pluginCompiler) programModulePathOf(importPath string) string {
	modulePath := ""
	for _, module := range append([]*debug.Module{&c.store.BuildInfo.Main}, c.store.BuildInfo.Deps...) {
		if hasPathPrefix(importPath, module.Path) && len(module.Path) > len(modulePath) {
			modulePath = module.Path
		}
	}
	return modulePath
}

// escapedDot is what a symbol has for a dot in the last element of an import path.
const escapedDot = "%2e"

// importPathOfSymbol returns the import path a symbol starts with, such as runtime for runtime.nanotime, if any.
func importPathOfSymbol(symbol string) string {
	symbol, _, _ = strings.Cut(symbol, "[")
	lastSlash := strings.LastIndex(symbol, "/")
	dot := strings.Index(symbol[lastSlash+1:], ".")
	if dot < 0 {
		return ""
	}
	return strings.ReplaceAll(symbol[:lastSlash+1+dot], escapedDot, ".")
}
