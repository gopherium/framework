// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"path"
	"slices"
	"strings"
)

// filesByPattern returns the files each embed pattern matches, out of all the embedded files of a package.
func filesByPattern(patterns, files []string) map[string][]string {
	filesByPattern := map[string][]string{}
	for _, pattern := range patterns {
		for _, file := range files {
			if isMatchedBy(file, pattern) {
				filesByPattern[pattern] = append(filesByPattern[pattern], file)
			}
		}
	}
	return filesByPattern
}

// isMatchedBy reports whether an embed pattern matches file or a folder above it with no hidden name in between.
func isMatchedBy(file, pattern string) bool {
	glob, includesHiddenFiles := strings.CutPrefix(pattern, "all:")
	isPassedOver := func(name string) bool { return isHidden(name) && !includesHiddenFiles }
	names := strings.Split(file, "/")
	for i := range names {
		isMatch, _ := path.Match(glob, strings.Join(names[:i+1], "/"))
		if isMatch && !slices.ContainsFunc(names[i+1:], isPassedOver) {
			return true
		}
	}
	return false
}

// isHidden reports whether an embed pattern of a folder passes over the file or folder called name.
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}
