// Package signin holds the rules for the sign-in of people (K02 LLD part 4). The customer's IDM says who
// somebody is; this package says what K02 asks it and what K02 takes from the answer.
package signin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// IDM is a connection to an IDM of the customer over which people sign in.
type IDM interface {
	// ID names the connection in the configuration, in logs and in the evidence chain.
	ID() string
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
	// Assertion is the hash of what the IDM has signed. It proves the sign-in later; K02 never keeps what
	// is behind it.
	Assertion wire.Hash
}

// ErrNoIDM says that an IDM cannot be asked at the moment. Nobody can sign in there; nothing is wrong
// with the person.
var ErrNoIDM = errors.New("the IDM does not answer as it should")

// ErrNotAccepted says that an IDM answers, but does not accept K02 as its client. Usually every sign-in fails until an
// administrator of the IDM has corrected the entry for K02. After an emergency rotation of K02's key for IDMs it ends
// by itself, as soon as the IDM reads the new key.
var ErrNotAccepted = fmt.Errorf("%w: it does not accept K02 as its client", ErrNoIDM)

// ErrUnknownIDM says that a request names a connection that the configuration does not have. Usually a person has
// followed a wrong link.
var ErrUnknownIDM = errors.New("no such connection")
