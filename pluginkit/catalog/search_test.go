// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/catalog"
)

// newAuthors returns one author for each of names.
func newAuthors(names ...string) []catalog.Author {
	var authors []catalog.Author
	for _, name := range names {
		authors = append(authors, catalog.Author{Name: name})
	}
	return authors
}

// newSearchList returns a list with open plugins that share words, and a closed one.
func newSearchList() catalog.List {
	return catalog.List{Plugins: []catalog.Plugin{
		{ID: "mail-log", Name: "E-Mail Log", Description: "Keeps mail 90 days.", Authors: newAuthors("Example Lab")},
		{ID: "viewer", Name: "Mail Log Viewer", Description: "Shows what was sent."},
		{ID: "shop", Name: "WooCommerce", Description: "Sells SEO tools.", Authors: newAuthors("Example Lab")},
		{ID: "bookings", Name: "Events Calendar", Description: "Shows a month.", Authors: newAuthors("Zoë Perez")},
		{ID: "events", Name: "Reservations", Description: "Counts guests.", Authors: newAuthors("Maria Perez")},
		{ID: "events-map", Name: "Town Map", Description: "Shows a map.", Authors: newAuthors("Maria Perez", "Ana Lopez")},
		{ID: "guests", Name: "Guest List", Description: "Counts who comes.", Authors: newAuthors("Events Club")},
		{ID: "alarms", Name: "alarms", Description: "Tells who comes to events."},
		{ID: "old-events", Name: "Old Events", ClosedReason: "it lets strangers read drafts"},
	}}
}

func TestASearchFindsTheNearestPluginFirst(t *testing.T) {
	t.Parallel()

	allIDs := []string{"alarms", "mail-log", "bookings", "guests", "viewer", "events", "events-map", "shop"}
	for _, tc := range []struct {
		name  string
		query catalog.Query
		want  []string
	}{
		{"an empty query", catalog.Query{}, allIDs},
		{"a search without a letter", catalog.Query{Search: " -!- ", Author: "?"}, allIDs},
		{"an id, a name, a word of an id, an author, a description", catalog.Query{Search: "events"},
			[]string{"events", "bookings", "events-map", "guests", "alarms"}},
		{"another case", catalog.Query{Search: "EVENTS cal"}, []string{"bookings"}},
		{"an id written as words", catalog.Query{Search: "Mail Log"}, []string{"mail-log", "viewer"}},
		{"a number", catalog.Query{Search: "90"}, []string{"mail-log"}},
		{"the start of a later word", catalog.Query{Search: "cal"}, []string{"bookings"}},
		{"the words in another order", catalog.Query{Search: "calendar events"}, []string{"bookings"}},
		{"a word that is not there", catalog.Query{Search: "events photos"}, []string{}},
		{"words from every field", catalog.Query{Search: "guest club counts"}, []string{"guests"}},
		{"the start of a word", catalog.Query{Search: "res"}, []string{"events"}},
		{"the end of a word", catalog.Query{Search: "vations"}, []string{}},
		{"a word that starts at a capital", catalog.Query{Search: "commerce"}, []string{"shop"}},
		{"a letter inside a word of capitals", catalog.Query{Search: "eo"}, []string{}},
		{"a whole name with a capital inside", catalog.Query{Search: "woocommerce"}, []string{"shop"}},
		{"a letter with an accent", catalog.Query{Search: "ZOË"}, []string{"bookings"}},
		{"a closed plugin", catalog.Query{Search: "old"}, []string{}},
		{"an author", catalog.Query{Author: "maria"}, []string{"events", "events-map"}},
		{"the second author", catalog.Query{Author: "lopez ana"}, []string{"events-map"}},
		{"words of two authors as one author", catalog.Query{Author: "maria lopez"}, []string{}},
		{"words of two authors", catalog.Query{Search: "maria lopez"}, []string{"events-map"}},
		{"an author by a word of an id", catalog.Query{Author: "bookings"}, []string{}},
		{"an author and a word", catalog.Query{Search: "events", Author: "perez"},
			[]string{"events", "bookings", "events-map"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			list := newSearchList()
			ids := []string{}
			for _, plugin := range list.Search(tc.query) {
				ids = append(ids, plugin.ID)
			}

			if !slices.Equal(ids, tc.want) {
				t.Errorf("Search(%+v) = %q, want %q", tc.query, ids, tc.want)
			}
		})
	}
}

func TestAWordStartsAtACapital(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, search string
		isFound      bool
	}{
		{"WooCommerce", "commerce", true},
		{"MakePDF", "pdf", true},
		{"HTTPServer", "server", true},
		{"HTTPServer", "https", true},
		{"HTTPServer", "pserver", false},
		{"OAuth", "auth", true},
		{"IDs", "ds", false},
		{"URLsList", "lslist", false},
		{"URLsList", "list", true},
		{"VPNx", "nx", false},
		{"Word2Vec", "vec", true},
		{"Word2vec", "vec", false},
		{"\u5199\u771fViewer", "viewer", true},
		{"SEO", "eo", false},
		{"SEO", "o", false},
	} {
		list := catalog.List{Plugins: []catalog.Plugin{{ID: "photos", Name: tc.name}}}

		if plugins := list.Search(catalog.Query{Search: tc.search}); len(plugins) == 1 != tc.isFound {
			t.Errorf("Search(%s) = %+v among %s, want it found: %t", tc.search, plugins, tc.name, tc.isFound)
		}
	}
}

func TestPluginsOfOneNameAreInTheOrderOfTheirIDs(t *testing.T) {
	t.Parallel()

	list := catalog.List{Plugins: []catalog.Plugin{{ID: "b", Name: "Map"}, {ID: "c", Name: "map"}, {ID: "a", Name: "MAP"}}}

	want := []catalog.Plugin{{ID: "a", Name: "MAP"}, {ID: "b", Name: "Map"}, {ID: "c", Name: "map"}}
	if plugins := list.Search(catalog.Query{Search: "map"}); !reflect.DeepEqual(plugins, want) {
		t.Errorf("Search(map) = %+v, want %+v", plugins, want)
	}
}

func TestASearchChangesNothingAndNeverAnswersNil(t *testing.T) {
	t.Parallel()

	list := newSearchList()
	list.Search(catalog.Query{Search: "events"})
	emptyList := catalog.List{}

	if want := newSearchList(); !reflect.DeepEqual(list, want) {
		t.Errorf("the list is %+v after a search, want %+v", list, want)
	}
	if plugins := emptyList.Search(catalog.Query{}); plugins == nil {
		t.Error("Search() of an empty list = nil, want an empty slice")
	}
}

func TestAWordThatIsRepeatedIsLookedForOnce(t *testing.T) {
	t.Parallel()

	plugin := catalog.Plugin{
		ID: "events", Name: "Events", Description: strings.Repeat("word ", 28) + "last",
		Authors: newAuthors(strings.Repeat("name ", 10) + "last"),
	}
	list := catalog.List{Plugins: slices.Repeat([]catalog.Plugin{plugin}, 5000)}
	repeatedWord := strings.Repeat("last ", 1_000_000)
	start := time.Now()

	plugins := list.Search(catalog.Query{Search: repeatedWord, Author: repeatedWord})

	if elapsed := time.Since(start); len(plugins) != len(list.Plugins) || elapsed > 20*time.Second {
		t.Errorf("Search() found %d plugins in %s, want %d within 20s", len(plugins), elapsed, len(list.Plugins))
	}
}
