// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/catalog"
)

// newRules returns rules that reserve feed and take two licenses.
func newRules() catalog.Rules {
	return catalog.Rules{
		ReservedIDs: []string{"feed"}, ReservedNames: []string{"RSS Feed"},
		AllowedLicenses: []string{"Apache-2.0", "MIT"},
		MaxIDLength:     20, MaxDIDLength: 40, MaxNameLength: 30, MaxDescriptionLength: 60,
	}
}

// newPlugin returns the plugin id called name with versions, which follows newRules.
func newPlugin(id, name string, versions ...string) catalog.Plugin {
	plugin := catalog.Plugin{
		ID: id, Name: name, Description: "Shows photos.", License: "MIT",
		Authors:          []catalog.Author{{Name: "Maria Perez", URL: "https://example.com/maria"}},
		SecurityContacts: []catalog.SecurityContact{{URL: "https://example.com/maria/security"}},
		SourceURL:        "https://example.com/maria/" + id,
	}
	for _, version := range versions {
		plugin.Versions = append(plugin.Versions, catalog.PluginVersion{Version: version})
	}
	return plugin
}

// checkRejected checks that newRules reject plugin beside newList with an error that has each of texts.
func checkRejected(t *testing.T, plugin catalog.Plugin, texts ...string) {
	t.Helper()
	err := newRules().CheckPlugin(plugin, newList().Plugins)
	checkErrorNames(t, err, append(texts, "catalog: the plugin ", "cannot be listed:\n")...)
}

func TestAPluginThatFollowsTheRulesIsAccepted(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func(plugin *catalog.Plugin){
		"as it is":                        func(*catalog.Plugin) {},
		"an id of one letter":             func(plugin *catalog.Plugin) { plugin.ID = "p" },
		"an id with digits":               func(plugin *catalog.Plugin) { plugin.ID = "s3-files-2" },
		"an id of the most characters":    func(plugin *catalog.Plugin) { plugin.ID = strings.Repeat("p", 20) },
		"a name with signs":               func(plugin *catalog.Plugin) { plugin.Name = "Photos & Films (2.0)" },
		"a name of digits":                func(plugin *catalog.Plugin) { plugin.Name = "2048" },
		"a listed name with a digit":      func(plugin *catalog.Plugin) { plugin.Name = "Events 2" },
		"a name of the most characters":   func(plugin *catalog.Plugin) { plugin.Name = strings.Repeat("P", 30) },
		"a long description with accents": func(plugin *catalog.Plugin) { plugin.Description = strings.Repeat("é", 60) },
		"an author with accents":          func(plugin *catalog.Plugin) { plugin.Authors[0].Name = "María Pérez" },
		"an author without an address":    func(plugin *catalog.Plugin) { plugin.Authors[0].URL = "" },
		"two authors": func(plugin *catalog.Plugin) {
			plugin.Authors = append(plugin.Authors, catalog.Author{Name: "Ana Lopez"})
		},
		"two security contacts": func(plugin *catalog.Plugin) {
			plugin.SecurityContacts = append(plugin.SecurityContacts, catalog.SecurityContact{URL: "https://example.com/help"})
		},
		"another license": func(plugin *catalog.Plugin) { plugin.License = "Apache-2.0" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			plugin := newPlugin("photos", "Photos", "0.0.1")
			change(&plugin)

			if err := newRules().CheckPlugin(plugin, newList().Plugins); err != nil {
				t.Errorf("CheckPlugin() = %v, want nil", err)
			}
		})
	}
}

func TestAWrongOrTakenIDIsRejected(t *testing.T) {
	t.Parallel()

	for id, wantTexts := range map[string][]string{
		"":                      {`the id ""`, "hyphen"},
		"Photos":                {`the id "Photos"`, "lower case"},
		"3d":                    {`the id "3d"`, "start with a letter"},
		"my--photos":            {`the id "my--photos"`, "one hyphen"},
		"photos-":               {`the id "photos-"`, "one hyphen"},
		"photos\n":              {`the id "photos\n"`},
		"../photos":             {`the id "../photos"`},
		strings.Repeat("p", 21): {"the id has 21 characters", "at most 20"},
		"feed":                  {`the id "feed" is taken`},
		"fe-ed":                 {`the id "fe-ed" is taken`, `"feed"`},
		"ev-ents":               {`the id "ev-ents" is taken`, `"events"`},
		"gal-lery":              {`the id "gal-lery" is taken`, `"gallery"`},
	} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			checkRejected(t, newPlugin(id, "Photos", "0.0.1"), wantTexts...)
		})
	}
}

