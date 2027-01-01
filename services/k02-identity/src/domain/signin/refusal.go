// Refusals: why somebody was not signed in. The reason is for the evidence chain and the log; the client
// gets an error of OpenID Connect that says what it can do now (K02 LLD part 4, 3).

package signin

import (
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// Reason says in the evidence chain and in the log why somebody was not signed in.
type Reason string

// The reasons that lie in the answer of an IDM.
const (
	// ByIDM says that the IDM itself did not sign the person in.
	ByIDM Reason = "idm_refused"
	// OtherIDM says that the answer comes from another IDM than the one that was asked.
	OtherIDM Reason = "other_idm"
	// BadToken says that the id_token is not one of this IDM for this attempt.
	BadToken Reason = "id_token"
	// SignInTime says that the person signed in at the IDM too long ago.
	SignInTime Reason = "sign_in_time"
	// BadTime says that the IDM does not tell when the person signed in, or tells a time that is still to come.
	BadTime Reason = "auth_time"
	// NoSubject says that the IDM does not tell who the person is in a way that never changes.
	NoSubject Reason = "subject"
	// BadGroups says that the IDM does not tell all groups of the person.
	BadGroups Reason = "groups"
)

// The reasons that K02 finds itself.
const (
	// OtherBrowser says that the browser has not begun this sign-in.
	OtherBrowser Reason = "other_browser"
	// Unusable says that the directory cannot take over what the IDM says about the person.
	Unusable Reason = "unusable"
	// NotAllowed says that the person is in no group whose members come in with a sign-in.
	NotAllowed Reason = "not_allowed"
	// Inactive says that the person is suspended or has left.
	Inactive Reason = "inactive"
	// NoArea says that the groups of the person lead to no area.
	NoArea Reason = "no_area"
	// CutOff says that the person signed in at the IDM before their access was cut off.
	CutOff Reason = "cut_off"
)

// The errors for the client (RFC 6749, 4.1.2.1; OpenID Connect Core 1.0, 3.1.2.6).
const (
	accessDenied  = "access_denied"
	loginRequired = "login_required"
	unavailable   = "temporarily_unavailable"
	serverError   = "server_error"
)

// errorClass is the parameter that says together with unavailable that a halt was the reason.
const errorClass = "error_class"

// Refusal says that nobody was signed in, and why.
type Refusal struct {
	Reason Reason
	// Evidence is the entry that has the reason.
	Evidence wire.EvidenceRef

	cause error
}

// Refuse returns a refusal with what exactly was wrong.
func Refuse(reason Reason, cause error) *Refusal {
	return &Refusal{Reason: reason, cause: cause}
}

// Error implements error.
func (r *Refusal) Error() string {
	return fmt.Sprintf("no sign-in: %s: %v", r.Reason, r.cause)
}

// Unwrap returns what exactly was wrong.
func (r *Refusal) Unwrap() error { return r.cause }

// answer returns the error for the client. Where the person can do nothing about the reason, an
// administrator has to look at the connection to the IDM.
func (r *Refusal) answer() string {
	switch r.Reason {
	case ByIDM, NotAllowed, Inactive, NoArea:
		return accessDenied
	case SignInTime, CutOff:
		return loginRequired
	}
	return serverError
}

// refusedBy makes a refusal of what the directory says about a person. Other errors stay as they are.
func refusedBy(err error) error {
	for known, reason := range map[error]Reason{
		directory.ErrNotAllowed: NotAllowed, directory.ErrInactive: Inactive,
		directory.ErrNoArea: NoArea, directory.ErrUnusable: Unusable,
	} {
		if errors.Is(err, known) {
			return Refuse(reason, err)
		}
	}
	return err
}

// passes reports whether an error will be over without anybody doing something about this sign-in:
// something that K02 needs does not answer, or others change the same person all the time.
func passes(err error) bool {
	if errors.Is(err, ErrNoIDM) || errors.Is(err, directory.ErrMeanwhile) {
		return true
	}
	failure, known := problem.As(err)
	return known && (failure.Class == problem.Halted || failure.Class == problem.Unavailable)
}

// isHalt reports whether nothing could be decided or proven because of a halt.
func isHalt(err error) bool {
	failure, known := problem.As(err)
	return known && failure.Class == problem.Halted
}
