// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Query is what a person looks for in a list. A plugin has to match both fields, and every plugin matches an empty one.
type Query struct {
	// Search has words that each start a word of the name, the id, the names of the authors or the description.
	Search string
	// Author has words that each start a word of the name of one author.
	Author string
}

// match is a plugin that a query found, with what it is sorted by.
type match struct {
	plugin Plugin
	// rank is lower for a plugin nearer to the search.
	rank      int
	lowerName string
}

// Search returns the open plugins that match query, those without a build too, the nearest first, then by name and id.
func (l *List) Search(query Query) []Plugin {
	words := wordsOf(query.Search)
	phrase, searchWords := strings.Join(words, " "), uniqueWords(words)
	authorWords := uniqueWords(wordsOf(query.Author))
	isWantedAuthor := func(author Author) bool { return hasWords(wordStarts(author.Name), authorWords) }
	var matches []match
	for _, plugin := range l.Plugins {
		hasWantedAuthor := len(authorWords) == 0 || slices.ContainsFunc(plugin.Authors, isWantedAuthor)
		if plugin.ClosedReason != "" || !hasWantedAuthor {
			continue
		}
		if rank := rankOf(plugin, phrase, searchWords); rank >= 0 {
			matches = append(matches, match{plugin: plugin, rank: rank, lowerName: strings.ToLower(plugin.Name)})
		}
	}
	slices.SortFunc(matches, func(a, b match) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.lowerName, b.lowerName),
			cmp.Compare(a.plugin.ID, b.plugin.ID))
	})
	plugins := make([]Plugin, len(matches))
	for i := range matches {
		plugins[i] = matches[i].plugin
	}
	return plugins
}

// rankOf returns how near plugin is to phrase, which has words, from 0 for the nearest, or -1 when it lacks a word.
func rankOf(plugin Plugin, phrase string, words []string) int {
	if strings.ReplaceAll(plugin.ID, "-", " ") == phrase {
		return 0
	}
	if strings.HasPrefix(strings.Join(wordsOf(plugin.Name), " "), phrase) {
		return 1
	}
	var authorNames []string
	for _, author := range plugin.Authors {
		authorNames = append(authorNames, author.Name)
	}
	starts := wordStarts(plugin.Name)
	for i, text := range []string{plugin.ID, strings.Join(authorNames, " "), plugin.Description} {
		starts = append(starts, wordStarts(text)...)
		if hasWords(starts, words) {
			return i + 2
		}
	}
	return -1
}

// hasWords reports whether each of words is the beginning of one of starts.
func hasWords(starts, words []string) bool {
	return !slices.ContainsFunc(words, func(word string) bool {
		return !slices.ContainsFunc(starts, func(start string) bool { return strings.HasPrefix(start, word) })
	})
}

// wordStarts returns the words of text in lower case, and the ends that start at a capital, as commerce in WooCommerce.
func wordStarts(text string) []string {
	var starts []string
	for word := range strings.FieldsFuncSeq(text, isSeparator) {
		starts = append(starts, strings.ToLower(word))
		var previous rune
		for i, r := range word {
			isCapitalInside := i > 0 && unicode.IsUpper(r)
			if isCapitalInside && (capital{previous, word[i+utf8.RuneLen(r):]}).isWordStart() {
				starts = append(starts, strings.ToLower(word[i:]))
			}
			previous = r
		}
	}
	return starts
}

// capital is a capital inside a word, with the character before it and the text after it.
type capital struct {
	previous rune
	nextText string
}

// isWordStart reports whether a word starts at the capital, as at the S in HTTPServer but not at the D in IDs.
func (c capital) isWordStart() bool {
	next, size := utf8.DecodeRuneInString(c.nextText)
	afterNext, _ := utf8.DecodeRuneInString(c.nextText[size:])
	return !unicode.IsUpper(c.previous) || unicode.IsLower(next) && unicode.IsLower(afterNext)
}

// wordsOf returns the words of text in lower case.
func wordsOf(text string) []string { return strings.FieldsFunc(strings.ToLower(text), isSeparator) }

// isSeparator reports whether r is between two words, as everything but a letter and a digit is.
func isSeparator(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// uniqueWords returns each of words once.
func uniqueWords(words []string) []string { return slices.Compact(slices.Sorted(slices.Values(words))) }
