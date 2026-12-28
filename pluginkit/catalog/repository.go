// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// maxTimestampSize is the most bytes a timestamp file can have.
const maxTimestampSize = 64 << 10

// ErrOlderList reports a repository that names an older list than the program has read, as a web cache can for a while.
var ErrOlderList = errors.New("it names an older list than this program has read")

// Repository is a web address that offers compiled plugins, and what a program trusts of it. It needs every field.
type Repository struct {
	Address *url.URL
	// Client asks for the files, sending no cookie and following no redirect, and waits for ever without a Timeout.
	Client *http.Client
	// TimestampKeys can sign the timestamp file, and ListKeys can sign a list.
	TimestampKeys, ListKeys []ed25519.PublicKey
	// MaxListSize is the most bytes a list file can have.
	MaxListSize int64
}

// FetchList returns the newest list, rejecting one older than lastSerial, the serial of the last list it returned.
func (r Repository) FetchList(ctx context.Context, lastSerial int64, now time.Time) (*List, error) {
	timestamp, err := r.fetchTimestamp(ctx, lastSerial, now)
	if err != nil {
		return nil, err
	}
	return r.fetchNamedList(ctx, timestamp, now)
}

// fetchTimestamp returns the content of the timestamp file, once the list it names can be used at now.
func (r Repository) fetchTimestamp(ctx context.Context, lastSerial int64, now time.Time) (timestampContent, error) {
	var timestamp timestampContent
	err := r.fetch(ctx, TimestampPath, maxTimestampSize, func(file []byte) error {
		if err := readSignedFile(file, r.TimestampKeys, timestampHeader, &timestamp); err != nil {
			return err
		}
		return r.checkTimestamp(timestamp, lastSerial, now)
	})
	return timestamp, err
}

// checkTimestamp returns why the list that timestamp names cannot be used at now.
func (r Repository) checkTimestamp(timestamp timestampContent, lastSerial int64, now time.Time) error {
	if timestamp.Serial < lastSerial {
		return fmt.Errorf("%w: the list %d after the list %d", ErrOlderList, timestamp.Serial, lastSerial)
	}
	if timestamp.Size > r.MaxListSize {
		return fmt.Errorf("it names a list of %d bytes, and this program reads at most %d bytes",
			timestamp.Size, r.MaxListSize)
	}
	return checkExpiry(timestamp.Expires, now)
}

// fetchNamedList returns the list that timestamp names, once it can be used at now.
func (r Repository) fetchNamedList(ctx context.Context, timestamp timestampContent, now time.Time) (*List, error) {
	var list listContent
	err := r.fetch(ctx, ListPath(timestamp.Serial), timestamp.Size, func(file []byte) error {
		if checksumOf(file) != timestamp.Checksum {
			return errors.New("its SHA-256 is not the one the timestamp file names")
		}
		if err := readSignedFile(file, r.ListKeys, listHeader, &list); err != nil {
			return err
		}
		if list.Serial != timestamp.Serial {
			return fmt.Errorf("it is the list %d, and the timestamp file names the list %d", list.Serial, timestamp.Serial)
		}
		return checkExpiry(list.Expires, now)
	})
	if err != nil {
		return nil, err
	}
	return &list.List, nil
}

// fetch downloads the file at path and gives it to readFile, rejecting one of more than maxSize bytes.
func (r Repository) fetch(ctx context.Context, path string, maxSize int64, readFile func(file []byte) error) error {
	address := r.Address.JoinPath(path)
	file, err := r.download(ctx, address.String(), maxSize)
	if err == nil {
		err = readFile(file)
	}
	if err != nil {
		return fmt.Errorf("catalog: %s: %w", address.Redacted(), errorCause(err))
	}
	return nil
}

// errorCause returns the error an *url.Error wraps, without its address and password, and any other err as it is.
func errorCause(err error) error {
	if urlErr, isURLError := errors.AsType[*url.Error](err); isURLError {
		return urlErr.Err
	}
	return err
}

// download returns the file at address, rejecting one of more than maxSize bytes.
func (r Repository) download(ctx context.Context, address string, maxSize int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	client := *r.Client
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the web server answered with the status %d", response.StatusCode)
	}
	file, err := io.ReadAll(io.LimitReader(response.Body, maxSize+1))
	if err == nil && int64(len(file)) > maxSize {
		err = fmt.Errorf("it has more than %d bytes", maxSize)
	}
	return file, err
}
