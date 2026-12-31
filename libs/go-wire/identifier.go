// Identifiers of common.yaml: Id, Area, KeyRef and Pseudonym. Each is a string type whose
// constructor and JSON decoding accept only the form the contract allows.

package wire

import (
	"errors"
	"fmt"
	"regexp"
	"time"
	"uuid"
)

// ErrMalformed is wrapped by every error about a value that does not have its contract form.
var ErrMalformed = errors.New("malformed value")

var (
	areaPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	keyRefPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*/[a-z0-9][a-z0-9._-]*@[0-9]+$`)
	pseudonymPattern = regexp.MustCompile(
		`^(p-[0-9a-z]{26}|a-[0-9a-z]{26}|sa-[0-9a-z]{26}|s-[a-z0-9][a-z0-9-]{1,62})$`)
)

// ID is a UUIDv7 in its canonical text form (common.yaml, Id). It sorts by creation time.
type ID string

// NewID returns a new UUIDv7.
func NewID() ID {
	return ID(uuid.NewV7().String())
}

// ParseID checks that a text is a UUIDv7 in lower-case canonical form.
func ParseID(text string) (ID, error) {
	parsed, err := uuid.Parse(text)
	if err != nil || parsed.String() != text || parsed[6]>>4 != 7 || parsed[8]>>6 != 2 {
		return "", fmt.Errorf("identifier %.40q is not a UUIDv7: %w", text, ErrMalformed)
	}
	return ID(text), nil
}

// Time returns the creation time that a UUIDv7 carries in its first 48 bits.
func (id ID) Time() time.Time {
	parsed, err := uuid.Parse(string(id))
	if err != nil {
		return time.Time{}
	}
	var millis int64
	for _, octet := range parsed[:6] {
		millis = millis<<8 | int64(octet)
	}
	return time.UnixMilli(millis).UTC()
}

// UnmarshalText implements encoding.TextUnmarshaler and rejects anything but a UUIDv7.
func (id *ID) UnmarshalText(text []byte) error {
	parsed, err := ParseID(string(text))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}

// Area is the identifier of an area within the installation (I-15).
type Area string

// ParseArea checks the form of an area identifier.
func ParseArea(text string) (Area, error) {
	if !areaPattern.MatchString(text) {
		return "", fmt.Errorf("area %.80q: %w", text, ErrMalformed)
	}
	return Area(text), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (a *Area) UnmarshalText(text []byte) error {
	parsed, err := ParseArea(string(text))
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}

// KeyRef names a key as <purpose>/<key>@<version>; it is never the key itself.
type KeyRef string

// ParseKeyRef checks the form of a key reference.
func ParseKeyRef(text string) (KeyRef, error) {
	if !keyRefPattern.MatchString(text) {
		return "", fmt.Errorf("key reference %.120q: %w", text, ErrMalformed)
	}
	return KeyRef(text), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (k *KeyRef) UnmarshalText(text []byte) error {
	parsed, err := ParseKeyRef(string(text))
	if err != nil {
		return err
	}
	*k = parsed
	return nil
}

// Pseudonym stands for a person (p-), an agent definition (a-), a service account (sa-) or a
// service (s-) without naming it (contract k02.access-token.v1).
type Pseudonym string

// ParsePseudonym checks the form of a pseudonym.
func ParsePseudonym(text string) (Pseudonym, error) {
	if !pseudonymPattern.MatchString(text) {
		return "", fmt.Errorf("pseudonym: %w", ErrMalformed)
	}
	return Pseudonym(text), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (p *Pseudonym) UnmarshalText(text []byte) error {
	parsed, err := ParsePseudonym(string(text))
	if err != nil {
		return err
	}
	*p = parsed
	return nil
}

// IsPerson reports whether the pseudonym stands for a person.
func (p Pseudonym) IsPerson() bool { return len(p) > 2 && p[:2] == "p-" }

// IsAgent reports whether the pseudonym stands for an agent definition.
func (p Pseudonym) IsAgent() bool { return len(p) > 2 && p[:2] == "a-" }

// IsServiceAccount reports whether the pseudonym stands for a service account (ADR-0025).
func (p Pseudonym) IsServiceAccount() bool { return len(p) > 3 && p[:3] == "sa-" }
