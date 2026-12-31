// Package referral has the rules for actions that wait for a person (K11 LLD 3.4). A confirmation is
// about exactly one action: whoever changes anything about it needs a new one.
package referral

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Patience is how long a referral waits for a person.
	Patience = 24 * time.Hour
	// Standard is how long a confirmation can be used when its rules say nothing else.
	Standard = 15 * time.Minute
)

// State is where a referral is in its life.
type State string

// The states of k11.action.v1.
const (
	Pending   State = "pending"
	Confirmed State = "confirmed"
	Rejected  State = "rejected"
	Expired   State = "expired"
)

// Bound is what a person decides about, and everything that must not change afterwards.
type Bound struct {
	Params    wire.Hash
	Action    string
	Tool      string
	Target    string
	Area      wire.Area
	Purpose   string
	Principal wire.Pseudonym
	// Agent is empty when the principal acts without one.
	Agent wire.Pseudonym
}

// Referral is an action that waits for a person, or waited for one.
type Referral struct {
	ID wire.ID
	// Declaration is the one that was referred first; later ones for the same action join it.
	Declaration wire.ID
	Run         wire.ID
	Bound       Bound
	// Rules ask for the person, as <id>@<version>; Reasons say why, in words.
	Rules   []string
	Reasons []string
	// Parameters and Facts are what the person sees: the action in its normal form, and what the detectors
	// have found in it.
	Parameters, Facts []byte
	// Validity is how long a confirmation can be used.
	Validity time.Duration

	State   State
	Created time.Time
	// Expires is the end of the time for the decision, or after a confirmation the end of its use.
	Expires time.Time
}

// At returns the referral as it is at a time.
func (r Referral) At(now time.Time) Referral {
	if (r.State == Pending || r.State == Confirmed) && !now.Before(r.Expires) {
		r.State = Expired
	}
	return r
}

// Asks reports whether the referral already asks a person about the same action for the same rules, so
// that nobody is asked twice.
func (r Referral) Asks(bound Bound, rules []string, now time.Time) bool {
	return r.At(now).State == Pending && r.Bound == bound && slices.Equal(r.Rules, rules)
}

// Covers returns the rules that a person has confirmed for an action, none when the referral says
// nothing about it.
func (r Referral) Covers(bound Bound, now time.Time) []string {
	if r.At(now).State != Confirmed || r.Bound != bound {
		return nil
	}
	return r.Rules
}
