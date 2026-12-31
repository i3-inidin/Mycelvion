// Package refusal has the reasons why the agent builder does not do something (K08 LLD 8).
package refusal

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Reason is the <class>.<reason> of an error in the catalogue of K08.
type Reason string

// The reasons.
const (
	InvalidRequest  Reason = "invalid.request"
	NotFound        Reason = "invalid.not_found"
	InvalidManifest Reason = "invalid.manifest"
	InvalidCase     Reason = "invalid.case"
	NoResponse      Reason = "invalid.no_response"
	Denied          Reason = "forbidden.denied"
	WrongState      Reason = "conflict.state"
	WrongRevision   Reason = "conflict.revision"
	IncompleteSuite Reason = "conflict.incomplete_suite"
	NotPassed       Reason = "conflict.not_passed"
	VersionExists   Reason = "conflict.version_exists"
	RunActive       Reason = "conflict.run_active"
	KeyReused       Reason = "conflict.idempotency"
	NotBuilt        Reason = "unavailable.not_built"
)

// Refusal is the answer to a request that the rules do not allow. The detail is for the caller.
type Refusal struct {
	Reason Reason
	Detail string
}

// Error implements error.
func (r *Refusal) Error() string { return r.Detail }

// New returns a refusal.
func New(reason Reason, detail string) error {
	return &Refusal{Reason: reason, Detail: detail}
}

// Unknown is the answer about something that does not exist, or that the caller may not see.
func Unknown() error {
	return New(NotFound, "it does not exist, or the caller may not see it")
}

// Denial says that K03 does not let the person behind the call do something.
type Denial struct {
	// Evidence is the entry in which K03 recorded its decision.
	Evidence wire.EvidenceRef
}

// Error implements error.
func (d *Denial) Error() string { return "k03 denies it" }
