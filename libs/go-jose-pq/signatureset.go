// The dual signature of common.yaml (SignatureSet): one classical and one ML-DSA-65 signature over
// the same payload, for everything verified longer than a year (guideline 7.3, K18 LLD 4.11).

package jose

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
)

// maxSignatureSet bounds the JSON form that is read.
const maxSignatureSet = 32 << 10

// SignatureSet is a JWS in JSON general serialization with exactly two signatures. The payload may
// be left out; then it travels elsewhere and the verifier supplies it.
type SignatureSet struct {
	Payload    string         `json:"payload,omitzero"`
	Signatures []SetSignature `json:"signatures"`
}

// SetSignature is one signature of a set with its protected header.
type SetSignature struct {
	Protected string `json:"protected"`
	Signature string `json:"signature"`
}

// DualRequest is what a dual signature is made over: one signing input per key, because each
// protected header names its own key.
type DualRequest struct {
	Classical        KeyInfo
	ClassicalInput   []byte
	PostQuantum      KeyInfo
	PostQuantumInput []byte
}

// DualSigner signs for one purpose with both keys in a single call to the key service, so that both
// signatures share one journal entry (K18 LLD 4.11).
type DualSigner interface {
	// SigningKeys returns the classical and the post-quantum key of the next signature.
	SigningKeys(ctx context.Context) (classical, postQuantum KeyInfo, err error)
	// SignBoth returns both signatures in their JWS form.
	SignBoth(ctx context.Context, request DualRequest) (classical, postQuantum []byte, err error)
}

// SignSet signs a payload with both keys. The set carries the payload; Detach removes it. When a key was
// replaced meanwhile, the new ones sign, once.
func SignSet(ctx context.Context, signer DualSigner, payload []byte) (SignatureSet, error) {
	signed, err := signSet(ctx, signer, payload)
	if errors.Is(err, ErrKeyReplaced) {
		return signSet(ctx, signer, payload)
	}
	return signed, err
}

// signSet chooses both keys and signs with them.
func signSet(ctx context.Context, signer DualSigner, payload []byte) (SignatureSet, error) {
	classical, postQuantum, err := signer.SigningKeys(ctx)
	if err != nil {
		return SignatureSet{}, fmt.Errorf("choose signing keys: %w", err)
	}
	encoded := encoding.EncodeToString(payload)
	headers := make([]string, 0, 2)
	for _, key := range []KeyInfo{classical, postQuantum} {
		header, err := json.Marshal(Header{Algorithm: key.Algorithm, KeyID: key.KeyID})
		if err != nil {
			return SignatureSet{}, fmt.Errorf("encode header: %w", err)
		}
		headers = append(headers, encoding.EncodeToString(header))
	}
	first, second, err := signer.SignBoth(ctx, DualRequest{
		Classical:        classical,
		ClassicalInput:   []byte(headers[0] + "." + encoded),
		PostQuantum:      postQuantum,
		PostQuantumInput: []byte(headers[1] + "." + encoded),
	})
	if err != nil {
		return SignatureSet{}, fmt.Errorf("sign twice: %w", err)
	}
	return SignatureSet{Payload: encoded, Signatures: []SetSignature{
		{Protected: headers[0], Signature: encoding.EncodeToString(first)},
		{Protected: headers[1], Signature: encoding.EncodeToString(second)},
	}}, nil
}

// Detach returns the set without its payload.
func (s SignatureSet) Detach() SignatureSet {
	return SignatureSet{Signatures: s.Signatures}
}

// ParseSignatureSet reads the JSON form.
func ParseSignatureSet(data []byte) (SignatureSet, error) {
	if len(data) > maxSignatureSet {
		return SignatureSet{}, fmt.Errorf("%d bytes: %w", len(data), ErrMalformed)
	}
	var set SignatureSet
	if err := json.Unmarshal(data, &set, json.RejectUnknownMembers(true)); err != nil {
		return SignatureSet{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return set, nil
}

// HeaderForm returns the set as base64url text for an HTTP header (common.yaml, SignatureSetHeader).
func (s SignatureSet) HeaderForm() (string, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("encode signature set: %w", err)
	}
	return encoding.EncodeToString(data), nil
}

// ParseSignatureSetHeader reads the form for HTTP headers.
func ParseSignatureSetHeader(text string) (SignatureSet, error) {
	data, err := encoding.DecodeString(text)
	if err != nil {
		return SignatureSet{}, fmt.Errorf("base64url: %w", ErrMalformed)
	}
	return ParseSignatureSet(data)
}

// Verify checks that the set holds exactly one classical and one post-quantum signature over the
// payload, both by keys the lookup accepts, and returns the payload. For a detached set the caller
// supplies the payload; for an attached one it passes nil or the payload it expects.
func (s SignatureSet) Verify(payload []byte, lookup func(Header) (PublicKey, error)) ([]byte, error) {
	encoded, err := s.signedPayload(payload)
	if err != nil {
		return nil, err
	}
	if len(s.Signatures) != 2 {
		return nil, fmt.Errorf("%d signatures instead of 2: %w", len(s.Signatures), ErrRefused)
	}
	kinds := make([]bool, 0, 2)
	for _, entry := range s.Signatures {
		header, err := decodeHeader(entry.Protected)
		if err != nil {
			return nil, err
		}
		key, err := lookup(header)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrRefused, err)
		}
		signature, err := encoding.DecodeString(entry.Signature)
		if err != nil || key.Algorithm != header.Algorithm {
			return nil, fmt.Errorf("signature by %.120q: %w", header.KeyID, ErrRefused)
		}
		if err := key.Verify([]byte(entry.Protected+"."+encoded), signature); err != nil {
			return nil, fmt.Errorf("signature by %.120q: %w", header.KeyID, err)
		}
		kinds = append(kinds, header.Algorithm.IsPostQuantum())
	}
	if !slices.Contains(kinds, true) || !slices.Contains(kinds, false) {
		return nil, fmt.Errorf("a classical and a post-quantum signature are needed: %w", ErrRefused)
	}
	return encoding.DecodeString(encoded)
}

// signedPayload returns the encoded payload the signatures cover.
func (s SignatureSet) signedPayload(payload []byte) (string, error) {
	supplied := encoding.EncodeToString(payload)
	switch {
	case s.Payload == "" && payload == nil:
		return "", fmt.Errorf("detached signature set without a payload: %w", ErrMalformed)
	case s.Payload == "":
		return supplied, nil
	case payload != nil && supplied != s.Payload:
		return "", fmt.Errorf("the set signs another payload: %w", ErrRefused)
	}
	return s.Payload, nil
}