func TestAWrongOrTakenNameIsRejected(t *testing.T) {
	t.Parallel()

	for name, wantTexts := range map[string][]string{
		"":                      {`the name ""`, "no letter"},
		"!!!":                   {`the name "!!!"`, "no letter"},
		strings.Repeat("P", 31): {"the name has 31 characters", "at most 30"},
		"\u0420hotos":           {`the name "\u0420hotos"`, "ASCII"},
		"Photos\u3164":          {`the name "Photos\u3164"`, "ASCII", "nobody can see"},
		"My  Photos":            {`the name "My  Photos"`, "space"},
		"rss-feed":              {`the name "rss-feed" is taken`, `"RSS Feed"`},
		"E.vents!":              {`the name "E.vents!" is taken`, `"Events"`},
		"GALLERY":               {`the name "GALLERY" is taken`, `"Gallery"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkRejected(t, newPlugin("photos", name, "0.0.1"), wantTexts...)
		})
	}
}

func TestAWrongDescriptionIsRejected(t *testing.T) {
	t.Parallel()

	for description, wantTexts := range map[string][]string{
		"":                      {`the description ""`, "no letter"},
		"\u2800":                {"the description", "no letter", "nobody can see"},
		"Shows\u2800photos.":    {`the description "Shows\u2800photos."`, "nobody can see"},
		"Photos\U00013441":      {`the description "Photos\U00013441"`, "nobody can see"},
		"Photos\ufe0f":          {`the description "Photos\ufe0f"`, "nobody can see"},
		strings.Repeat("é", 61): {"the description has 61 characters", "at most 60"},
		"Shows\nphotos.":        {`the description "Shows\nphotos."`, "nobody can see"},
		"Photos\u3164":          {`the description "Photos\u3164"`, "nobody can see"},
		"Photos\u202e":          {`the description "Photos\u202e"`, "nobody can see"},
		" Photos":               {`the description " Photos"`, "space at an end"},
		"My  photos":            {`the description "My  photos"`, "more than one"},
	} {
		t.Run(description, func(t *testing.T) {
			t.Parallel()

			plugin := newPlugin("photos", "Photos", "0.0.1")
			plugin.Description = description

			checkRejected(t, plugin, wantTexts...)
		})
	}
}

func TestADIDOfAnyMethodIsAccepted(t *testing.T) {
	t.Parallel()

	for _, did := range []string{
		"did:example:photos", "did:web:example.com%3A8443:maria:photos", "did:a1:Z_6-k.9", "did:example:caf%c3%A9",
		"did:9::p", "did:example:" + strings.Repeat("p", 28),
	} {
		plugin := newPlugin("photos", "Photos", "0.0.1")
		plugin.DID = did

		if err := newRules().CheckPlugin(plugin, newList().Plugins); err != nil {
			t.Errorf("CheckPlugin() = %v for the did %s, want nil", err, did)
		}
	}
}

func TestAWrongDIDIsRejected(t *testing.T) {
	t.Parallel()

	for _, did := range []string{
		"photos", "did", "did:", "did:example", "did:example:", "did::photos", "did:example:photos:", "did:exam-ple:photos",
		"did:Example:photos", "DID:example:photos", "my did:example:photos", "did:example:my photos", "did:example:photos\n",
		"did:example:photos%", "did:example:photos%2", "did:example:photos%2g", "did:example:photos/1",
		"did:example:photos#key", "did:example:photos?service=files", "https://example.com/photos",
	} {
		t.Run(did, func(t *testing.T) {
			t.Parallel()

			plugin := newPlugin("photos", "Photos", "0.0.1")
			plugin.DID = did

			checkRejected(t, plugin, "the did "+strconv.Quote(did)+" is no decentralized identifier such as did:web:example.com")
		})
	}
}

func TestALetterOfAnotherAlphabetShowsInTheErrorOfADID(t *testing.T) {
	t.Parallel()

	plugin := newPlugin("photos", "Photos", "0.0.1")
	plugin.DID = "did:example:ph\u043etos"

	checkRejected(t, plugin, `the did "did:example:ph\u043etos" is no decentralized identifier`)
}

func TestADIDTooLongIsRejected(t *testing.T) {
	t.Parallel()

	plugin := newPlugin("photos", "Photos", "0.0.1")
	plugin.DID = "did:example:" + strings.Repeat("p", 29)

	checkRejected(t, plugin, "the did has 41 characters, and can have at most 40")
}

func TestTheDIDOfAnotherPluginIsRejected(t *testing.T) {
	t.Parallel()

	for did, id := range map[string]string{
		"did:example:events": "events", "did:example:EVENTS": "events", "did:example:gallery": "gallery",
	} {
		plugin := newPlugin("photos", "Photos", "0.0.1")
		plugin.DID = did

		checkRejected(t, plugin, `the did "`+did+`" is the one of the plugin "`+id+`"`)
	}
}

func TestAListedPluginGetsADIDOnce(t *testing.T) {
	t.Parallel()

	listedPlugin := newPlugin("photos", "Photos", "0.0.1")
	plugin := listedPlugin
	plugin.DID = "did:example:photos"

	if err := newRules().CheckPlugin(plugin, []catalog.Plugin{listedPlugin}); err != nil {
		t.Errorf("CheckPlugin() = %v for the first did of a listed plugin, want nil", err)
	}

	listedPlugin.DID = "did:example:photos"
	for _, did := range []string{"", "did:example:pictures"} {
		plugin.DID = did

		err := newRules().CheckPlugin(plugin, []catalog.Plugin{listedPlugin})

		checkErrorNames(t, err, `the did is "`+did+`", and has to stay "did:example:photos"`)
	}
}

func TestAWrongAuthorContactLicenseOrSourceIsRejected(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		change func(plugin *catalog.Plugin)
		want   string
	}{
		{"no author", func(plugin *catalog.Plugin) { plugin.Authors = nil }, "there is no author"},
		{"an author without a name", func(plugin *catalog.Plugin) { plugin.Authors[0].Name = "" },
			`the author 1: the name ""`},
		{"a long author", func(plugin *catalog.Plugin) { plugin.Authors[0].Name = strings.Repeat("M", 31) }, "at most 30"},
		{"an author without https", func(plugin *catalog.Plugin) { plugin.Authors[0].URL = "http://example.com" },
			"the author 1: the url has to be an https address"},
		{"no security contact", func(plugin *catalog.Plugin) { plugin.SecurityContacts = nil },
			"there is no security contact"},
		{"a security contact without an address", func(plugin *catalog.Plugin) { plugin.SecurityContacts[0].URL = "" },
			"the security contact 1: the url has to be an https address"},
		{"a mail address as the security contact", func(plugin *catalog.Plugin) {
			plugin.SecurityContacts[0].URL = "mailto:security@example.com"
		}, "the security contact 1: the url has to be an https address"},
		{"no license", func(plugin *catalog.Plugin) { plugin.License = "" }, `the license ""`},
		{"another license", func(plugin *catalog.Plugin) { plugin.License = "GPL-2.0-only" }, "of: Apache-2.0, MIT"},
		{"a license in lower case", func(plugin *catalog.Plugin) { plugin.License = "mit" }, `the license "mit"`},
		{"two licenses", func(plugin *catalog.Plugin) { plugin.License = "MIT OR Apache-2.0" }, `"MIT OR Apache-2.0"`},
		{"no source", func(plugin *catalog.Plugin) { plugin.SourceURL = "" }, "source_url"},
		{"a source without https", func(plugin *catalog.Plugin) { plugin.SourceURL = "http://example.com" }, "source_url"},
		{"a source without a host", func(plugin *catalog.Plugin) { plugin.SourceURL = "https://:443/a" }, "source_url"},
		{"a source that is no address", func(plugin *catalog.Plugin) { plugin.SourceURL = "https://a b" }, "source_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			plugin := newPlugin("photos", "Photos", "0.0.1")
			tc.change(&plugin)

			checkRejected(t, plugin, tc.want)
		})
	}
}

func TestTheErrorCountsTheAuthorsAndTheSecurityContacts(t *testing.T) {
	t.Parallel()

	plugin := newPlugin("photos", "Photos", "0.0.1")
	plugin.Authors = append(plugin.Authors, catalog.Author{Name: "!", URL: "example.com"})
	plugin.SecurityContacts = append(plugin.SecurityContacts, catalog.SecurityContact{URL: "example.com"})

	checkRejected(t, plugin, "cannot be listed:\nthe author 2: the name \"!\" has no letter and no digit\n"+
		"the author 2: the url has to be an https address without a user name and a password\n"+
		"the security contact 2: the url has to be an https address without a user name and a password")
}

func TestVersionsInOrderAreAccepted(t *testing.T) {
	t.Parallel()

	for name, versions := range map[string][]string{
		"a fix for an older version": {"2.0.0", "1.4.3", "1.4.2"},
		"numbers of any length":      {"0.100000000000000000000.0", "0.10.0", "0.9.10", "0.9.9"},
	} {
		if err := newRules().CheckPlugin(newPlugin("photos", "Photos", versions...), nil); err != nil {
			t.Errorf("CheckPlugin() = %v for %s, want nil", err, name)
		}
	}
}

func TestWrongVersionsAreRejected(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		versions []string
		want     []string
	}{
		{"no version", nil, []string{"there is no version"}},
		{"two numbers", []string{"1.4"}, []string{`the version "1.4"`, "three numbers"}},
		{"a zero in front", []string{"1.04.0"}, []string{`the version "1.04.0"`, "three numbers"}},
		{"a line break", []string{"1.4.0\n"}, []string{`the version "1.4.0\n"`, "three numbers"}},
		{"a pre-release", []string{"1.4.0-rc.1"}, []string{`the version "1.4.0-rc.1"`, "three numbers"}},
		{"one there twice", []string{"0.0.2", "0.0.2"}, []string{"0.0.2 comes after 0.0.2"}},
		{"an older one first", []string{"0.9.0", "0.10.0"}, []string{"0.10.0 comes after 0.9.0"}},
		{"an older one before a wrong one", []string{"0.0.1", "v1", "0.0.2"}, []string{`"v1"`, "0.0.2 comes after 0.0.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkRejected(t, newPlugin("photos", "Photos", tc.versions...), tc.want...)
		})
	}
}

func TestEveryBrokenRuleIsNamedAtOnce(t *testing.T) {
	t.Parallel()

	checkRejected(t, catalog.Plugin{ID: "Photos_1", DID: "photos"}, `"Photos_1"`, `the did "photos"`, "the name",
		"the description", "no author", "no security contact", "the license", "source_url", "no version")
}

func TestNoNewPluginPassesEmptyRules(t *testing.T) {
	t.Parallel()

	err := catalog.Rules{}.CheckPlugin(newPlugin("photos", "Photos", "0.0.1"), nil)

	checkErrorNames(t, err, "the id", "the name", "the description", "the author 1: the name", "the license")
}

func TestWhatTheListHasIsNotCheckedAgain(t *testing.T) {
	t.Parallel()

	stricterRules := catalog.Rules{ReservedIDs: []string{"photos"}, ReservedNames: []string{"Photos"}}
	for _, listedPlugin := range []catalog.Plugin{newPlugin("photos", "Photos", "0.0.1"), {ID: "photos", DID: "photos"}} {
		plugin := listedPlugin
		plugin.Versions = []catalog.PluginVersion{{Version: "0.0.2"}, {Version: "0.0.1"}}

		if err := stricterRules.CheckPlugin(plugin, []catalog.Plugin{listedPlugin}); err != nil {
			t.Errorf("CheckPlugin() = %v for a new version of %+v under stricter rules, want nil", err, listedPlugin)
		}
	}
}

func TestWhatChangesInAListedPluginIsChecked(t *testing.T) {
	t.Parallel()

	for want, change := range map[string]func(plugin *catalog.Plugin){
		"the did":                func(plugin *catalog.Plugin) { plugin.DID = "photos" },
		"the name":               func(plugin *catalog.Plugin) { plugin.Name = "Events" },
		"the description":        func(plugin *catalog.Plugin) { plugin.Description = "" },
		"no author":              func(plugin *catalog.Plugin) { plugin.Authors = nil },
		"the author 1: the name": func(plugin *catalog.Plugin) { plugin.Authors = []catalog.Author{{}} },
		"the author 1: the url": func(plugin *catalog.Plugin) {
			plugin.Authors = []catalog.Author{{Name: "Maria Perez", URL: "example.com"}}
		},
		"no security contact": func(plugin *catalog.Plugin) { plugin.SecurityContacts = nil },
		"the security contact 1: the url": func(plugin *catalog.Plugin) {
			plugin.SecurityContacts = []catalog.SecurityContact{{}}
		},
		"the license": func(plugin *catalog.Plugin) { plugin.License = "" },
		"source_url":  func(plugin *catalog.Plugin) { plugin.SourceURL = "" },
		"no version":  func(plugin *catalog.Plugin) { plugin.Versions = nil },
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			listedPlugin := newPlugin("photos", "Photos", "0.0.1")
			plugin := listedPlugin
			change(&plugin)

			checkErrorNames(t, newRules().CheckPlugin(plugin, append(newList().Plugins, listedPlugin)), want)
		})
	}
}

func TestTheNameAndTheAddressOfAnAuthorAreCheckedApart(t *testing.T) {
	t.Parallel()

	listedAuthor := catalog.Author{Name: strings.Repeat("M", 31), URL: "http://example.com"}
	listedPlugin := newPlugin("photos", "Photos", "0.0.1")
	listedPlugin.Authors = []catalog.Author{listedAuthor}
	for name, authors := range map[string][]catalog.Author{
		"another address": {{Name: listedAuthor.Name, URL: "https://example.com/maria"}},
		"no address":      {{Name: listedAuthor.Name}},
		"another name":    {{Name: "Maria Perez", URL: listedAuthor.URL}},
		"one more author": {{Name: "Ana Lopez"}, listedAuthor},
	} {
		plugin := listedPlugin
		plugin.Authors = authors

		if err := newRules().CheckPlugin(plugin, []catalog.Plugin{listedPlugin}); err != nil {
			t.Errorf("CheckPlugin() = %v for %s, want nil", err, name)
		}
	}
}

func TestAListedSecurityContactIsNotCheckedAgain(t *testing.T) {
	t.Parallel()

	listedContact := catalog.SecurityContact{URL: "http://example.com"}
	listedPlugin := newPlugin("photos", "Photos", "0.0.1")
	listedPlugin.SecurityContacts = []catalog.SecurityContact{listedContact}
	plugin := listedPlugin
	plugin.SecurityContacts = []catalog.SecurityContact{{URL: "https://example.com/maria/security"}, listedContact}

	if err := newRules().CheckPlugin(plugin, []catalog.Plugin{listedPlugin}); err != nil {
		t.Errorf("CheckPlugin() = %v for one more security contact, want nil", err)
	}
}

func TestAPluginCanWriteItsOwnNameInAnotherWay(t *testing.T) {
	t.Parallel()

	listedPlugins := []catalog.Plugin{newPlugin("photos", "Photos", "0.0.1")}

	if err := newRules().CheckPlugin(newPlugin("photos", "PHOTOS", "0.0.1"), listedPlugins); err != nil {
		t.Errorf("CheckPlugin() = %v for the name of the plugin in capitals, want nil", err)
	}
}

func TestTheIDOfAClosedPluginStaysTaken(t *testing.T) {
	t.Parallel()

	closedPlugin := newPlugin("photos", "Photos", "0.0.1")
	closedPlugin.ClosedReason = "it lets strangers read drafts"

	err := newRules().CheckPlugin(newPlugin("photos", "Photos", "0.0.2"), []catalog.Plugin{closedPlugin})

	checkErrorNames(t, err, `the id "photos"`, "taken", "it lets strangers read drafts")
}

func TestAnErrorHidesThePasswordOfASource(t *testing.T) {
	t.Parallel()

	for _, address := range []string{
		"https://maria:password-of-maria@example.com", "https://maria:password-of-maria@exa mple.com",
	} {
		plugin := newPlugin("photos", "Photos", "0.0.1")
		plugin.SourceURL = address

		err := newRules().CheckPlugin(plugin, nil)

		checkErrorNames(t, err, "source_url", "password")
		if err != nil && strings.Contains(err.Error(), "password-of-maria") {
			t.Errorf("the error is %q, want no password in it", err)
		}
	}
}
