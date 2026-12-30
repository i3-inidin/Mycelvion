// What an IDM says about itself: its metadata (OpenID Connect Discovery 1.0) and its keys.

package idm

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

const (
	// clientProof is how K02 proves itself at an IDM: with a statement that it signs.
	clientProof = "private_key_jwt"
	// rs256 is the classical algorithm with which most IDMs sign, a registered exception (K02 LLD
	// part 4, "Deviations"). K02 only verifies it, only here, and only with keys of at least minModulus bits.
	rs256      = "RS256"
	minModulus = 2048
)

// provider is the metadata of an IDM with its keys.
type provider struct {
	Issuer        string   `json:"issuer"`
	Authorization string   `json:"authorization_endpoint"`
	Token         string   `json:"token_endpoint"`
	Keys          string   `json:"jwks_uri"`
	Methods       []string `json:"token_endpoint_auth_methods_supported"`
	Algorithms    []string `json:"token_endpoint_auth_signing_alg_values_supported"`
	// NamesItself says that the IDM puts its issuer into every answer (RFC 9207).
	NamesItself bool `json:"authorization_response_iss_parameter_supported"`

	keys map[string]key
}

// key verifies signatures of an IDM with one algorithm.
type key struct {
	algorithm string
	verify    func(message, signature []byte) error
}

// readProvider reads the metadata of the IDM that the configuration names.
func readProvider(text []byte, issuer string) (*provider, error) {
	var read provider
	if err := json.Unmarshal(text, &read); err != nil {
		return nil, err
	}
	if read.Issuer != issuer {
		return nil, fmt.Errorf("they are those of the issuer %.255q and not of %q", read.Issuer, issuer)
	}
	for _, each := range []string{read.Authorization, read.Token, read.Keys} {
		if address, err := url.Parse(each); err != nil || address.Scheme != "https" || address.Host == "" {
			return nil, fmt.Errorf("an endpoint is missing or has no address with https: %.255q", each)
		}
	}
	if len(read.Methods) > 0 && !slices.Contains(read.Methods, clientProof) {
		return nil, fmt.Errorf("the IDM does not know the method %s, with which K02 proves itself", clientProof)
	}
	if len(read.Algorithms) > 0 && !slices.Contains(read.Algorithms, string(jose.ES256)) {
		return nil, fmt.Errorf("the IDM does not verify %s, with which K02 proves itself", jose.ES256)
	}
	return &read, nil
}

// readKeys returns the keys of a JWK set (RFC 7517) that K02 can verify with, by their identifiers.
// An IDM may publish others beside them, for encryption for example; K02 leaves these out.
func readKeys(text []byte) (map[string]key, error) {
	var set struct {
		Keys []jsontext.Value `json:"keys"`
	}
	if err := json.Unmarshal(text, &set); err != nil {
		return nil, err
	}
	usable := map[string]key{}
	for _, each := range set.Keys {
		if id, found := readKey(each); id != "" {
			usable[id] = found
		}
	}
	if len(usable) == 0 {
		return nil, errors.New("there is none that K02 can verify with")
	}
	return usable, nil
}

// readKey returns a key and its identifier, which is empty when K02 cannot verify with the key.
func readKey(text jsontext.Value) (string, key) {
	var form struct {
		ID        string `json:"kid"`
		Type      string `json:"kty"`
		Use       string `json:"use"`
		Algorithm string `json:"alg"`
		Modulus   string `json:"n"`
		Exponent  string `json:"e"`
	}
	if json.Unmarshal(text, &form) != nil || (form.Use != "" && form.Use != "sig") {
		return "", key{}
	}
	if form.Type != "RSA" {
		var other jose.PublicKey
		if json.Unmarshal(text, &other) != nil {
			return "", key{}
		}
		return form.ID, key{string(other.Algorithm), other.Verify}
	}
	public := rsaKey(form.Modulus, form.Exponent)
	if public == nil || (form.Algorithm != "" && form.Algorithm != rs256) {
		return "", key{}
	}
	return form.ID, key{rs256, func(message, signature []byte) error {
		digest := sha256.Sum256(message)
		return rsa.VerifyPKCS1v15(public, crypto.SHA256, digest[:], signature)
	}}
}

// rsaKey returns the RSA key with a modulus and an exponent (RFC 7518, 6.3.1), or nil when they make
// none that is strong enough.
func rsaKey(modulus, exponent string) *rsa.PublicKey {
	n, errModulus := base64.RawURLEncoding.DecodeString(modulus)
	e, errExponent := base64.RawURLEncoding.DecodeString(exponent)
	if errModulus != nil || errExponent != nil || len(e) == 0 || len(e) > 4 {
		return nil
	}
	public := &rsa.PublicKey{N: new(big.Int).SetBytes(n)}
	for _, each := range e {
		public.E = public.E<<8 | int(each)
	}
	if public.N.BitLen() < minModulus {
		return nil
	}
	return public
}
