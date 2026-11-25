// SPDX-License-Identifier: Apache-2.0

package gospa

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestCheckRegularFileThroughLinksStopsAtALinkWithAnAbsoluteTarget(t *testing.T) {
	t.Parallel()

	folder := fstest.MapFS{
		"logo.png":     {Data: []byte("logo")},
		"absolute.png": {Data: []byte("/logo.png"), Mode: fs.ModeSymlink},
	}
	if err := checkRegularFileThroughLinks(folder, "absolute.png"); err != errNoFile {
		t.Errorf(`checkRegularFileThroughLinks() = %v for a link to "/logo.png", want errNoFile`, err)
	}
}
