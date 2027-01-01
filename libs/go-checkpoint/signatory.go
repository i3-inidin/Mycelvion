// How signed notes name a key: by the name of the tree and four bytes of a hash over algorithm and key
// (C2SP signed-note).

package checkpoint

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// The types of signatures in a note. C2SP has a type for Ed25519 and none for ML-DSA-65; such types begin
// with 0xff and a name that nobody else uses. Both signatures are over the text of the note.
const (
	typeEd25519 = "\x01"
	typeMLDSA65 = "\xffgithub.com/i3-inidin/Mycelvion/ml-dsa-65"
)

// idSize is the number of bytes that name the key. In a line of a note the signature follows them.
const idSize = 4

// signatory is a key that signs for one tree. It implements note.Verifier.
type signatory struct {
	name string
	id   uint32
	key  jose.PublicKey
}

// Name implements note.Verifier.
func (s signatory) Name() string { return s.name }

// KeyHash implements note.Verifier.
func (s signatory) KeyHash() uint32 { return s.id }

// Verify implements note.Verifier.
func (s signatory) Verify(text, signature []byte) bool {
	return s.key.Verify(text, signature) == nil
}

// signature is a line of a note whose signature is already made. It implements note.Signer.
type signature struct {
	signatory
	value []byte
}

// Sign implements note.Signer.
func (s signature) Sign([]byte) ([]byte, error) { return s.value, nil }

// find returns the key a signer has chosen, as the signatory of a tree. The signer knows newer keys than the caller
// when it is not among those.
func find(keys jose.KeySet, chosen jose.KeyInfo, origin string) (signatory, error) {
	key, found := keys.Find(chosen.KeyID)
	if !found || key.Algorithm != chosen.Algorithm {
		return signatory{}, fmt.Errorf("%w: key %.120q for %s is not published: %w", jose.ErrKeyReplaced,
			chosen.KeyID, chosen.Algorithm, jose.ErrKey)
	}
	return signatoryFor(origin, key)
}

// signatoryFor returns a key as the signatory of a tree.
func signatoryFor(origin string, key jose.PublicKey) (signatory, error) {
	var kind string
	switch key.Algorithm {
	case jose.EdDSA:
		kind = typeEd25519
	case jose.MLDSA65:
		kind = typeMLDSA65
	default:
		return signatory{}, fmt.Errorf("checkpoints are not signed with %s: %w", key.Algorithm, jose.ErrKey)
	}
	public, err := material(key)
	if err != nil {
		return signatory{}, err
	}
	sum := sha256.Sum256(slices.Concat([]byte(origin), []byte("\n"), []byte(kind), public))
	return signatory{name: origin, id: binary.BigEndian.Uint32(sum[:idSize]), key: key}, nil
}

// material returns a public key as its standard writes it: RFC 8032 for Ed25519, FIPS 204 for ML-DSA. Its
// JWK has it in one of two members.
func material(key jose.PublicKey) ([]byte, error) {
	encoded, err := json.Marshal(key)
	if err != nil {
		return nil, fmt.Errorf("read key %.120q: %w", key.KeyID, err)
	}
	var form struct {
		Ed25519 string `json:"x"`
		MLDSA   string `json:"pub"`
	}
	if err := json.Unmarshal(encoded, &form); err != nil {
		return nil, fmt.Errorf("read key %.120q: %w", key.KeyID, err)
	}
	return base64.RawURLEncoding.DecodeString(form.Ed25519 + form.MLDSA)
}
