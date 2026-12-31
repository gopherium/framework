// SPDX-License-Identifier: Apache-2.0

// Package catalogtest signs the lists a test needs, those with a mistake too.
package catalogtest

import (
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/json"
	"slices"
	"testing"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/signature"
)

// SignList returns the list file of list, signed with key and not checked.
func SignList(t testing.TB, list catalog.List, key ed25519.PrivateKey) []byte {
	t.Helper()
	content, err := json.Marshal(struct {
		Type   string `json:"type"`
		Format int    `json:"format"`
		catalog.List
	}{"list", 1, list})
	if err != nil {
		t.Fatalf("the list cannot be signed: %v", err)
		return nil
	}
	return slices.Concat([]byte(signature.Sign(key, sha512.Sum384(content))), []byte("\n"), content)
}
