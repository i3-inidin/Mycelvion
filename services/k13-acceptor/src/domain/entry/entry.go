// Package entry defines what the log holds: the form of an entry, its canonical bytes and the leaf
// that stands for it in the Merkle tree (K13 LLD 2.1).
package entry

import (
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/transparency-dev/merkle/rfc6962"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// MaxSize is the largest canonical form, the limit of a log entry in C2SP tlog-tiles.
const MaxSize = 1<<16 - 1

// ErrTooLarge is returned for an entry that does not fit into the log.
var ErrTooLarge = errors.New("the entry is larger than 65,535 bytes")

// Empty is the hash of the empty tree. The first entry of an epoch has it as its predecessor.
var Empty = Hash(rfc6962.DefaultHasher.EmptyRoot())

// Entry is an entry as it is stored. Its place, epoch and leaf are not part of it, because they
// follow from where it stands and what it says.
type Entry struct {
	Type    string `json:"type"`
	Version int    `json:"version"`
	// Time is when K13 accepted the entry.
	Time wire.Timestamp `json:"time"`
	// Source is the name in the certificate of the component that wrote it.
	Source  string    `json:"source"`
	Area    wire.Area `json:"area,omitzero"`
	Run     wire.ID   `json:"run"`
	Purpose string    `json:"purpose"`
	// Principal and Actor are pseudonyms, never names.
	Principal wire.Pseudonym `json:"principal,omitzero"`
	Actor     wire.Pseudonym `json:"actor,omitzero"`
	Fields    jsontext.Value `json:"fields"`
	// PersonalParts hold what the entry says about people, encrypted.
	PersonalParts []PersonalPart `json:"personal_parts,omitzero"`
	// Previous is the leaf of the entry before this one.
	Previous wire.Hash `json:"previous"`
}

// PersonalPart is what an entry says about one person, under a data key of its own (K13 LLD 2.3). It
// is part of the leaf in this form, so the leaf stays the same when nobody can open it any more.
type PersonalPart struct {
	// Ring opens the part: that of the person, the year and the retention class.
	Ring string `json:"ring"`
	// Key is the key of the ring with which the data key is wrapped.
	Key        wire.KeyRef `json:"key"`
	Ciphertext []byte      `json:"ciphertext"`
	WrappedKey []byte      `json:"wrapped_key"`
}

// Person returns the pseudonym of the person the part is about. It is the second element of the ring.
func (p PersonalPart) Person() string {
	_, rest, _ := strings.Cut(p.Ring, "/")
	person, _, _ := strings.Cut(rest, "/")
	return person
}

// Canonical returns the bytes that are stored and hashed (RFC 8785).
func (e Entry) Canonical() ([]byte, error) {
	content, err := wire.Canonical(e)
	if err != nil {
		return nil, fmt.Errorf("entry of type %s: %w", e.Type, err)
	}
	if len(content) > MaxSize {
		return nil, ErrTooLarge
	}
	return content, nil
}

// Parse reads the canonical bytes of a stored entry.
func Parse(content []byte) (Entry, error) {
	var stored Entry
	if err := json.Unmarshal(content, &stored); err != nil {
		return Entry{}, fmt.Errorf("stored entry: %w", err)
	}
	return stored, nil
}

// Leaf returns the leaf hash of canonical bytes (RFC 9162, 2.1.1).
func Leaf(content []byte) wire.Hash {
	return Hash(rfc6962.DefaultHasher.HashLeaf(content))
}

// Hash gives a raw SHA-256 value its contract form.
func Hash(raw []byte) wire.Hash {
	return wire.Hash("sha256:" + hex.EncodeToString(raw))
}
