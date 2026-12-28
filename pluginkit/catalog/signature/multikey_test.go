// SPDX-License-Identifier: Apache-2.0

package signature_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/gopherium/framework/pluginkit/catalog/signature"
)

func TestMultikeyMatchesTheLiveAndSeedKeys(t *testing.T) {
	t.Parallel()

	vectors := loadVectors(t)
	cases := []publishedMultikey{{Name: "the seed", PublicKey: vectors.Seed.PublicKey, Multikey: vectors.Seed.Multikey}}
	cases = append(cases, vectors.PublishedMultikeys...)
	if len(cases) != 2 {
		t.Fatalf("the test data holds %d published Multikeys, want 1", len(cases)-1)
	}
	for _, tc := range cases {
		got, err := signature.Multikey(ed25519.PublicKey(mustHex(t, tc.PublicKey)))

		if err != nil || got != tc.Multikey {
			t.Errorf("Multikey(%s) = %q, %v, want %q", tc.Name, got, err, tc.Multikey)
		}
	}
}

func TestParseMultikeyReadsP256BackToTheSameText(t *testing.T) {
	t.Parallel()

	newKeyMultikey, err := signature.Multikey(&newECDSAKey(t, elliptic.P256()).PublicKey)
	if err != nil {
		t.Fatalf("Multikey of a new P-256 key: %v", err)
	}
	for _, multikey := range []string{loadVectors(t).P256Multikey, newKeyMultikey} {
		key, err := signature.ParseMultikey(multikey)
		if err != nil {
			t.Fatalf("ParseMultikey(%q): %v", multikey, err)
		}
		if _, isP256 := key.(*ecdsa.PublicKey); !isP256 {
			t.Fatalf("ParseMultikey(%q) = %T, want a P-256 key", multikey, key)
		}

		got, err := signature.Multikey(key)

		if err != nil || got != multikey {
			t.Errorf("Multikey(ParseMultikey(%q)) = %q, %v, want the same text", multikey, got, err)
		}
	}
	if !strings.HasPrefix(newKeyMultikey, "zDn") {
		t.Errorf("Multikey of a new P-256 key = %q, want it to start with zDn", newKeyMultikey)
	}
}

func TestParseMultikeyRejectsSecp256k1(t *testing.T) {
	t.Parallel()

	multikey := loadVectors(t).Rejected.Secp256k1Multikey

	key, err := signature.ParseMultikey(multikey)

	if err == nil || !strings.Contains(err.Error(), "e701") {
		t.Errorf("ParseMultikey(%q) = %v, %v, want it rejected by naming the codec e701", multikey, key, err)
	}
}

func TestParseMultikeyReadsTheLiveEd25519Key(t *testing.T) {
	t.Parallel()

	published := loadVectors(t).PublishedMultikeys[0]

	key, err := signature.ParseMultikey(published.Multikey)

	want := ed25519.PublicKey(mustHex(t, published.PublicKey))
	if err != nil || !isSameKey(key, want) {
		t.Errorf("ParseMultikey(%q) = %v, %v, want %x", published.Multikey, key, err, []byte(want))
	}
}

func TestParseMultikeyRejectsTextThatIsNotBase58btc(t *testing.T) {
	t.Parallel()

	liveMultikey := loadVectors(t).PublishedMultikeys[0].Multikey
	cases := map[string]string{
		"no multibase prefix":       liveMultikey[1:],
		"a character outside":       liveMultikey[:20] + "0" + liveMultikey[21:],
		"a leading zero byte":       "z1" + liveMultikey[1:],
		"too short to name a codec": "z2",
		"empty":                     "z",
	}
	for name, text := range cases {
		key, err := signature.ParseMultikey(text)

		if err == nil {
			t.Errorf("ParseMultikey with %s (%q) = %v, want it rejected", name, text, key)
		}
	}
}

func TestParseMultikeyRejectsAKeyOfTheWrongLength(t *testing.T) {
	t.Parallel()

	cases := map[string][]byte{
		"an Ed25519 key of 31 bytes": slices.Concat([]byte{0xed, 0x01}, make([]byte, 31)),
		"a P-256 point of 32 bytes":  slices.Concat([]byte{0x80, 0x24}, mustHex(t, strings.Repeat("02", 32))),
	}
	for name, payload := range cases {
		key, err := signature.ParseMultikey("z" + base58(payload))

		if err == nil || !strings.Contains(err.Error(), "rejected") {
			t.Errorf("ParseMultikey of %s = %v, %v, want it rejected", name, key, err)
		}
	}
}

