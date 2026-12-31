// Hash, evidence references and canonical JSON (common.yaml: Hash, EvidenceRef, EvidenceRefForm).

package wire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var hashPattern = regexp.MustCompile(
	`^(sha256:[0-9a-f]{64}|sha3-256:[0-9a-f]{64}|sha384:[0-9a-f]{96}|sha512:[0-9a-f]{128})$`)

// Hash is a hash value prefixed with its algorithm, e.g. sha256:<hex>.
type Hash string

// SHA256 returns the SHA-256 hash of data in contract form.
func SHA256(data []byte) Hash {
	sum := sha256.Sum256(data)
	return Hash("sha256:" + hex.EncodeToString(sum[:]))
}

// ParseHash checks algorithm, length and alphabet of a hash.
func ParseHash(text string) (Hash, error) {
	if !hashPattern.MatchString(text) {
		return "", fmt.Errorf("hash %.80q: %w", text, ErrMalformed)
	}
	return Hash(text), nil
}

// Bytes returns the raw hash value without its algorithm prefix.
func (h Hash) Bytes() ([]byte, error) {
	if _, err := ParseHash(string(h)); err != nil {
		return nil, err
	}
	_, digits, _ := strings.Cut(string(h), ":")
	return hex.DecodeString(digits)
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (h *Hash) UnmarshalText(text []byte) error {
	parsed, err := ParseHash(string(text))
	if err != nil {
		return err
	}
	*h = parsed
	return nil
}

// EvidenceRef names an entry in the evidence chain by sequence number and hash (K13).
type EvidenceRef struct {
	Sequence uint64 `json:"sequence"`
	Hash     Hash   `json:"hash"`
}

// Form returns the reference as one string, <sequence>@<hash>, for headers and form fields.
func (r EvidenceRef) Form() string {
	return strconv.FormatUint(r.Sequence, 10) + "@" + string(r.Hash)
}

// ParseEvidenceRef reads the form <sequence>@<hash>.
func ParseEvidenceRef(form string) (EvidenceRef, error) {
	sequence, hash, found := strings.Cut(form, "@")
	number, err := strconv.ParseUint(sequence, 10, 64)
	if !found || err != nil || strconv.FormatUint(number, 10) != sequence {
		return EvidenceRef{}, fmt.Errorf("evidence reference %.120q: %w", form, ErrMalformed)
	}
	parsed, err := ParseHash(hash)
	if err != nil {
		return EvidenceRef{}, fmt.Errorf("evidence reference: %w", err)
	}
	return EvidenceRef{Sequence: number, Hash: parsed}, nil
}

// Canonical returns the canonical JSON form (RFC 8785) of a value. Two components that hash the
// same value get the same hash. Duplicate member names and invalid Unicode are errors, never
// repaired, because a repaired value would hash differently from what the other side holds.
func Canonical(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode for canonical form: %w", err)
	}
	return CanonicalJSON(encoded)
}

// CanonicalJSON returns the canonical form (RFC 8785) of a JSON text.
func CanonicalJSON(text []byte) ([]byte, error) {
	raw := jsontext.Value(text).Clone()
	if !raw.IsValid() {
		return nil, fmt.Errorf("canonical form of invalid JSON: %w", ErrMalformed)
	}
	if err := raw.Canonicalize(); err != nil {
		return nil, fmt.Errorf("canonical form: %w", err)
	}
	return raw, nil
}
