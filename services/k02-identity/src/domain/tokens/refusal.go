// Refusals: the holder gets an error of OAuth that does not say what exactly was wrong; the reason is
// for the evidence chain and the log (K02 LLD 5.4 and 9).

package tokens

import (
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The errors of OAuth (RFC 6749, 5.2; RFC 8693, 2.2.2; RFC 9449, 5).
const (
	invalidGrant       = "invalid_grant"
	invalidScope       = "invalid_scope"
	invalidTarget      = "invalid_target"
	invalidProof       = "invalid_dpop_proof"
	unauthorizedClient = "unauthorized_client"
	unsupportedGrant   = "unsupported_grant_type"
)

// Reason says what was wrong. The names are listed in K02 LLD 5.4.
type Reason string

// The reasons.
const (
	BadProof      Reason = "proof"
	NotListed     Reason = "not_listed"
	OtherAudience Reason = "audience"
	BadCode       Reason = "code"
	Ended         Reason = "session"
	BadSubject    Reason = "subject_token"
	Revoked       Reason = "revoked"
	AgentSubject  Reason = "agent"
	Inactive      Reason = "inactive"
	OtherArea     Reason = "area"
	WiderScope    Reason = "scope"
	NotBuilt      Reason = "not_built"
)

// Refusal is the answer to a request that gets no token.
type Refusal struct {
	// Answer is the error of OAuth for the holder.
	Answer string
	Reason Reason
	// Evidence is the entry that has the reason.
	Evidence wire.EvidenceRef

	cause error
}

// Error implements error. The text is for the log.
func (r *Refusal) Error() string {
	if r.cause == nil {
		return "no token: " + string(r.Reason)
	}
	return fmt.Sprintf("no token: %s: %v", r.Reason, r.cause)
}

// Unwrap returns the cause.
func (r *Refusal) Unwrap() error {
	return r.cause
}

// refuse returns a refusal that is not yet recorded.
func refuse(answer string, reason Reason, cause error) *Refusal {
	return &Refusal{Answer: answer, Reason: reason, cause: cause}
}

// WithoutProof returns the refusal of a request that does not prove the possession of a key.
func WithoutProof(cause error) *Refusal {
	return refuse(invalidProof, BadProof, cause)
}

// Unbuilt returns the refusal of a request for something that K02 will do at a later stage.
func Unbuilt() *Refusal {
	return refuse(unsupportedGrant, NotBuilt, nil)
}
