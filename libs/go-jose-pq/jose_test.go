// Tests of compact JWS and keys: the example of RFC 9964, and everything a verifier must refuse.

package jose

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"strings"
	"testing"
)

// rfcExample is the example of RFC 9964, appendix A.1.
type rfcExample struct {
	JWK PublicKey `json:"jwk"`
	JWS string    `json:"jws"`
}

func loadExample(t *testing.T) rfcExample {
	t.Helper()
	data, err := os.ReadFile("testdata/rfc9964-ml-dsa-65.json")
	if err != nil {
		t.Fatal(err)
	}
	var example rfcExample
	if err := json.Unmarshal(data, &example); err != nil {
		t.Fatal(err)
	}
	return example
}

func newSigner(t *testing.T, keyID string) *LocalSigner {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := NewLocalSigner(keyID, private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func expect(t *testing.T, keyType string, signers ...*LocalSigner) Expectation {
	t.Helper()
	keys := make([]PublicKey, 0, len(signers))
	for _, signer := range signers {
		keys = append(keys, signer.Public())
	}
	set, err := NewKeySet(keys...)
	if err != nil {
		t.Fatal(err)
	}
	return Expectation{Type: keyType, Algorithms: []Algorithm{MLDSA65}, Key: KeysOf(set, "")}
}

func TestExampleOfTheStandardVerifies(t *testing.T) {
	example := loadExample(t)
	if got := example.JWK.Thumbprint(); got != example.JWK.KeyID {
		t.Errorf("thumbprint %s, the RFC says %s", got, example.JWK.KeyID)
	}
	set, err := NewKeySet(example.JWK)
	if err != nil {
		t.Fatal(err)
	}
	message, err := VerifyCompact(example.JWS,
		Expectation{Algorithms: []Algorithm{MLDSA65}, Key: KeysOf(set, "")})
	if err != nil {
		t.Fatalf("the example of RFC 9964 does not verify: %v", err)
	}
	if !strings.Contains(string(message.Payload), "dangerous business, Frodo") {
		t.Errorf("payload %q", message.Payload)
	}
	fromSeed, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), make([]byte, mldsa.PrivateKeySize))
	if err != nil {
		t.Fatal(err)
	}
	derived, err := NewPublicKey("", fromSeed.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if derived.KeyID != example.JWK.KeyID {
		t.Error("the key derived from the RFC's seed is another key")
	}
}

func TestCompactRoundTrip(t *testing.T) {
	signer := newSigner(t, "k02.access-token/main@1")
	token, err := SignCompact(context.Background(), signer, Header{Type: "at+jwt"}, []byte(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	message, err := VerifyCompact(token, expect(t, "at+jwt", signer))
	if err != nil {
		t.Fatal(err)
	}
	if string(message.Payload) != `{"a":1}` || message.Header.KeyID != "k02.access-token/main@1" {
		t.Errorf("message is %+v", message)
	}
}

func TestVerifierRefusesWhatItDidNotExpect(t *testing.T) {
	signer, stranger := newSigner(t, "a/b@1"), newSigner(t, "a/b@1")
	token, err := SignCompact(context.Background(), signer, Header{Type: "at+jwt"}, []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	header, rest, _ := strings.Cut(token, ".")
	swapped := encoding.EncodeToString([]byte(`{"alg":"none","typ":"at+jwt","kid":"a/b@1"}`)) + "." + rest
	critical := encoding.EncodeToString(
		[]byte(`{"alg":"ML-DSA-65","typ":"at+jwt","kid":"a/b@1","crit":["exp"]}`)) + "." + rest
	doubled := encoding.EncodeToString(
		[]byte(`{"alg":"ML-DSA-65","alg":"ES256","typ":"at+jwt","kid":"a/b@1"}`)) + "." + rest
	changed := header + ".cGF5bG9hRA." + strings.SplitN(token, ".", 3)[2]
	good := expect(t, "at+jwt", signer)
	classical := good
	classical.Algorithms = []Algorithm{ES256}
	purpose := good
	purpose.Key = KeysOf(KeySet{keys: map[string]PublicKey{"a/b@1": signer.Public()}}, "k19.action-token")

	for name, attempt := range map[string]struct {
		token    string
		expected Expectation
		want     error
	}{
		"another key with the same name": {token, expect(t, "at+jwt", stranger), ErrSignature},
		"another type":                   {token, expect(t, "dpop+jwt", signer), ErrRefused},
		"algorithm not allowed":          {token, classical, ErrRefused},
		"key of another purpose":         {token, purpose, ErrRefused},
		"algorithm none":                 {swapped, good, ErrRefused},
		"critical extension":             {critical, good, ErrRefused},
		"header with a double member":    {doubled, good, ErrMalformed},
		"changed payload":                {changed, good, ErrSignature},
		"missing part":                   {header + "." + "x", good, ErrMalformed},
		"padding":                        {token + "=", good, ErrMalformed},
		"too long":                       {strings.Repeat("a", maxToken+1), good, ErrMalformed},
	} {
		if _, err := VerifyCompact(attempt.token, attempt.expected); !errors.Is(err, attempt.want) {
			t.Errorf("%s: got %v, want %v", name, err, attempt.want)
		}
	}
}

func TestExternalMuGivesAnOrdinarySignature(t *testing.T) {
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	public, err := NewPublicKey("", private.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	message := []byte("the key service never sees this text")
	mu, err := ExternalMu(public, message)
	if err != nil {
		t.Fatal(err)
	}
	signature, err := private.Sign(nil, mu, crypto.MLDSAMu)
	if err != nil {
		t.Fatal(err)
	}
	if err := public.Verify(message, signature); err != nil {
		t.Errorf("a signature over μ does not verify over the message: %v", err)
	}
	if err := public.Verify([]byte("another text"), signature); !errors.Is(err, ErrSignature) {
		t.Errorf("verifies another text: %v", err)
	}
}

func TestKeyRefusesPrivateAndUnfittingParts(t *testing.T) {
	example := loadExample(t)
	valid, err := json.Marshal(example.JWK)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimSuffix(string(valid), "}")
	for name, text := range map[string]string{
		"private seed":          body + `,"priv":"AAAA"}`,
		"private scalar":        body + `,"d":"AAAA"}`,
		"other use":             strings.Replace(string(valid), `"sig"`, `"enc"`, 1),
		"other algorithm":       strings.Replace(string(valid), "ML-DSA-65", "ML-DSA-87", 1),
		"symmetric key":         `{"kty":"oct","k":"AAAA"}`,
		"point not on a curve":  `{"kty":"EC","crv":"P-256","x":"` + zeros + `","y":"` + zeros + `"}`,
		"short Ed25519 key":     `{"kty":"OKP","crv":"Ed25519","x":"AAAA"}`,
		"unknown elliptic type": `{"kty":"EC","crv":"secp256k1","x":"AAAA","y":"AAAA"}`,
	} {
		var key PublicKey
		if err := json.Unmarshal([]byte(text), &key); !errors.Is(err, ErrKey) {
			t.Errorf("%s: got %v, want ErrKey", name, err)
		}
	}
}

// zeros is 32 zero bytes in base64url.
const zeros = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestKeySetKeepsOldVersionsForVerification(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	classical, err := NewPublicKey("k11.receipt/classical@1", private.Public())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(struct {
		Keys []PublicKey `json:"keys"`
	}{[]PublicKey{classical, newSigner(t, "k11.receipt/main@2").Public()}})
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(data), `"kid":"k11.receipt/main@2"`,
		`"x-mycelvion-state":"verify_only","kid":"k11.receipt/main@2"`, 1)
	set, err := ParseKeySet([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	if _, found := set.Find("k11.receipt/main@2"); !found || set.Len() != 2 {
		t.Error("an old version is missing from the set")
	}
	if _, found := set.Active(MLDSA65); found {
		t.Error("an old version is offered for signing")
	}
	if key, found := set.Active(ES256); !found || key.KeyID != "k11.receipt/classical@1" {
		t.Error("the active classical key is not found")
	}
	if _, err := NewKeySet(classical, classical); !errors.Is(err, ErrKey) {
		t.Error("two keys with one identifier are accepted")
	}
}

func TestAKeySetIsPublishedAsItWasRead(t *testing.T) {
	retired := newSigner(t, "k02.access-token/main@1").Public()
	retired.Active = false
	current := newSigner(t, "k02.access-token/main@2").Public()
	set, err := NewKeySet(current, retired)
	if err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ParseKeySet(written)
	if err != nil {
		t.Fatal(err)
	}
	if key, found := read.Active(MLDSA65); !found || key.KeyID != current.KeyID || read.Len() != 2 {
		t.Errorf("active is %s among %d keys", key.KeyID, read.Len())
	}
	if again, err := json.Marshal(read); err != nil || string(again) != string(written) {
		t.Errorf("another text for the same keys, %v", err)
	}
	if all := read.All(); len(all) != 2 || all[0].KeyID != retired.KeyID || all[1].KeyID != current.KeyID {
		t.Errorf("listed: %v", all)
	}
}

func FuzzVerifyCompact(f *testing.F) {
	f.Add("a.b.c")
	f.Add("eyJhbGciOiJNTC1EU0EtNjUifQ..")
	f.Fuzz(func(t *testing.T, token string) {
		refuse := func(Header) (PublicKey, error) { return PublicKey{}, ErrKey }
		if _, err := VerifyCompact(token, Expectation{Algorithms: []Algorithm{MLDSA65}, Key: refuse}); err == nil {
			t.Errorf("a token without a known key is accepted: %q", token)
		}
	})
}
