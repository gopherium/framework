// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/catalogtest"
)

func TestAListFileIsReadWithEveryField(t *testing.T) {
	t.Parallel()

	const archiveText = `{"url": "https://example.com/a.tar.gz", "size": 71680, "unpacked_size": 217088, "checksum": "c1"}`
	listFile := signText(`{"type": "list", "format": 1, "serial": 20, "expires": "2027-01-31T00:00:00Z",
		"stores": [{"version": "0.22.0", "platform": "linux/amd64", "checksum": "c2", "archive": `+archiveText+`}],
		"plugins": [{
			"id": "events", "did": "did:example:events", "name": "Events", "description": "Takes reservations.",
			"authors": [{"name": "Maria Perez", "url": "https://example.com/maria"}, {"name": "Ana Lopez"}],
			"security": [{"url": "https://example.com/maria/security"}],
			"license": "Apache-2.0", "source_url": "https://example.com/maria/events",
			"closed_reason": "it lets strangers read drafts",
			"versions": [{"version": "0.0.1", "published_at": "2027-01-01T00:00:00Z", "source": `+archiveText+`,
				"builds": [{"store_checksum": "c2", "checksum": "c3", "archive": `+archiveText+`}]}]
		}]}`, listKey)

	list, err := catalog.ReadList(listFile, publicKeys(otherKey, listKey))

	archive := catalog.Archive{URL: "https://example.com/a.tar.gz", Size: 71680, UnpackedSize: 217088, Checksum: "c1"}
	want := &catalog.List{
		Serial: 20, Expires: january(31),
		Stores: []catalog.Store{{Version: "0.22.0", Platform: "linux/amd64", Checksum: "c2", Archive: archive}},
		Plugins: []catalog.Plugin{{
			ID: "events", DID: "did:example:events", Name: "Events", Description: "Takes reservations.",
			Authors:          []catalog.Author{{Name: "Maria Perez", URL: "https://example.com/maria"}, {Name: "Ana Lopez"}},
			SecurityContacts: []catalog.SecurityContact{{URL: "https://example.com/maria/security"}},
			License:          "Apache-2.0", SourceURL: "https://example.com/maria/events",
			ClosedReason: "it lets strangers read drafts",
			Versions: []catalog.PluginVersion{{Version: "0.0.1", PublishedAt: january(1), Source: archive,
				Builds: []catalog.Build{{StoreChecksum: "c2", Checksum: "c3", Archive: archive}}}},
		}},
	}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Errorf("ReadList() = %+v, %v, want %+v", list, err, want)
	}
}

func TestAFieldTheProgramDoesNotKnowIsSkipped(t *testing.T) {
	t.Parallel()

	listFile := signText(`{"type": "list", "format": 1, "serial": 20, "themes": [{"id": "dark"}], "plugins": [{
		"id": "events", "rating": {"stars": 5},
		"authors": [{"name": "Maria Perez", "email": "maria@example.com"}],
		"security": [{"url": "https://example.com/maria/security", "languages": ["en"]}],
		"versions": [{"version": "0.0.1", "signature": 7}]
	}]}`, listKey)

	list, err := catalog.ReadList(listFile, publicKeys(listKey))

	want := &catalog.List{Serial: 20, Plugins: []catalog.Plugin{{
		ID: "events", Authors: []catalog.Author{{Name: "Maria Perez"}},
		SecurityContacts: []catalog.SecurityContact{{URL: "https://example.com/maria/security"}},
		Versions:         []catalog.PluginVersion{{Version: "0.0.1"}},
	}}}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Errorf("ReadList() = %+v, %v, want %+v", list, err, want)
	}
}

func TestTheListFileHasNoSourceForAVersionWithoutOne(t *testing.T) {
	t.Parallel()

	list := catalog.List{Plugins: []catalog.Plugin{{ID: "events", Versions: []catalog.PluginVersion{{Version: "0.0.1"}}}}}

	if file := catalogtest.SignList(t, list, listKey); bytes.Contains(file, []byte(`"source"`)) {
		t.Errorf("the list file is %q, want no source in it", file)
	}
}

func TestOnlyASignedListFileIsRead(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		file []byte
		want string
	}{
		{"empty", nil, "signature"},
		{"signed by another key", signText(`{"type": "list", "format": 1}`, otherKey), "signature"},
		{"that is a timestamp file", signText(timestampText(t, nil, nil), listKey), `"timestamp"`},
		{"of a wrong type", signText(`{"type": "list", "format": 1, "stores": 1}`, listKey), "stores"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			list, err := catalog.ReadList(tc.file, publicKeys(listKey))

			if list != nil {
				t.Errorf("ReadList() = %+v, want no list", list)
			}
			checkErrorNames(t, err, "catalog: the list file: ", tc.want)
		})
	}
}
