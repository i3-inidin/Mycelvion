// Package marks is the rule of two (I-07, K06 LLD 4): a session never combines untrusted input, sensitive
// data and an external effect, and of these three it has only those that its agent may. A mark that is on
// never goes off.
package marks

import (
	"errors"
	"fmt"
)

// Mark is one of the three properties of a session.
type Mark string

// The marks, as the contracts call them.
const (
	Untrusted Mark = "untrusted_input"
	Sensitive Mark = "sensitive_data"
	External  Mark = "external_effect"
)

// most is how many marks a session can have.
const most = 2

// ErrProfile is wrapped when a profile is none: it allows all three marks, or one that does not exist.
var ErrProfile = errors.New("the rule of two allows two marks at most")

// Set has the marks that are on, in the form of the contract (Flags).
type Set struct {
	Untrusted bool `json:"untrusted_input"`
	Sensitive bool `json:"sensitive_data"`
	External  bool `json:"external_effect"`
}

// With returns the set with a mark switched on.
func (s Set) With(mark Mark) Set {
	switch mark {
	case Untrusted:
		s.Untrusted = true
	case Sensitive:
		s.Sensitive = true
	case External:
		s.External = true
	}
	return s
}

// Has reports whether a mark is on.
func (s Set) Has(mark Mark) bool {
	switch mark {
	case Untrusted:
		return s.Untrusted
	case Sensitive:
		return s.Sensitive
	case External:
		return s.External
	}
	return false
}

// List returns the marks that are on.
func (s Set) List() []Mark {
	var list []Mark
	for _, mark := range []Mark{Untrusted, Sensitive, External} {
		if s.Has(mark) {
			list = append(list, mark)
		}
	}
	return list
}

// Header returns the set as the crossings expect it in Mycelvion-Session.
func (s Set) Header() string { return s.parted("; ") }

// Entry returns the set as entries in the evidence chain have it: like the header, but without the spaces,
// which their field does not allow (K06 LLD 4).
func (s Set) Entry() string { return s.parted(";") }

// parted returns the three marks with something between them.
func (s Set) parted(between string) string {
	digits := map[bool]int{true: 1}
	return fmt.Sprintf("ui=%d%ssd=%d%see=%d",
		digits[s.Untrusted], between, digits[s.Sensitive], between, digits[s.External])
}

// Refusal is the error of something that the rule of two does not let happen.
type Refusal struct {
	// Mark would have been switched on.
	Mark Mark
}

// Error implements error.
func (r *Refusal) Error() string {
	return fmt.Sprintf("the session must not have %s", r.Mark)
}

// Profile says which marks the sessions of an agent may have, two at most.
type Profile struct{ allowed Set }

// NewProfile returns the profile with the marks that the admission of an agent names.
func NewProfile(names []string) (Profile, error) {
	var allowed Set
	for _, name := range names {
		before := allowed
		if allowed = allowed.With(Mark(name)); allowed == before {
			return Profile{}, fmt.Errorf("%q is no mark, or is there twice: %w", name, ErrProfile)
		}
	}
	if len(names) > most {
		return Profile{}, ErrProfile
	}
	return Profile{allowed}, nil
}

// Allows reports whether a session may have a mark.
func (p Profile) Allows(mark Mark) bool {
	return p.allowed.Has(mark)
}

// Add switches marks on. If the profile does not allow one of them, nothing changes and the error is a
// Refusal. As a profile has two marks at most, no session ever has the third.
func (p Profile) Add(now Set, wanted ...Mark) (Set, error) {
	after := now
	for _, mark := range wanted {
		if !p.Allows(mark) {
			return now, &Refusal{mark}
		}
		after = after.With(mark)
	}
	return after, nil
}
