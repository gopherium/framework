// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"cmp"
	"fmt"
	"maps"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

// requiredSettings are the build settings a link repeats, so every program a store is made from has them.
var requiredSettings = map[string]string{
	"-buildmode": "exe", "-compiler": "gc", "-gcflags": "all=-dwarf=false", "-trimpath": "true",
	"CGO_ENABLED": "0", "GOARCH": runtime.GOARCH, "GOOS": "linux",
}

// allowedKeys are the keys of the build settings a program may have with any value.
var allowedKeys = []string{
	"-tags", "DefaultGODEBUG", archEnvKey(runtime.GOARCH), "vcs", "vcs.revision", "vcs.time", "vcs.modified",
}

// archEnvKey returns the key the go command records the version of the architecture goarch under, such as GOAMD64.
func archEnvKey(goarch string) string {
	return "GO" + strings.ToUpper(strings.TrimSuffix(goarch, "le"))
}

// checkSettings rejects a program with a build setting a link does not repeat.
func checkSettings(settings []debug.BuildSetting) error {
	return cmp.Or(checkRequiredSettings(settings), checkSettingKeys(settings))
}

// checkRequiredSettings rejects a program that lacks a required build setting or has it with another value.
func checkRequiredSettings(settings []debug.BuildSetting) error {
	values := map[string]string{}
	for _, setting := range settings {
		values[setting.Key] = setting.Value
	}
	for _, key := range slices.Sorted(maps.Keys(requiredSettings)) {
		if values[key] != requiredSettings[key] {
			return fmt.Errorf("the program was built with %s=%s, and a store made on this machine needs %s=%s",
				key, values[key], key, requiredSettings[key])
		}
	}
	return nil
}

// checkSettingKeys rejects a program with a build setting that is neither required nor allowed.
func checkSettingKeys(settings []debug.BuildSetting) error {
	for _, setting := range settings {
		if requiredSettings[setting.Key] == "" && !slices.Contains(allowedKeys, setting.Key) {
			return fmt.Errorf("the program was built with %s=%s, which a store cannot repeat", setting.Key, setting.Value)
		}
	}
	return nil
}
