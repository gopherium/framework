// SPDX-License-Identifier: Apache-2.0

package signature

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// multibasePrefix marks a Multikey's text as base58btc.
const multibasePrefix = "z"

// maxMultikeySize is the most characters a Multikey can have, more than any key read here needs.
const maxMultikeySize = 128

// codecSize is the length of the multicodec prefix of every key a Multikey here holds.
const codecSize = 2

// p256CoordinateSize is the length of one coordinate of a P-256 point.
const p256CoordinateSize = 32

// publicKeyBlock is the PEM type of a SubjectPublicKeyInfo public key.
const publicKeyBlock = "PUBLIC KEY"

// ed25519Codec is the multicodec prefix of an Ed25519 public key.
var ed25519Codec = []byte{0xed, 0x01}

// p256Codec is the multicodec prefix of a compressed P-256 public key.
var p256Codec = []byte{0x80, 0x24}

// Multikey returns a public key as a FAIR Multikey: z6Mk for Ed25519, zDn for P-256.
func Multikey(key crypto.PublicKey) (string, error) {
	payload, err := multikeyPayload(key)
	if err != nil {
		return "", err
	}
	return multibasePrefix + encodeBase58(payload), nil
}

// ParseMultikey returns the public key a Multikey holds, rejecting every curve but Ed25519 and P-256.
func ParseMultikey(text string) (crypto.PublicKey, error) {
	payload, err := decodeMultikey(text)
	if err != nil {
		return nil, err
	}
	codec, key := payload[:codecSize], payload[codecSize:]
	switch {
	case bytes.Equal(codec, ed25519Codec):
		return parseEd25519(key)
	case bytes.Equal(codec, p256Codec):
		return parseP256(key)
	default:
		return nil, fmt.Errorf("signature: rejected a Multikey of codec %x: only Ed25519 (ed01) and P-256 (8024) are read",
			codec)
	}
}

// ReadPublicKey reads a public key from a PEM file or a Multikey text.
func ReadPublicKey(r io.Reader) (crypto.PublicKey, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("signature: reading the public key: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return ParseMultikey(string(bytes.TrimSpace(raw)))
	}
	return parsePublicPEM(block)
}

// parsePublicPEM returns the Ed25519 or P-256 key a PUBLIC KEY block holds, rejecting every other block and key.
func parsePublicPEM(block *pem.Block) (crypto.PublicKey, error) {
	if block.Type != publicKeyBlock {
		return nil, fmt.Errorf("signature: rejected a PEM block of type %s: a public key file holds %s", block.Type,
			publicKeyBlock)
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("signature: rejected a public key that does not parse: %w", err)
	}
	if _, err := multikeyPayload(key); err != nil {
		return nil, err
	}
	return key, nil
}

// multikeyPayload returns the codec prefix and the key bytes a Multikey carries, rejecting every other key.
func multikeyPayload(key crypto.PublicKey) ([]byte, error) {
	switch key := key.(type) {
	case ed25519.PublicKey:
		if len(key) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("signature: rejected an Ed25519 key of %d bytes, which holds %d", len(key),
				ed25519.PublicKeySize)
		}
		return slices.Concat(ed25519Codec, key), nil
	case *ecdsa.PublicKey:
		if key.Curve != elliptic.P256() {
			return nil, errNotP256
		}
		compressedPoint, err := compressP256(key)
		if err != nil {
			return nil, err
		}
		return slices.Concat(p256Codec, compressedPoint), nil
	default:
		return nil, fmt.Errorf("signature: rejected a %T key: a Multikey holds Ed25519 or P-256", key)
	}
}

// decodeMultikey returns the payload of a Multikey's text, rejecting text that is too long or names no codec.
func decodeMultikey(text string) ([]byte, error) {
	if len(text) > maxMultikeySize {
		return nil, fmt.Errorf("signature: rejected a Multikey of %d characters, which has at most %d", len(text),
			maxMultikeySize)
	}
	base58Text, found := strings.CutPrefix(text, multibasePrefix)
	if !found {
		return nil, errors.New("signature: rejected a Multikey that does not start with z, the base58btc prefix")
	}
	if strings.HasPrefix(base58Text, base58Alphabet[:1]) {
		return nil, errors.New("signature: rejected a Multikey that starts with a zero byte, which names no codec")
	}
	payload, err := decodeBase58(base58Text)
	if err != nil {
		return nil, err
	}
	if len(payload) < codecSize {
		return nil, fmt.Errorf("signature: rejected a Multikey of %d bytes, too short to name a codec", len(payload))
	}
	return payload, nil
}

// parseEd25519 returns the Ed25519 key a Multikey's key bytes hold, rejecting a wrong length.
func parseEd25519(key []byte) (crypto.PublicKey, error) {
	if len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("signature: rejected an Ed25519 Multikey of %d bytes, which holds %d", len(key),
			ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(key), nil
}

// compressP256 returns the 33-byte compressed point of a P-256 key, rejecting a point off the curve.
func compressP256(key *ecdsa.PublicKey) ([]byte, error) {
	point, err := key.Bytes()
	if err != nil {
		return nil, fmt.Errorf("signature: rejected a P-256 key: %w", err)
	}
	return append([]byte{2 | point[2*p256CoordinateSize]&1}, point[1:1+p256CoordinateSize]...), nil
}

// parseP256 returns the P-256 key a compressed point names, rejecting a point off the curve.
func parseP256(compressedPoint []byte) (crypto.PublicKey, error) {
	x, y := elliptic.UnmarshalCompressed(elliptic.P256(), compressedPoint)
	if x == nil {
		return nil, errors.New("signature: rejected a P-256 Multikey that holds no compressed point on the curve")
	}
	point := make([]byte, 1+2*p256CoordinateSize)
	point[0] = 4
	x.FillBytes(point[1 : 1+p256CoordinateSize])
	y.FillBytes(point[1+p256CoordinateSize:])
	key, _ := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	return key, nil
}
