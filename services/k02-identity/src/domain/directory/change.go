// Changes of a person, what they are called, and what they cut off.

package directory

import "time"

// CutOff makes everything invalid that names something and was issued before a time (K02 LLD 6.4).
type CutOff struct {
	// Kind is one of the kinds in the contract, e.g. principal.
	Kind, ID      string
	RevokedBefore time.Time
}

// Kind is what the evidence chain calls a change (type k02.person).
type Kind string

// The kinds a change of a person can have.
const (
	PersonProvisioned   Kind = "provisioned"
	PersonChanged       Kind = "changed"
	PersonSuspended     Kind = "suspended"
	PersonDeprovisioned Kind = "deprovisioned"
	// PersonErased is no Change of what an IDM says: the person themselves has asked for it.
	PersonErased Kind = "erased"
)

// Change is a new state of a person.
type Change struct {
	// Before is nil when the person is new.
	Before *Person
	After  Person
	// Source says who brought the change.
	Source Source
}

// Kinds returns what happened, in this order. Somebody who comes in without being active is
// provisioned first.
func (c Change) Kinds() []Kind {
	kinds := []Kind{}
	if c.Before == nil {
		kinds = append(kinds, PersonProvisioned)
	}
	switch {
	case c.CutsOff() && c.After.State == Suspended:
		return append(kinds, PersonSuspended)
	case c.CutsOff():
		return append(kinds, PersonDeprovisioned)
	case c.Before != nil:
		return append(kinds, PersonChanged)
	}
	return kinds
}

// CutsOff reports whether the change takes the platform away from the person, so that all tokens
// issued so far become invalid (K02 LLD 6.4).
func (c Change) CutsOff() bool {
	return c.After.State != Active && (c.Before == nil || c.Before.State != c.After.State)
}
