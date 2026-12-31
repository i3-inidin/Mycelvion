// Public keys as JSON Web Keys (RFC 7517, RFC 9964 for ML-DSA) and key sets.

package jose

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

// ErrKey is wrapped by every error about a key that cannot be used.
var ErrKey = errors.New("key is not usable")

// verifyOnly is the state of a key version that the key service no longer signs with.
const verifyOnly = "verify_only"

// encoding is unpadded base64url that refuses non-zero trailing bits, so every value has one form.
var encoding = base64.RawURLEncoding.Strict()

// PublicKey is a verification key with its identifier and its one algorithm.
type PublicKey struct {
	KeyID     string
	Algorithm Algorithm
	// Active reports whether the key service signs with this version; older versions only verify.
	Active bool

	key crypto.PublicKey
}

// jwk is the JSON form. Private members are decoded only to refuse them.
type jwk struct {
	KeyType   string         `json:"kty"`
	KeyID     string         `json:"kid,omitzero"`
	Algorithm Algorithm      `json:"alg,omitzero"`
	Use       string         `json:"use,omitzero"`
	Curve     string         `json:"crv,omitzero"`
	X         string         `json:"x,omitzero"`
	Y         string         `json:"y,omitzero"`
	Public    string         `json:"pub,omitzero"`
	State     string         `json:"x-mycelvion-state,omitzero"`
	PrivateD  jsontext.Value `json:"d,omitzero"`
	Private   jsontext.Value `json:"priv,omitzero"`
}

// NewPublicKey describes a key of the standard library. Without an identifier the key gets its
// thumbprint (RFC 7638).
func NewPublicKey(keyID string, key crypto.PublicKey) (PublicKey, error) {
	result := PublicKey{KeyID: keyID, Active: true, key: key}
	switch typed := key.(type) {
	case *mldsa.PublicKey:
		switch typed.Parameters() {
		case mldsa.MLDSA65():
			result.Algorithm = MLDSA65
		case mldsa.MLDSA87():
			result.Algorithm = MLDSA87
		default:
			return PublicKey{}, fmt.Errorf("parameter set %s: %w", typed.Parameters(), ErrKey)
		}
	case ed25519.PublicKey:
		result.Algorithm = EdDSA
	case *ecdsa.PublicKey:
		switch typed.Curve {
		case elliptic.P256():
			result.Algorithm = ES256
		case elliptic.P384():
			result.Algorithm = ES384
		default:
			return PublicKey{}, fmt.Errorf("elliptic curve: %w", ErrKey)
		}
	default:
		return PublicKey{}, fmt.Errorf("key type %T: %w", key, ErrKey)
	}
	if result.KeyID == "" {
		result.KeyID = result.Thumbprint()
	}
	return result, nil
}

// Thumbprint returns the SHA-256 thumbprint of the key (RFC 7638; RFC 9964 section 6 for ML-DSA)
// in base64url, the form of the token claim cnf.jkt.
func (k PublicKey) Thumbprint() string {
	form := k.toJWK()
	var members string
	switch form.KeyType {
	case "AKP":
		members = fmt.Sprintf(`{"alg":%q,"kty":"AKP","pub":%q}`, form.Algorithm, form.Public)
	case "OKP":
		members = fmt.Sprintf(`{"crv":%q,"kty":"OKP","x":%q}`, form.Curve, form.X)
	case "EC":
		members = fmt.Sprintf(`{"crv":%q,"kty":"EC","x":%q,"y":%q}`, form.Curve, form.X, form.Y)
	}
	sum := sha256.Sum256([]byte(members))
	return encoding.EncodeToString(sum[:])
}

