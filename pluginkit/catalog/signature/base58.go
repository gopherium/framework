// SPDX-License-Identifier: Apache-2.0

package signature

import (
	"fmt"
	"slices"
	"strings"
)

// base58Alphabet lists the base58btc digits in order of value.
const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// base58Radix is the number of base58btc digits.
const base58Radix = len(base58Alphabet)

// decodeBase58 reads base58btc text, rejecting a character outside the alphabet.
func decodeBase58(text string) ([]byte, error) {
	var payload []byte
	for i := range len(text) {
		digit := strings.IndexByte(base58Alphabet, text[i])
		if digit < 0 {
			return nil, fmt.Errorf("signature: rejected a Multikey holding %q, which base58btc does not use", text[i])
		}
		payload = appendDigit(payload, digit, base58Radix, 1<<8)
	}
	slices.Reverse(payload)
	return payload, nil
}

// encodeBase58 writes a payload that starts with a non-zero codec byte in base58btc.
func encodeBase58(payload []byte) string {
	var digits []byte
	for _, b := range payload {
		digits = appendDigit(digits, int(b), 1<<8, base58Radix)
	}
	slices.Reverse(digits)
	for i, digit := range digits {
		digits[i] = base58Alphabet[digit]
	}
	return string(digits)
}

// appendDigit returns number times inputRadix plus digit, where number has its lowest digit first in outputRadix.
func appendDigit(number []byte, digit, inputRadix, outputRadix int) []byte {
	carry := digit
	for i := range number {
		carry += int(number[i]) * inputRadix
		number[i] = byte(carry % outputRadix)
		carry /= outputRadix
	}
	for carry > 0 {
		number = append(number, byte(carry%outputRadix))
		carry /= outputRadix
	}
	return number
}
