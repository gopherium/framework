// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// checksumPattern matches a SHA-256 in hex.
var checksumPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// blankSigns are the characters that Unicode counts as printable and draws as nothing, such as the empty Braille cell.
const blankSigns = "\u2800\U00013441\U00013442\U00016fe4\U0001d159"

// field is one text of a list with the name it has there.
type field struct {
	name, text string
}

// checkLength returns an error when the text has more than maxLength characters.
func (f field) checkLength(maxLength int) error {
	if length := utf8.RuneCountInString(f.text); length > maxLength {
		return fmt.Errorf("the %s has %d characters, and can have at most %d", f.name, length, maxLength)
	}
	return nil
}

// checkText returns what is wrong with the text as one that a person reads on one line.
func (f field) checkText(maxLength int) error {
	errs := []error{f.checkLength(maxLength)}
	if lettersAndDigits(f.text) == "" {
		errs = append(errs, fmt.Errorf("the %s %q has no letter and no digit", f.name, f.text))
	}
	if strings.ContainsFunc(f.text, isInvisible) {
		errs = append(errs, fmt.Errorf("the %s %+q has a character nobody can see, such as a line break", f.name, f.text))
	}
	if f.text != strings.Join(strings.Fields(f.text), " ") {
		errs = append(errs, fmt.Errorf("the %s %q has a space at an end, or more than one between two words", f.name, f.text))
	}
	return errors.Join(errs...)
}

// checkNotTaken returns an error when the text reads like one of takenTexts.
func (f field) checkNotTaken(takenTexts []string) error {
	index := slices.IndexFunc(takenTexts, func(takenText string) bool {
		return lettersAndDigits(takenText) == lettersAndDigits(f.text)
	})
	if index < 0 {
		return nil
	}
	return fmt.Errorf("the %s %q is taken: without case, spaces and signs it is the same as %q",
		f.name, f.text, takenTexts[index])
}

// checkURL returns an error, without the text, when it is no https address or has a user name or a password.
func (f field) checkURL() error {
	if address, err := url.Parse(f.text); err == nil && isHTTPSWithoutUser(address) {
		return nil
	}
	return fmt.Errorf("the %s has to be an https address without a user name and a password", f.name)
}

// checkOptionalURL returns what checkURL finds, and accepts an empty text.
func (f field) checkOptionalURL() error {
	if f.text == "" {
		return nil
	}
	return f.checkURL()
}

// checkChecksum returns an error when the text is no SHA-256 in hex.
func (f field) checkChecksum() error {
	if checksumPattern.MatchString(f.text) {
		return nil
	}
	return fmt.Errorf("the %s %q has to be 64 lower case hex characters", f.name, f.text)
}

// isHTTPSWithoutUser reports whether address is an https one with a host, and without a user name and a password.
func isHTTPSWithoutUser(address *url.URL) bool {
	return address.Scheme == "https" && address.Hostname() != "" && address.User == nil
}

// isInvisible reports whether r does not show, although some of these characters count as letters or signs.
func isInvisible(r rune) bool {
	return !unicode.IsPrint(r) || strings.ContainsRune(blankSigns, r) ||
		unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// lettersAndDigits returns the letters and digits of text in lower case.
func lettersAndDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}
