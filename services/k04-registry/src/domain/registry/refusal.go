// Refusals: why the registry does not do something (K04 LLD 6).

package registry

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Reason is the <class>.<reason> of an error in the catalogue of K04.
type Reason string

// The reasons.
const (
	InvalidRequest  Reason = "invalid.request"
	NotFound        Reason = "invalid.not_found"
	KindNotEnabled  Reason = "invalid.kind_not_enabled"
	InvalidManifest Reason = "invalid.manifest"
	InvalidPurpose  Reason = "invalid.purpose"
	InvalidLimits   Reason = "invalid.limits"
	SubjectTaken    Reason = "conflict.subject_taken"
	NamespaceTaken  Reason = "conflict.namespace_taken"
	VersionExists   Reason = "conflict.version_exists"
	WrongState      Reason = "conflict.state"
	NotPassed       Reason = "conflict.not_passed"
	StillBlocked    Reason = "conflict.revalidation_open"
	Denied          Reason = "forbidden.denied"
	SelfAdmission   Reason = "forbidden.self_admission"
	NotBuilt        Reason = "unavailable.not_built"
)

// Refusal is the answer to a request that the rules do not allow. The detail is for the caller.
type Refusal struct {
	Reason Reason
	Detail string
}

// Error implements error.
func (r *Refusal) Error() string { return r.Detail }

// refuse returns a refusal.
func refuse(reason Reason, detail string) error {
	return &Refusal{Reason: reason, Detail: detail}
}

// unknown is the answer about something that does not exist, or that the caller may not see.
func unknown() error {
	return refuse(NotFound, "it does not exist, or the caller may not see it")
}

// Taken is the refusal of a second active entry for the same subject.
func Taken() error {
	return refuse(SubjectTaken, "another active entry of the kind and the area has this subject")
}

// Exists is the refusal of a version whose number the entry has already.
func Exists() error {
	return refuse(VersionExists, "the entry has this version already, and a version never changes")
}

// Pending is the refusal of a second request for a version and an area before somebody has decided about
// the first one.
func Pending() error {
	return refuse(WrongState, "the version is proposed for this area already")
}

// Denial says that K03 does not let the person behind the call do something.
type Denial struct {
	// Evidence is the entry in which K03 recorded its decision.
	Evidence wire.EvidenceRef
}

// Error implements error.
func (d *Denial) Error() string { return "k03 denies it" }