func TestParseMultikeyRejectsALongTextBeforeItDecodesIt(t *testing.T) {
	t.Parallel()

	for size, want := range map[int]string{128: "codec", 129: "129 characters"} {
		key, err := signature.ParseMultikey("z" + strings.Repeat("2", size-1))

		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseMultikey of %d characters = %v, %v, want an error that names %q", size, key, err, want)
		}
	}
}

func TestMultikeyRejectsKeysItCannotWrite(t *testing.T) {
	t.Parallel()

	cases := map[string]crypto.PublicKey{
		"an Ed25519 key of 31 bytes": ed25519.PublicKey(make([]byte, 31)),
		"a P-384 key":                &newECDSAKey(t, elliptic.P384()).PublicKey,
		"a P-256 key off the curve":  &newKeyOffItsCurve(t).PublicKey,
		"an RSA key":                 &rsa.PublicKey{},
	}
	for name, key := range cases {
		text, err := signature.Multikey(key)

		if err == nil || !strings.Contains(err.Error(), "rejected") {
			t.Errorf("Multikey of %s = %q, %v, want it rejected", name, text, err)
		}
	}
}

func TestReadPublicKeyTakesAPEMOrAMultikey(t *testing.T) {
	t.Parallel()

	published := loadVectors(t).PublishedMultikeys[0]
	liveKey := ed25519.PublicKey(mustHex(t, published.PublicKey))
	p256Key := &newECDSAKey(t, elliptic.P256()).PublicKey
	p256PEM := publicPEM(t, p256Key)
	cases := map[string]struct {
		text string
		want crypto.PublicKey
	}{
		"a Multikey":                      {text: published.Multikey, want: liveKey},
		"a Multikey and a newline":        {text: published.Multikey + "\n", want: liveKey},
		"an Ed25519 PEM":                  {text: publicPEM(t, liveKey), want: liveKey},
		"a P-256 PEM":                     {text: p256PEM, want: p256Key},
		"a PEM after a line of its own":   {text: "release key\n" + publicPEM(t, liveKey), want: liveKey},
		"a P-256 PEM with no final break": {text: strings.TrimSuffix(p256PEM, "\n"), want: p256Key},
	}
	for name, tc := range cases {
		key, err := signature.ReadPublicKey(strings.NewReader(tc.text))

		if err != nil || !isSameKey(key, tc.want) {
			t.Errorf("ReadPublicKey of %s = %v, %v, want %v", name, key, err, tc.want)
		}
	}
}

func TestReadPublicKeyRejectsEverythingElse(t *testing.T) {
	t.Parallel()

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating an RSA key: %v", err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatalf("writing the RSA key: %v", err)
	}
	p256PEM := publicPEM(t, &newECDSAKey(t, elliptic.P256()).PublicKey)
	cases := map[string]string{
		"an RSA public key":             publicPEM(t, &rsaKey.PublicKey),
		"a private key":                 string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})),
		"a public key of another label": strings.ReplaceAll(p256PEM, "PUBLIC KEY", "CERTIFICATE"),
		"a broken public key":           string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("not DER")})),
		"a hexadecimal key":             strings.Repeat("ab", 32),
	}
	for name, text := range cases {
		key, err := signature.ReadPublicKey(strings.NewReader(text))

		if err == nil || !strings.Contains(err.Error(), "rejected") {
			t.Errorf("ReadPublicKey of %s = %v, %v, want it rejected", name, key, err)
		}
	}
}

func TestReadPublicKeyReportsAReaderThatFails(t *testing.T) {
	t.Parallel()

	readErr := errors.New("the disk went away")

	_, err := signature.ReadPublicKey(iotest.ErrReader(readErr))

	if !errors.Is(err, readErr) {
		t.Errorf("ReadPublicKey over a failing reader = %v, want %v", err, readErr)
	}
}

// isSameKey reports whether got is the public key want.
func isSameKey(got, want crypto.PublicKey) bool {
	key, isKey := got.(interface{ Equal(crypto.PublicKey) bool })
	return isKey && key.Equal(want)
}

// publicPEM returns a public key as SubjectPublicKeyInfo PEM, failing the test on a key x509 cannot write.
func publicPEM(t *testing.T, key crypto.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatalf("writing the public key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// base58 returns bytes in base58btc through big integers, a second implementation to test against.
func base58(raw []byte) string {
	const alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	n, base, digit := new(big.Int).SetBytes(raw), big.NewInt(58), new(big.Int)
	var text []byte
	for n.Sign() > 0 {
		n.DivMod(n, base, digit)
		text = append([]byte{alphabet[digit.Int64()]}, text...)
	}
	return string(text)
}
