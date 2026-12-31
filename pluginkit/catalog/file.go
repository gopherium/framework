// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/gopherium/framework/pluginkit/catalog/signature"
)

// TimestampPath is where the timestamp file is in a repository, which is published after the list file it names.
const TimestampPath = "v1/timestamp.txt"

// fileHeader is what the content of a signed file starts with: what the file is, and the number of its layout.
type fileHeader struct {
	Type   string `json:"type"`
	Format int    `json:"format"`
}

// listHeader is the header of the list files this package writes and reads.
var listHeader = fileHeader{Type: "list", Format: 1}

// timestampHeader is the header of the timestamp files this package writes and reads.
var timestampHeader = fileHeader{Type: "timestamp", Format: 1}

// listContent is what a list file says.
type listContent struct {
	fileHeader
	List
}

// timestampContent is what a timestamp file says: which list file is the newest one.
type timestampContent struct {
	fileHeader
	Serial  int64     `json:"serial"`
	Expires time.Time `json:"expires"`
	// Size and Checksum are those of the whole list file, the checksum as SHA-256 in hex.
	Size     int64  `json:"size"`
	Checksum string `json:"checksum"`
}

// ListPath returns where the list file of serial is in a repository, which never changes once it is published.
func ListPath(serial int64) string { return "v1/lists/" + strconv.FormatInt(serial, 10) + ".txt" }

// ReadList returns the list of file, an expired one too, once one of keys signed it.
func ReadList(file []byte, keys []ed25519.PublicKey) (*List, error) {
	var list listContent
	if err := readSignedFile(file, keys, listHeader, &list); err != nil {
		return nil, fmt.Errorf("catalog: the list file: %w", err)
	}
	return &list.List, nil
}

// SignList returns the list file of list, signed with key.
func SignList(list List, key ed25519.PrivateKey) ([]byte, error) {
	return signContent(listContent{fileHeader: listHeader, List: list}, key)
}

// SignTimestamp returns the timestamp file, signed with key, that names listFile as the newest one until expires.
func SignTimestamp(listFile []byte, expires time.Time, key ed25519.PrivateKey) ([]byte, error) {
	_, content, _ := bytes.Cut(listFile, []byte("\n"))
	var list listContent
	if err := decodeContent(content, listHeader, &list); err != nil {
		return nil, fmt.Errorf("catalog: the list file: %w", err)
	}
	return signContent(timestampContent{
		fileHeader: timestampHeader, Serial: list.Serial, Expires: expires,
		Size: int64(len(listFile)), Checksum: checksumOf(listFile),
	}, key)
}

// signContent returns the file of content: its signature by key in the first line, then content as JSON.
func signContent(content any, key ed25519.PrivateKey) ([]byte, error) {
	data, err := json.Marshal(content)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	return slices.Concat([]byte(signature.Sign(key, sha512.Sum384(data))), []byte("\n"), data), nil
}

// readSignedFile decodes the content of file into content, once one of keys signed it and it starts with wantHeader.
func readSignedFile(file []byte, keys []ed25519.PublicKey, wantHeader fileHeader, content any) error {
	firstLine, data, _ := bytes.Cut(file, []byte("\n"))
	digest := sha512.Sum384(data)
	isSigned := slices.ContainsFunc(keys, func(key ed25519.PublicKey) bool {
		return signature.Verify(key, digest, string(firstLine)) == nil
	})
	if !isSigned {
		return fmt.Errorf("its first line is no signature of the rest by one of the %d keys this program trusts", len(keys))
	}
	return decodeContent(data, wantHeader, content)
}

// decodeContent decodes data into content, once it starts with wantHeader.
func decodeContent(data []byte, wantHeader fileHeader, content any) error {
	var header fileHeader
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	if header != wantHeader {
		return fmt.Errorf("it is a %q of the format %d, and this program needs a %q of the format %d",
			header.Type, header.Format, wantHeader.Type, wantHeader.Format)
	}
	return json.Unmarshal(data, content)
}

// checkExpiry returns an error once now has reached expires.
func checkExpiry(expires, now time.Time) error {
	if !now.Before(expires) {
		return fmt.Errorf("it expired at %s, and the clock of this machine reads %s",
			expires.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
	}
	return nil
}

// checksumOf returns the SHA-256 of file in hex.
func checksumOf(file []byte) string {
	checksum := sha256.Sum256(file)
	return hex.EncodeToString(checksum[:])
}
