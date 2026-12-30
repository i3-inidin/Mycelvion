// Package signin holds the rules for the sign-in of people (K02 LLD part 4). The customer's IDM says who
// somebody is; this package says what K02 asks it and what K02 takes from the answer.
package signin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// IDM is a connection to an IDM of the customer over which people sign in.
type IDM interface {
	// Begin returns the address at the IDM at which a person signs in.
	Begin(attempt Attempt) (string, error)
	// Complete returns what the IDM says about the person who comes back from it. It returns
	// a Refusal when the answer is not good enough, and ErrNoIDM when the IDM cannot be asked.
	Complete(ctx context.Context, attempt Attempt, answer Answer) (*Statement, error)
}

// Attempt is one sign-in at an IDM. Its random values tie the answer of the IDM to it.
type Attempt struct {
	State, Nonce string
	// Verifier proves that whoever redeems the code of the IDM is who asked for it (RFC 7636).
	Verifier string
	// Again asks the person for a new sign-in even if the IDM still knows them.
	Again bool
	// MaxAge is how long ago the person may have signed in at the IDM; zero leaves it to the IDM.
	MaxAge time.Duration
}

// Answer is what the browser of a person brings back from the IDM.
type Answer struct {
	Code string
	// Issuer says which IDM answers, if the IDM tells (RFC 9207).
	Issuer string
	// Error is why the IDM gives no code.
	Error string
}

// Statement is what an IDM says about a person who has signed in there. Everything in it is checked.
type Statement struct {
	Subject directory.Subject
	Names   directory.Names
	// Groups are the immutable identifiers of all groups of the person.
	Groups []string
	// SignedIn is when the person proved to the IDM who they are.
	SignedIn time.Time
	// Class and Methods say how, if the IDM tells (claims acr and amr).
	Class   string
	Methods []string
}

// ErrNoIDM says that an IDM cannot be asked at the moment. Nobody can sign in there; nothing is wrong
// with the person.
var ErrNoIDM = errors.New("the IDM does not answer as it should")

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
	// SignInTime says that the IDM does not tell when the person signed in, or that it is too long ago.
	SignInTime Reason = "sign_in_time"
	// NoSubject says that the IDM does not tell who the person is in a way that never changes.
	NoSubject Reason = "subject"
	// BadGroups says that the IDM does not tell all groups of the person.
	BadGroups Reason = "groups"
)

// Refusal says that nobody was signed in, and why.
type Refusal struct {
	Reason Reason
	cause  error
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
