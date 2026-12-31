// Tests of the dual signature: both halves are needed, and both must fit the payload and the purpose.

package jose

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
)

// dualSigner signs with an Ed25519 and an ML-DSA-65 key made for the test.
type dualSigner struct {
	classical   ed25519.PrivateKey
	postQuantum *LocalSigner
	purpose     string
}

func newDualSigner(t *testing.T, purpose string) *dualSigner {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &dualSigner{private, newSigner(t, purpose+"/pq@1"), purpose}
}

func (d *dualSigner) SigningKeys(ctx context.Context) (KeyInfo, KeyInfo, error) {
	postQuantum, err := d.postQuantum.SigningKey(ctx)
	return KeyInfo{KeyID: d.purpose + "/classical@1", Algorithm: EdDSA}, postQuantum, err
}

func (d *dualSigner) SignBoth(ctx context.Context, request DualRequest) ([]byte, []byte, error) {
	second, err := d.postQuantum.Sign(ctx, request.PostQuantum, request.PostQuantumInput)
	return ed25519.Sign(d.classical, request.ClassicalInput), second, err
}

func (d *dualSigner) keys(t *testing.T) KeySet {
	t.Helper()
	classical, err := NewPublicKey(d.purpose+"/classical@1", d.classical.Public())
	if err != nil {
		t.Fatal(err)
	}
	set, err := NewKeySet(classical, d.postQuantum.Public())
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestSignatureSetRoundTrip(t *testing.T) {
	signer := newDualSigner(t, "k11.receipt")
	lookup := KeysOf(signer.keys(t), "k11.receipt")
	set, err := SignSet(context.Background(), signer, []byte("receipt"))
	if err != nil {
		t.Fatal(err)
	}
	if payload, err := set.Verify(nil, lookup); err != nil || string(payload) != "receipt" {
		t.Errorf("attached: %q, %v", payload, err)
	}
	header, err := set.Detach().HeaderForm()
	if err != nil {
		t.Fatal(err)
	}
	detached, err := ParseSignatureSetHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := detached.Verify([]byte("receipt"), lookup); err != nil {
		t.Errorf("detached: %v", err)
	}
	if _, err := detached.Verify([]byte("another receipt"), lookup); !errors.Is(err, ErrSignature) {
		t.Errorf("detached over another payload: %v", err)
	}
	if _, err := detached.Verify(nil, lookup); !errors.Is(err, ErrMalformed) {
		t.Errorf("detached without a payload: %v", err)
	}
}

func TestSignatureSetNeedsBothHalves(t *testing.T) {
	signer := newDualSigner(t, "k13.checkpoint")
	lookup := KeysOf(signer.keys(t), "k13.checkpoint")
	set, err := SignSet(context.Background(), signer, []byte("tree"))
	if err != nil {
		t.Fatal(err)
	}
	classical, postQuantum := set.Signatures[0], set.Signatures[1]
	broken := postQuantum
	broken.Signature = classical.Signature

	for name, attempt := range map[string]struct {
		signatures []SetSignature
		want       error
	}{
		"classical only":             {[]SetSignature{classical}, ErrRefused},
		"post-quantum only":          {[]SetSignature{postQuantum}, ErrRefused},
		"classical twice":            {[]SetSignature{classical, classical}, ErrRefused},
		"post-quantum twice":         {[]SetSignature{postQuantum, postQuantum}, ErrRefused},
		"post-quantum half is false": {[]SetSignature{classical, broken}, ErrSignature},
		"three signatures":           {[]SetSignature{classical, postQuantum, classical}, ErrRefused},
	} {
		candidate := SignatureSet{Payload: set.Payload, Signatures: attempt.signatures}
		if _, err := candidate.Verify(nil, lookup); !errors.Is(err, attempt.want) {
			t.Errorf("%s: got %v, want %v", name, err, attempt.want)
		}
	}
	if _, err := set.Verify([]byte("other tree"), lookup); !errors.Is(err, ErrRefused) {
		t.Error("an attached payload that is not the expected one is accepted")
	}
}

// A key of another purpose is no reason to look for newer keys, not even for a verifier that has none. The answer
// is the same in rust-jose-pq (a_set_by_a_key_of_another_purpose_is_refused).
func TestASetByAKeyOfAnotherPurposeIsRefused(t *testing.T) {
	signer := newDualSigner(t, "k13.checkpoint")
	set, err := SignSet(t.Context(), signer, []byte("tree"))
	if err != nil {
		t.Fatal(err)
	}
	for name, keys := range map[string]KeySet{"its key": signer.keys(t), "no key": {}} {
		_, err := set.Verify(nil, KeysOf(keys, "k14.release"))
		if !errors.Is(err, ErrRefused) || !errors.Is(err, ErrKey) || errors.Is(err, ErrUnknownKey) {
			t.Errorf("a verifier for another purpose with %s: %v", name, err)
		}
	}
	if _, err := set.Verify(nil, KeysOf(KeySet{}, "k13.checkpoint")); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("a verifier for this purpose without keys: %v", err)
	}
}

func TestParseSignatureSetIsStrict(t *testing.T) {
	for _, text := range []string{`{"signatures":[],"extra":1}`, `[]`, `{`, ``} {
		if _, err := ParseSignatureSet([]byte(text)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