// toJWK returns the JSON form of the key.
func (k PublicKey) toJWK() jwk {
	form := jwk{KeyID: k.KeyID, Algorithm: k.Algorithm, Use: "sig"}
	if !k.Active {
		form.State = verifyOnly
	}
	switch key := k.key.(type) {
	case *mldsa.PublicKey:
		form.KeyType, form.Public = "AKP", encoding.EncodeToString(key.Bytes())
	case ed25519.PublicKey:
		form.KeyType, form.Curve, form.X = "OKP", "Ed25519", encoding.EncodeToString(key)
	case *ecdsa.PublicKey:
		// The uncompressed point is 0x04 || x || y, each coordinate as wide as the curve.
		point, err := key.Bytes()
		if err != nil {
			return form
		}
		size := (len(point) - 1) / 2
		form.KeyType, form.Curve = "EC", key.Curve.Params().Name
		form.X = encoding.EncodeToString(point[1 : 1+size])
		form.Y = encoding.EncodeToString(point[1+size:])
	}
	return form
}

// MarshalJSON writes the key as a JWK with use "sig".
func (k PublicKey) MarshalJSON() ([]byte, error) {
	return json.Marshal(k.toJWK())
}

// UnmarshalJSON reads a JWK. A JWK with a private part, for another use, or with an algorithm that
// does not fit the key is refused.
func (k *PublicKey) UnmarshalJSON(data []byte) error {
	var form jwk
	if err := json.Unmarshal(data, &form); err != nil {
		return fmt.Errorf("%w: %w", ErrKey, err)
	}
	if form.PrivateD != nil || form.Private != nil {
		return fmt.Errorf("private key where a public one belongs: %w", ErrKey)
	}
	if form.Use != "" && form.Use != "sig" {
		return fmt.Errorf("key for use %.20q: %w", form.Use, ErrKey)
	}
	key, err := form.decode()
	if err != nil {
		return err
	}
	result, err := NewPublicKey(form.KeyID, key)
	if err != nil {
		return err
	}
	if form.Algorithm != "" && form.Algorithm != result.Algorithm {
		return fmt.Errorf("algorithm %.20q does not fit the key: %w", form.Algorithm, ErrKey)
	}
	result.Active = form.State != verifyOnly
	*k = result
	return nil
}

// decode returns the key material of a JWK as a key of the standard library.
func (form jwk) decode() (crypto.PublicKey, error) {
	switch {
	case form.KeyType == "AKP" && (form.Algorithm == MLDSA65 || form.Algorithm == MLDSA87):
		parameters := mldsa.MLDSA65()
		if form.Algorithm == MLDSA87 {
			parameters = mldsa.MLDSA87()
		}
		raw, err := encoding.DecodeString(form.Public)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrKey, err)
		}
		key, err := mldsa.NewPublicKey(parameters, raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrKey, err)
		}
		return key, nil
	case form.KeyType == "OKP" && form.Curve == "Ed25519":
		raw, err := encoding.DecodeString(form.X)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("Ed25519 key: %w", ErrKey)
		}
		return ed25519.PublicKey(raw), nil
	case form.KeyType == "EC" && form.Curve == "P-256":
		return form.decodeCurve(elliptic.P256())
	case form.KeyType == "EC" && form.Curve == "P-384":
		return form.decodeCurve(elliptic.P384())
	}
	return nil, fmt.Errorf("key type %.20q: %w", form.KeyType, ErrKey)
}

// decodeCurve reads the coordinates of an elliptic curve key; a point off the curve is refused.
func (form jwk) decodeCurve(curve elliptic.Curve) (crypto.PublicKey, error) {
	size := (curve.Params().BitSize + 7) / 8
	x, errX := encoding.DecodeString(form.X)
	y, errY := encoding.DecodeString(form.Y)
	if errX != nil || errY != nil || len(x) != size || len(y) != size {
		return nil, fmt.Errorf("curve coordinates: %w", ErrKey)
	}
	point := append(append([]byte{4}, x...), y...)
	key, err := ecdsa.ParseUncompressedPublicKey(curve, point)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrKey, err)
	}
	return key, nil
}
