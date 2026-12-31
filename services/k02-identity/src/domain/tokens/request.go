// Package tokens decides who gets which access token (K02 LLD 4 and 5). A component gets one on its
// own account when the configuration lists it, and one for the person behind a call when it was
// called with that person's token. Rights never grow on the way, and every decision is in the
// evidence chain before its result leaves.
package tokens

import (
	"context"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// The grants by the names they have in the evidence chain.
const (
	// OwnAccount is a token for a component itself (RFC 6749, 4.4).
	OwnAccount = "client_credentials"
	// Exchange is a token for the next component on behalf of the same person (RFC 8693).
	Exchange = "token_exchange"
	// Redeem is the first token of a session for the code of a sign-in (RFC 6749, 4.1.3).
	Redeem = "authorization_code"
)

// Holder is the component that asks for a token and will hold it.
type Holder struct {
	// Name is the one in its certificate, e.g. k09 or k09-sharepoint.
	Name string
	// Key is the thumbprint of the key that the token will be bound to.
	Key string
}

// Component returns the holder's number, e.g. k09 for k09-sharepoint. Tokens are made out to it.
func (h Holder) Component() string {
	number, _, _ := strings.Cut(h.Name, "-")
	return number
}

// Pseudonym returns the holder's name in tokens and in the evidence chain (K02 LLD 3.1).
func (h Holder) Pseudonym() wire.Pseudonym {
	return pseudonymOf(h.Name)
}

// Request is what a holder asks for.
type Request struct {
	Grant  string
	Holder Holder
	// Audience is empty when the holder redeems a code: the first token is for the holder itself.
	Audience string
	// Scope and Area are empty when the holder leaves them to K02.
	Scope Scope
	Area  wire.Area
	// Subject is the token to be exchanged: an access token or, when OfSession is set, the id_token of
	// a session.
	Subject   string
	OfSession bool
	// Code begins a session.
	Code Code
}

// audience returns the component that the token is for.
func (r Request) audience() string {
	if r.Grant == Redeem {
		return r.Holder.Component()
	}
	return r.Audience
}

// Issued is a new token with what its holder has to know about it.
type Issued struct {
	Text  string
	Scope string
	Life  time.Duration
	// Idle is how long its session goes on without another token; zero when it belongs to none.
	Idle time.Duration
	// Identity is the id_token when a session has begun.
	Identity string
}

// Decision is what the evidence chain gets to know about a request.
type Decision struct {
	Grant, Audience string
	Scope           Scope
	// Principal is whom the token is about, or who asked when that is not known.
	Principal wire.Pseudonym
	// Token is what was issued. Without one the request was refused for the reason.
	Token  *callctx.Token
	Reason Reason
}

// Directory knows the people. Its clock is the one of all tokens and cut-offs (K02 LLD 6.4).
type Directory interface {
	// Get returns nil when there is no such person.
	Get(ctx context.Context, pseudonym wire.Pseudonym) (*directory.Person, error)
	Now(ctx context.Context) (time.Time, error)
}

// Records takes every decision before it has an effect.
type Records interface {
	Exchanged(ctx context.Context, decision Decision) (wire.EvidenceRef, error)
}
