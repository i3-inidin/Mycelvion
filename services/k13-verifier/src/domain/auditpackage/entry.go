// The leaf of an entry, computed from what the package says.

package auditpackage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Nothing is the hash of a tree without entries. The first entry of an epoch names it as the one before.
const Nothing wire.Hash = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// Entry is an entry of the evidence chain (K13 LLD 2.1).
type Entry struct {
	Epoch    uint64         `json:"epoch"`
	Sequence uint64         `json:"sequence"`
	Leaf     wire.Hash      `json:"leaf"`
	Type     string         `json:"type"`
	Version  int            `json:"version"`
	Time     wire.Timestamp `json:"time"`
	Source   string         `json:"source"`
	Fields   jsontext.Value `json:"fields"`
	Previous wire.Hash      `json:"previous"`

	// Content is the leaf of what the entry says here. It is another one than Leaf when something was
	// changed or left out.
	Content wire.Hash `json:"-"`
}

// ParseEntry reads an entry and computes the leaf of its content: SHA-256 over a zero byte and the
// canonical form (RFC 8785) of everything except for its place and the leaf itself (RFC 9162, 2.1.1). K13
// has its own code for this. The two agree only if both follow the design.
func ParseEntry(text jsontext.Value) (Entry, error) {
	var read Entry
	if err := json.Unmarshal(text, &read); err != nil {
		return Entry{}, fmt.Errorf("read an entry: %w", err)
	}
	var said map[string]jsontext.Value
	if err := json.Unmarshal(text, &said); err != nil {
		return Entry{}, fmt.Errorf("read an entry: %w", err)
	}
	for _, place := range []string{"epoch", "sequence", "leaf"} {
		delete(said, place)
	}
	content, err := json.Marshal(said)
	if err == nil {
		err = (*jsontext.Value)(&content).Canonicalize()
	}
	if err != nil {
		return Entry{}, fmt.Errorf("canonical form of entry %d: %w", read.Sequence, err)
	}
	sum := sha256.Sum256(append([]byte{0}, content...))
	read.Content = wire.Hash("sha256:" + hex.EncodeToString(sum[:]))
	return read, nil
}
