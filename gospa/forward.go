// SPDX-License-Identifier: Apache-2.0

package gospa

import (
	"io"
	"net/http"
	"strings"
)

// forwardOnlyReader reads a file that cannot seek as an io.ReadSeeker that seeks only before its first read.
type forwardOnlyReader struct {
	io.Reader
	size int64
}

// Seek tells the size for a seek to the end, and otherwise skips to offset.
func (f *forwardOnlyReader) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		return f.size, nil
	}
	return io.CopyN(io.Discard, f.Reader, offset)
}

// requestToServe returns r, or r without its Range header when content only moves ahead and r asks for several ranges.
func requestToServe(r *http.Request, content io.ReadSeeker) *http.Request {
	if _, isForwardOnly := content.(*forwardOnlyReader); !isForwardOnly || !strings.Contains(r.Header.Get("Range"), ",") {
		return r
	}
	requestWithoutRange := r.Clone(r.Context())
	requestWithoutRange.Header.Del("Range")
	return requestWithoutRange
}
