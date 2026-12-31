// Package lifecycle leads the policy sets of areas from a proposal to its end (K03 LLD 5.2). Nobody
// changes the rules of an area alone, a set that does not pass its checks is never stored, and every
// step has its proof in the evidence chain before it is kept.
package lifecycle

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// State is where a version stands.
type State string

// The states of a version. Rejected is final; a superseded version can come back.
const (
	Proposed   State = "proposed"
	Approved   State = "approved"
	Shadow     State = "shadow"
	Active     State = "active"
	Superseded State = "superseded"
	Rejected   State = "rejected"
)

// Why a step is not possible.
var (
	// ErrDenied means that the rules do not let the person do this.
	ErrDenied = errors.New("the rules in force deny this")
	// ErrUnknown means that the area of the person has no such version.
	ErrUnknown = errors.New("there is no such version")
	// ErrVersion means that the version is not based on the one in force. WrongBase says which one that is.
	ErrVersion = errors.New("another version is in force")
	// ErrState means that the state of the version does not allow the step.
	ErrState = errors.New("the state of the version does not allow this")
	// ErrSecondPerson means that the proposer tried to approve.
	ErrSecondPerson = errors.New("a second person has to approve")
	// ErrInstances means that an instance of the unit has not loaded the version.
	ErrInstances = errors.New("not every instance has loaded the version")
	// ErrUnproven means that somebody has changed the store, or that it is an older copy, or that the key with
	// which K03 has signed a version was locked.
	ErrUnproven = errors.New("the store contradicts the evidence chain")
)

// WrongBase is ErrVersion with the version on which the next one has to be based; zero means none.
type WrongBase struct {
	InForce int
}

// Error implements error.
func (w WrongBase) Error() string {
	if w.InForce == 0 {
		return "no version is in force, so based_on must be absent"
	}
	return fmt.Sprintf("based_on must be %d, the version in force", w.InForce)
}

// Unwrap returns ErrVersion.
func (w WrongBase) Unwrap() error {
	return ErrVersion
}

// Content is what somebody proposes; it never changes afterwards. The names of the members are those
// of PolicySetProposal in k03.decision.v1.
type Content struct {
	Set  string    `json:"set"`
	Area wire.Area `json:"area"`
	// BasedOn is the version this one replaces, zero for the first one of a set.
	BasedOn  int    `json:"based_on,omitzero"`
	Policies string `json:"policies"`
	// Disabled are the rules of the default tier that do not apply in the area.
	Disabled []string         `json:"disabled_defaults"`
	Tests    []policy.Example `json:"tests"`
	// Entities are what the tests need besides the entities of the shipped examples.
	Entities []jsontext.Value `json:"entities"`
	// CoDetermination says that the set concerns the monitoring of employees.
	CoDetermination bool `json:"co_determination,omitzero"`
}

// Digest returns the hash of a version with this content. Tests and entities do not belong to it.
func (c Content) Digest() (wire.Hash, error) {
	text, err := wire.Canonical(map[string]any{
		"set": c.Set, "area": c.Area, "policies": c.Policies, "disabled_defaults": append([]string{}, c.Disabled...),
	})
	return wire.SHA256(text), err
}

// Version is a version of a policy set and what has happened to it.
type Version struct {
	Content
	Tier   policy.Tier
	Number int
	State  State
	Hash   wire.Hash
	// ProposedBy and ApprovedBy are empty for the shipped sets.
	ProposedBy wire.Pseudonym
	ApprovedBy wire.Pseudonym
	// Justification is why the second person approved or rejected the version.
	Justification string
	// Changed and Evidence belong to the last change of the state.
	Changed  wire.Timestamp
	Evidence wire.EvidenceRef
	// Signature is that of K03 over the Statement, from the activation of the version on.
	Signature jsontext.Value
	// Disputed says what the evidence chain has instead, when the store contradicts it about the version in
	// force. Only those who read policy sets get it.
	Disputed string
}

// Dispute says that the store and the evidence chain do not agree about the version of a set that is in force.
type Dispute struct {
	// Why is ErrUnproven with the difference.
	Why error
	// Stored is the number of the version in force in the store, and Proven that of the one in the chain, whose
	// rules have this Hash. Zero means that there is none.
	Stored int
	Proven int
	Hash   wire.Hash
}

// concerns reports whether a version is the one in force in the store or in the chain.
func (d Dispute) concerns(number int) bool {
	return number == d.Stored || number == d.Proven
}

// Statement is what K03 signs when a version comes into force (PolicySet.signature of the contract).
func (v Version) Statement() ([]byte, error) {
	return wire.Canonical(map[string]any{"set": v.Set, "area": v.Area, "version": v.Number, "hash": v.Hash})
}

// Intact returns ErrUnproven when the rules in the store are not those that were proposed.
func (v Version) Intact() error {
	hash, err := v.Digest()
	if err == nil && hash != v.Hash {
		err = errors.New("the rules in the store are not those that were proposed")
	}
	if err != nil {
		return fmt.Errorf("%w: version %d of %s: %w", ErrUnproven, v.Number, v.Set, err)
	}
	return nil
}

// Change is what happened to a version, as the evidence chain names it.
type Change string

// The changes that people cause.
const (
	ToPropose  Change = "proposed"
	ToApprove  Change = "approved"
	ToShadow   Change = "shadow"
	ToActivate Change = "active"
	ToRollBack Change = "rollback"
	ToReject   Change = "rejected"
)

// Switches reports whether the change is one of the rules in force. The version that was active until then
// is superseded by the same step.
func (c Change) Switches() bool {
	return c == ToActivate || c == ToRollBack
}

// Step is one change of a version.
type Step struct {
	Change Change
	// Version is the version after the step.
	Version Version
	// PolicyVersion names the rules in force in the area after the step; empty when the area halts.
	PolicyVersion string
}

// Verdict is what somebody decides about a version, and why.
type Verdict struct {
	Number        int
	Justification string
}

// inForce returns the number of the version of a set that the next one replaces, or zero. Proven and disputed are
// what Proofs says about the area: when the store contradicts the evidence chain, the version of the chain counts.
func inForce(set string, proven []Version, disputed map[string]Dispute) int {
	if dispute, is := disputed[set]; is {
		return dispute.Proven
	}
	for _, version := range proven {
		if version.Set == set {
			return version.Number
		}
	}
	return 0
}

// find returns a version by its number, or nil.
func find(known []Version, number int) *Version {
	index := slices.IndexFunc(known, func(version Version) bool { return version.Number == number })
	if index < 0 {
		return nil
	}
	return &known[index]
}
