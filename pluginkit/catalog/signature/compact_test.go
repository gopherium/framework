// SPDX-License-Identifier: Apache-2.0

package signature_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/catalog/signature"
)

// rfc6979 is the P-256 key and SHA-256 signature of "sample" that RFC 6979 A.2.5 publishes, s as published.
var rfc6979 = struct {
	d, r, s string
}{
	d: "C9AFA9D845BA75166B5C215767B1D6934E50C3DB36E89B127B8A622B120F6721",
	r: "EFD48B2AACB6A8FD1140DD9CD45E81D69D2C877B56AAF991C34D0EA84EAF3716",
	s: "F7CB1C942D657C41D436C7A1B6E29F65F3E900DBB9AFF4064DC4AB2F843ACDA8",
}

// newECDSAKey returns a new signing key on curve.
func newECDSAKey(t *testing.T, curve elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatalf("making a key on %s: %v", curve.Params().Name, err)
	}
	return key
}

// newKeyOffItsCurve returns a signing key that names the curve P-256, with the numbers of a P-384 key.
func newKeyOffItsCurve(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key := newECDSAKey(t, elliptic.P384())
	key.Curve = elliptic.P256()
	return key
}

// signCompact returns the compact signature of message by key.
func signCompact(t *testing.T, key *ecdsa.PrivateKey, message []byte) string {
	t.Helper()
	compactSignature, err := signature.SignCompact(key, message)
	if err != nil {
		t.Fatalf("SignCompact() error = %v, want nil", err)
	}
	return compactSignature
}

// hexInt returns the number a hexadecimal text names.
func hexInt(t *testing.T, text string) *big.Int {
	t.Helper()
	return new(big.Int).SetBytes(mustHex(t, text))
}

// compactOf returns r and s written as a compact signature in base64url without padding.
func compactOf(r, s *big.Int) string {
	raw := make([]byte, signature.CompactSize)
	r.FillBytes(raw[:signature.CompactSize/2])
	s.FillBytes(raw[signature.CompactSize/2:])
	return base64.RawURLEncoding.EncodeToString(raw)
}

// rfc6979Key returns the public key of the RFC 6979 P-256 vector.
func rfc6979Key(t *testing.T) *ecdsa.PublicKey {
	t.Helper()
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), mustHex(t, rfc6979.d))
	if err != nil {
		t.Fatalf("parsing the vector's private key: %v", err)
	}
	return &key.PublicKey
}

func TestCompactSignaturesVerifyUnderTheKeyThatMadeThem(t *testing.T) {
	t.Parallel()

	key := newECDSAKey(t, elliptic.P256())
	message := []byte(`{"schema":1,"serial":1}`)

	if err := signature.VerifyCompact(&key.PublicKey, message, signCompact(t, key, message)); err != nil {
		t.Errorf("VerifyCompact() = %v on the signature SignCompact made, want nil", err)
	}
}

func TestSignCompactAlwaysWritesTheLowS(t *testing.T) {
	t.Parallel()

	key := newECDSAKey(t, elliptic.P256())
	halfOrder := new(big.Int).Rsh(elliptic.P256().Params().N, 1)
	for i := range 64 {
		raw := mustBase64URL(t, signCompact(t, key, []byte{byte(i)}))
		if s := new(big.Int).SetBytes(raw[signature.CompactSize/2:]); s.Cmp(halfOrder) > 0 {
			t.Fatalf("SignCompact() wrote s = %x, above half the curve order", s)
		}
	}
}

func TestVerifyCompactTakesThePublishedVectorOnlyInItsLowForm(t *testing.T) {
	t.Parallel()

	key, message := rfc6979Key(t), []byte("sample")
	r, highS := hexInt(t, rfc6979.r), hexInt(t, rfc6979.s)
	digest := sha256.Sum256(message)
	if !ecdsa.Verify(key, digest[:], r, highS) {
		t.Fatal("the RFC 6979 vector does not verify as published, so the vector is wrong")
	}
	lowS := new(big.Int).Sub(elliptic.P256().Params().N, highS)

	if err := signature.VerifyCompact(key, message, compactOf(r, lowS)); err != nil {
		t.Errorf("VerifyCompact() = %v on the vector's low form, want nil", err)
	}
	if err := signature.VerifyCompact(key, message, compactOf(r, highS)); err == nil ||
		!strings.Contains(err.Error(), "high s") {
		t.Errorf("VerifyCompact() = %v on the vector as published, want its high s rejected", err)
	}
}

func TestVerifyCompactRejectsAChangedMessage(t *testing.T) {
	t.Parallel()

	key, otherKey := newECDSAKey(t, elliptic.P256()), newECDSAKey(t, elliptic.P256())
	compactSignature := signCompact(t, key, []byte("keys"))

	err := signature.VerifyCompact(&key.PublicKey, []byte("keys!"), compactSignature)
	if !errors.Is(err, signature.ErrMismatch) {
		t.Errorf("VerifyCompact() = %v on a changed message, want ErrMismatch", err)
	}
	err = signature.VerifyCompact(&otherKey.PublicKey, []byte("keys"), compactSignature)
	if !errors.Is(err, signature.ErrMismatch) {
		t.Errorf("VerifyCompact() = %v under another key, want ErrMismatch", err)
	}
}

func TestVerifyCompactRejectsEveryOtherEncoding(t *testing.T) {
	t.Parallel()

	key := newECDSAKey(t, elliptic.P256())
	compactSignature := signCompact(t, key, []byte("keys"))
	raw := mustBase64URL(t, compactSignature)

	for name, text := range map[string]string{
		"standard base64": base64.StdEncoding.EncodeToString(raw),
		"a broken line":   compactSignature[:20] + "\n" + compactSignature[20:],
		"63 bytes":        base64.RawURLEncoding.EncodeToString(raw[:63]),
		"65 bytes":        base64.RawURLEncoding.EncodeToString(append(raw, 0)),
		"not base64":      "!" + compactSignature[1:],
		"a zero s":        compactOf(new(big.Int).SetBytes(raw[:32]), new(big.Int)),
	} {
		if err := signature.VerifyCompact(&key.PublicKey, []byte("keys"), text); err == nil {
			t.Errorf("VerifyCompact() on %s = nil, want it rejected", name)
		}
	}
}

func TestSignCompactRejectsAKeyThatIsNotOnItsCurve(t *testing.T) {
	t.Parallel()

	compactSignature, err := signature.SignCompact(newKeyOffItsCurve(t), []byte("keys"))

	if err == nil || !strings.Contains(err.Error(), "signature: ") {
		t.Errorf("SignCompact() = %q, %v with a key that is not on its curve, want it rejected", compactSignature, err)
	}
}

func TestVerifyCompactRejectsAKeyOnAnotherCurve(t *testing.T) {
	t.Parallel()

	p384Key := newECDSAKey(t, elliptic.P384())
	compactSignature := signCompact(t, newECDSAKey(t, elliptic.P256()), []byte("keys"))

	verifyErr := signature.VerifyCompact(&p384Key.PublicKey, []byte("keys"), compactSignature)
	_, signErr := signature.SignCompact(p384Key, []byte("keys"))

	for name, err := range map[string]error{"VerifyCompact": verifyErr, "SignCompact": signErr} {
		if err == nil || !strings.Contains(err.Error(), "a curve other than P-256") {
			t.Errorf("%s() with a P-384 key = %v, want the curve rejected", name, err)
		}
	}
}
