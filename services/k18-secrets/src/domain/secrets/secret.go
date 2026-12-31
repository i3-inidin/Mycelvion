// Package secrets has the rules for the credentials that components hold for systems outside (K18 LLD
// part 3, ADR-0038): only the holder gets a value, people replace and destroy values that they never
// see, and the evidence chain decides what is destroyed. It reads and writes nothing itself; its
// interfaces do that.
package secrets

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// wrapped says that the values are sealed in the database of the unit (K18 LLD part 3, 2).
const wrapped = "wrapped"

// Secret names a credential.
type Secret struct {
	// Owner is the workload name in the certificate of the only component that gets the value.
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// ID returns the name under which K03 decides about the secret.
func (s Secret) ID() string { return s.Owner + "/" + s.Name }

// State is what has become of a version.
type State string

// The states of a version. A secret has at most one current version.
const (
	Current   State = "current"
	Overlap   State = "overlap"
	Destroyed State = "destroyed"
)

// Version is one value of a secret with what has happened to it (Version of the contract).
type Version struct {
	Number    int            `json:"version"`
	Created   wire.Timestamp `json:"created"`
	CreatedBy wire.Pseudonym `json:"created_by"`
	Reason    string         `json:"reason,omitzero"`
	State     State          `json:"state"`
	// ReadableUntil is the end of the overlap.
	ReadableUntil wire.Timestamp `json:"readable_until,omitzero"`
	// Expires is when the system outside stops accepting the credential.
	Expires   wire.Timestamp `json:"expires,omitzero"`
	LastRead  wire.Timestamp `json:"last_read,omitzero"`
	Destroyed wire.Timestamp `json:"destroyed,omitzero"`
	// DestroyedBy and DestructionReason are missing when only the overlap has ended. The reason is also
	// missing when K18 knows the destruction from the evidence chain alone.
	DestroyedBy       wire.Pseudonym `json:"destroyed_by,omitzero"`
	DestructionReason string         `json:"destruction_reason,omitzero"`
	// Evidence is the entry of the creation.
	Evidence wire.EvidenceRef `json:"evidence"`

	// Kind is what the credential is, e.g. api_key.
	Kind string `json:"-"`
	// Sealed is the value as it is stored; a version that is destroyed has none.
	Sealed []byte `json:"-"`
	// Why and WhyDestroyed are the reasons as they are stored.
	Why          Text `json:"-"`
	WhyDestroyed Text `json:"-"`
}

// isReadable reports whether the holder may have the value at a time.
func (v *Version) isReadable(at time.Time) bool {
	return v.State == Current || v.State == Overlap && at.Before(v.ReadableUntil.Time)
}

// destroy takes the value from a version.
func (v *Version) destroy(at wire.Timestamp) {
	v.State, v.Destroyed, v.Sealed = Destroyed, at, nil
}

// find returns the version with a number, or nil.
func find(versions []Version, number int) *Version {
	index := slices.IndexFunc(versions, func(one Version) bool { return one.Number == number })
	if index < 0 {
		return nil
	}
	return &versions[index]
}

// current returns the current version, or nil.
func current(versions []Version) *Version {
	index := slices.IndexFunc(versions, func(one Version) bool { return one.State == Current })
	if index < 0 {
		return nil
	}
	return &versions[index]
}

// Meta is what people see of a secret: everything but its values (SecretMeta of the contract).
type Meta struct {
	Secret

	// Kind is that of the newest version.
	Kind  string `json:"kind"`
	Store string `json:"store"`
	// Versions are all there were, the newest first.
	Versions []Version `json:"versions"`
}

// Describe returns what people see of a secret that has at least one version.
func Describe(secret Secret, versions []Version) Meta {
	return Meta{Secret: secret, Kind: versions[0].Kind, Store: wrapped, Versions: versions}
}
