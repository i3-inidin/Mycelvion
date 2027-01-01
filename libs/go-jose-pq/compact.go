// Compact JWS (RFC 7515, 7.1) for access tokens, step tokens, action tokens, plans and DPoP proofs.

package jose

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// maxToken bounds a compact JWS; a header field carries at most 16 KB (interface catalogue 3).
const maxToken = 16 << 10

// ErrMalformed is wrapped by every error about a message that is not a well-formed JWS.
var ErrMalformed = errors.New("malformed signature object")

// ErrRefused is wrapped when a well-formed message does not meet the verifier's expectation.
var ErrRefused = errors.New("signature object refused")

// ErrKeyReplaced is wrapped by a Signer when the key that was named signs no more and SigningKey names another
// one now. Nothing was signed.
var ErrKeyReplaced = errors.New("another key signs now")

// Header is the protected header of a JWS.
type Header struct {
	Algorithm Algorithm  `json:"alg"`
	KeyID     string     `json:"kid,omitzero"`
	Type      string     `json:"typ,omitzero"`
	Key       *PublicKey `json:"jwk,omitzero"`
	Critical  []string   `json:"crit,omitzero"`
}

// KeyInfo names the key a signature will be made with.
type KeyInfo struct {
	KeyID     string
	Algorithm Algorithm
}

// Signer signs messages for one purpose. The key service client implements it; keys that a
// component makes for itself (its certificate key, its DPoP key) use a LocalSigner.
type Signer interface {
	// SigningKey returns the key the next signature is made with.
	SigningKey(ctx context.Context) (KeyInfo, error)
	// Sign returns the signature over message in its JWS form, made with the named key.
	Sign(ctx context.Context, key KeyInfo, message []byte) ([]byte, error)
}

// Message is a verified compact JWS.
type Message struct {
	Header  Header
	Payload []byte
	Key     PublicKey
}

// Expectation states what a verifier accepts.
type Expectation struct {
	// Type is the exact value of the header typ, e.g. at+jwt.
	Type string
	// Algorithms are the algorithms allowed for this purpose.
	Algorithms []Algorithm
	// Key returns the key for a header. It must not accept a key just because the header has it.
	Key func(Header) (PublicKey, error)
}

// SignCompact signs a payload. Algorithm and key identifier come from the signer; when the header
// carries the public key itself (DPoP), no identifier is written. When the key was replaced meanwhile, the new
// one signs, once.
func SignCompact(ctx context.Context, signer Signer, header Header, payload []byte) (string, error) {
	signed, err := signCompact(ctx, signer, header, payload)
	if errors.Is(err, ErrKeyReplaced) {
		return signCompact(ctx, signer, header, payload)
	}
	return signed, err
}

// signCompact chooses a key and signs with it.
func signCompact(ctx context.Context, signer Signer, header Header, payload []byte) (string, error) {
	key, err := signer.SigningKey(ctx)
	if err != nil {
		return "", fmt.Errorf("choose signing key: %w", err)
	}
	header.Algorithm = key.Algorithm
	if header.Key == nil {
		header.KeyID = key.KeyID
	}
	protected, err := json.Marshal(header)
	if err != nil {
		return "", fmt.Errorf("encode header: %w", err)
	}
	input := encoding.EncodeToString(protected) + "." + encoding.EncodeToString(payload)
	signature, err := signer.Sign(ctx, key, []byte(input))
	if err != nil {
		return "", fmt.Errorf("sign: %w", err)
	}
	return input + "." + encoding.EncodeToString(signature), nil
}

// VerifyCompact checks a compact JWS against an expectation and returns its content. Nothing of the
// message is used before the signature is verified, except the header that selects the key.
func VerifyCompact(token string, expected Expectation) (Message, error) {
	if len(token) > maxToken {
		return Message{}, fmt.Errorf("%d bytes: %w", len(token), ErrMalformed)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Message{}, fmt.Errorf("%d parts instead of 3: %w", len(parts), ErrMalformed)
	}
	header, err := decodeHeader(parts[0])
	if err != nil {
		return Message{}, err
	}
	if header.Type != expected.Type {
		return Message{}, fmt.Errorf("type %.40q instead of %q: %w", header.Type, expected.Type, ErrRefused)
	}
	if !slices.Contains(expected.Algorithms, header.Algorithm) {
		return Message{}, fmt.Errorf("algorithm %.20q: %w", header.Algorithm, ErrRefused)
	}
	key, err := expected.Key(header)
	if err != nil {
		return Message{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	if key.Algorithm != header.Algorithm {
		return Message{}, fmt.Errorf("key and header name different algorithms: %w", ErrRefused)
	}
	payload, errPayload := encoding.DecodeString(parts[1])
	signature, errSignature := encoding.DecodeString(parts[2])
	if errPayload != nil || errSignature != nil {
		return Message{}, fmt.Errorf("base64url: %w", ErrMalformed)
	}
	if err := key.Verify([]byte(parts[0]+"."+parts[1]), signature); err != nil {
		return Message{}, err
	}
	return Message{Header: header, Payload: payload, Key: key}, nil
}

// decodeHeader reads a protected header. Critical extensions are refused, because the package knows
// none (RFC 7515, 4.1.11).
func decodeHeader(part string) (Header, error) {
	raw, err := encoding.DecodeString(part)
	if err != nil {
		return Header{}, fmt.Errorf("header: %w", ErrMalformed)
	}
	var header Header
	if err := json.Unmarshal(raw, &header); err != nil {
		return Header{}, fmt.Errorf("header: %w: %w", ErrMalformed, err)
	}
	if len(header.Critical) > 0 || !header.Algorithm.isKnown() {
		return Header{}, fmt.Errorf("algorithm %.20q or critical extension: %w", header.Algorithm, ErrRefused)
	}
	return header, nil
}

// KeysOf returns a key lookup that finds keys of a set by their identifier. With a purpose, only
// key references of that purpose (<purpose>/<key>@<version>) are accepted. The error is ErrUnknownKey when a
// newer set could have the key.
func KeysOf(set KeySet, purpose string) func(Header) (PublicKey, error) {
	return func(header Header) (PublicKey, error) {
		if purpose != "" && !strings.HasPrefix(header.KeyID, purpose+"/") {
			return PublicKey{}, fmt.Errorf("key %.120q is not for %s: %w", header.KeyID, purpose, ErrKey)
		}
		key, found := set.Find(header.KeyID)
		if !found {
			return PublicKey{}, set.missing(header.KeyID)
		}
		return key, nil
	}
}
