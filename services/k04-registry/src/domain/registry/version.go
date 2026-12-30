// Versions: what an entry is at one time, and what it says about itself (K04 LLD 2.1 and 2.2).

package registry

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Origin says where a version comes from.
type Origin string

// The origins. External is an agent that runs outside the platform, such as a person's AI client.
const (
	Human       Origin = "human"
	Generated   Origin = "generated"
	Marketplace Origin = "marketplace"
	External    Origin = "external"
)

// Number is the number of a version, <major>.<minor>.<patch>.
type Number struct{ Major, Minor, Patch int }

// AboveAll is higher than the number of every version, whose parts have at most six digits.
var AboveAll = Number{Major: 1_000_000}

// ParseNumber reads a number.
func ParseNumber(text string) (Number, error) {
	var found Number
	err := found.UnmarshalText([]byte(text))
	return found, err
}

// String returns the number as people write it.
func (n Number) String() string {
	return fmt.Sprintf("%d.%d.%d", n.Major, n.Minor, n.Patch)
}

// MarshalText implements encoding.TextMarshaler.
func (n Number) MarshalText() ([]byte, error) {
	return []byte(n.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (n *Number) UnmarshalText(text []byte) error {
	parts := strings.Split(string(text), ".")
	if len(parts) != 3 {
		return fmt.Errorf("%.32q is not the number of a version", text)
	}
	for index, into := range []*int{&n.Major, &n.Minor, &n.Patch} {
		part, err := strconv.Atoi(parts[index])
		if err != nil {
			return fmt.Errorf("%.32q is not the number of a version", text)
		}
		*into = part
	}
	return nil
}

// Version is one version of an entry (Version in the contract). It never changes.
type Version struct {
	Entry  wire.ID `json:"entry"`
	Number Number  `json:"version"`
	// Manifest is canonical JSON (RFC 8785); Hash is that of its text.
	Manifest  jsontext.Value `json:"manifest"`
	Hash      wire.Hash      `json:"manifest_hash"`
	Note      string         `json:"change_note,omitzero"`
	Origin    Origin         `json:"origin"`
	TestRun   wire.ID        `json:"test_run,omitzero"`
	Created   wire.Timestamp `json:"created"`
	CreatedBy wire.Pseudonym `json:"created_by"`
	// InheritedIn are the areas in which it took over an admission. Only the answer to its registration
	// says so.
	InheritedIn []wire.Area `json:"inherited_in,omitzero"`
}

// NewVersion is a version somebody wants to register (VersionNew in the contract).
type NewVersion struct {
	Number   Number         `json:"version"`
	Manifest jsontext.Value `json:"manifest"`
	Note     string         `json:"change_note"`
	Origin   Origin         `json:"origin"`
	TestRun  wire.ID        `json:"test_run"`
}

// version returns the version of an entry that a request asks for.
func (n NewVersion) version(entry Entry, by Person) (Version, error) {
	text, err := wire.CanonicalJSON(n.Manifest)
	if err != nil {
		return Version{}, refuse(InvalidManifest, "manifest: "+err.Error())
	}
	made := Version{
		Entry: entry.ID, Number: n.Number, Manifest: text, Hash: wire.SHA256(text), Note: n.Note,
		Origin: n.Origin, TestRun: n.TestRun, Created: wire.Now(), CreatedBy: by.ID,
	}
	switch made.Origin {
	case "":
		made.Origin = Human
	case Marketplace:
		return Version{}, refuse(InvalidRequest, "origin: only an import from a marketplace sets this one")
	}
	return made, nil
}
