// SPDX-License-Identifier: Apache-2.0

package catalogtest_test

import (
	"bytes"
	"crypto/ed25519"
	"reflect"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/catalogtest"
)

// recorder is a [testing.TB] that counts the failures it is told about and goes on.
type recorder struct {
	testing.TB
	failures int
}

// Helper marks nothing.
func (r *recorder) Helper() {}

// Fatalf counts the failure and returns, where a real test would stop.
func (r *recorder) Fatalf(string, ...any) { r.failures++ }

// newKey returns the signing key whose seed is 32 times 1.
func newKey() ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, ed25519.SeedSize))
}

func TestAProgramReadsTheSignedList(t *testing.T) {
	t.Parallel()

	key := newKey()
	want := &catalog.List{
		Serial: 20, Expires: time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC),
		Plugins: []catalog.Plugin{{ID: "../Events", Versions: []catalog.PluginVersion{{Version: "wrong"}}}},
	}

	file := catalogtest.SignList(t, *want, key)

	list, err := catalog.ReadList(file, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)})

	if err != nil || !reflect.DeepEqual(list, want) {
		t.Errorf("ReadList() = %+v, %v, want %+v", list, err, want)
	}
}

func TestAListJSONCannotWriteStopsTheTest(t *testing.T) {
	t.Parallel()

	r := &recorder{}
	year10000 := time.Date(10000, time.January, 1, 0, 0, 0, 0, time.UTC)

	file := catalogtest.SignList(r, catalog.List{Expires: year10000}, newKey())

	if r.failures != 1 || file != nil {
		t.Errorf("SignList() = %q with %d failures, want no file and 1 failure", file, r.failures)
	}
}
