// Sessions of people: the first token for the code of a sign-in, all others for the session that began
// with it (K02 LLD part 4, 4).

package tokens

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// identityType is the type of an id_token. Verifiers of access tokens refuse it.
const identityType = "JWT"

//go:embed generated/k02.id-token.v1.json
var identityText []byte

// identityContract says what K01 expects in an id_token.
var identityContract = contract.MustLoad(identityText)

// ErrNoSession is wrapped by the reason why a code or an id_token leads to no session.
var ErrNoSession = errors.New("no session")

// Code is what a client shows to begin a session. All of it must fit the request for the sign-in.
type Code struct {
	Value    string
	Client   wire.Pseudonym
	Redirect string
	Verifier string
}

// Session is what the sign-in of a person over a client allows until it ends.
type Session struct {
	ID             wire.ID
	Person, Client wire.Pseudonym
	// Scope is what the tokens of the session are for at most.
	Scope Scope
	// SignedIn is when the person proved to the IDM who they are, Ends when the session is over at the
	// latest.
	SignedIn, Ends time.Time
	// Idle is how long the session goes on from now without another token.
	Idle time.Duration
}

// Opened is a session that has just begun, with what is known about its sign-in.
type Opened struct {
	Session

	// Class and Methods say how the person signed in, Nonce comes from the request.
	Class   string
	Methods []string
	Nonce   string
	// Assertion is the hash of what the IDM has said about the sign-in.
	Assertion wire.Hash
}

// Sessions has the sessions of people. Its errors wrap ErrNoSession when there is none.
type Sessions interface {
	// Open begins the session that a code stands for.
	Open(ctx context.Context, holder Holder, code Code) (*Opened, error)
	// Use returns a session that has not ended. It counts as used from now on.
	Use(ctx context.Context, id wire.ID) (*Session, error)
}

// identity has the claims of an id_token (contract k02.id-token.v1).
type identity struct {
	Issuer   string         `json:"iss"`
	Person   wire.Pseudonym `json:"sub"`
	Client   wire.Pseudonym `json:"aud"`
	Session  wire.ID        `json:"sid"`
	Nonce    string         `json:"nonce,omitzero"`
	Areas    []wire.Area    `json:"areas"`
	SignedIn int64          `json:"auth_time"`
	Class    string         `json:"acr,omitzero"`
	Methods  []string       `json:"amr,omitzero"`
	IssuedAt int64          `json:"iat"`
	Expires  int64          `json:"exp"`
}

// ofSession is what an answer says about a session besides its token.
type ofSession struct {
	idle time.Duration
	// begun has the claims of the id_token when the session has just begun.
	begun *identity
}

// redeem decides about the first token of a session, and returns the claims of its id_token as well.
func (i *Issuer) redeem(ctx context.Context, request Request) (callctx.Token, ofSession, error) {
	begun, err := i.settings.Sessions.Open(ctx, request.Holder, request.Code)
	switch {
	case errors.Is(err, ErrNoSession):
		return callctx.Token{}, ofSession{}, refuse(invalidGrant, BadCode, err)
	case err != nil:
		return callctx.Token{}, ofSession{}, err
	}
	claims, areas, err := i.inSession(ctx, request, begun.Session)
	if err != nil {
		return claims, ofSession{}, err
	}
	return claims, ofSession{idle: begun.Idle, begun: &identity{
		Issuer: i.settings.Address, Person: begun.Person, Client: begun.Client, Session: begun.ID,
		Nonce: begun.Nonce, Areas: areas, SignedIn: begun.SignedIn.Unix(), Class: begun.Class,
		Methods: begun.Methods, IssuedAt: claims.IssuedAt, Expires: begun.Ends.Unix(),
	}}, nil
}

// resume decides about a further token of a session, whose id_token the holder shows.
func (i *Issuer) resume(ctx context.Context, request Request) (callctx.Token, ofSession, error) {
	shown, err := i.readIdentity(ctx, request)
	if err != nil {
		return callctx.Token{}, ofSession{}, err
	}
	if err := i.settings.Audiences.permitSession(request); err != nil {
		return callctx.Token{Subject: shown.Person}, ofSession{}, err
	}
	session, err := i.settings.Sessions.Use(ctx, shown.Session)
	switch {
	case errors.Is(err, ErrNoSession):
		return callctx.Token{Subject: shown.Person}, ofSession{}, refuse(invalidGrant, Ended, err)
	case err != nil:
		return callctx.Token{}, ofSession{}, err
	}
	claims, _, err := i.inSession(ctx, request, *session)
	return claims, ofSession{idle: session.Idle}, err
}

// readIdentity returns the claims of the id_token in a request. It must be made out to the holder,
// whose certificate says who it is; so nobody can use an id_token they have found.
func (i *Issuer) readIdentity(ctx context.Context, request Request) (identity, error) {
	message, err := i.settings.Keys.VerifyCompact(ctx, request.Subject, "", jose.Expectation{
		Type: identityType, Algorithms: []jose.Algorithm{jose.MLDSA65},
	})
	if errors.Is(err, jose.ErrNoKeys) {
		return identity{}, err
	}
	if err == nil {
		err = identityContract.CheckDocument(message.Payload)
	}
	var shown identity
	if err == nil {
		err = json.Unmarshal(message.Payload, &shown)
	}
	if err == nil && (shown.Issuer != i.settings.Address || shown.Client != request.Holder.Pseudonym()) {
		err = errors.New("the id_token is made out to another unit")
	}
	if err != nil {
		return identity{}, refuse(invalidGrant, BadSubject, err)
	}
	return shown, nil
}

// inSession decides about a token of a session, and returns the areas of the person. They must still
// be allowed to use the platform. Only here somebody with several areas has a choice; from then on the
// area of a token stays.
func (i *Issuer) inSession(
	ctx context.Context, request Request, session Session,
) (callctx.Token, []wire.Area, error) {
	claims := callctx.Token{
		Subject: session.Person, Area: request.Area, AuthTime: session.SignedIn.Unix(),
	}
	person, err := i.settings.Directory.Get(ctx, session.Person)
	switch {
	case err != nil:
		return claims, nil, err
	case person == nil || person.State != directory.Active:
		return claims, nil, refuse(invalidGrant, Inactive, nil)
	case claims.Area == "" && len(person.Areas) > 0:
		claims.Area = person.Areas[0]
	}
	if !slices.Contains(person.Areas, claims.Area) {
		return claims, nil, refuse(invalidGrant, OtherArea, nil)
	}
	// Every verifier refuses a token whose sign-in was before a cut-off, so it must not be issued.
	cutoff, err := i.settings.Cutoffs.RevokedBefore(ctx, "principal", string(session.Person))
	switch {
	case err != nil:
		return claims, nil, err
	case session.SignedIn.Before(cutoff):
		return claims, nil, refuse(invalidGrant, Revoked, errors.New("cut off after the sign-in"))
	}
	scope, err := narrow(request.Scope, session.Scope)
	if err != nil {
		return claims, nil, err
	}
	claims.Scope, claims.IssuedAt = scope.String(), person.AsOf.Unix()
	claims.Expires = min(person.AsOf.Add(life).Unix(), session.Ends.Unix())
	if claims.Expires <= claims.IssuedAt {
		return claims, nil, refuse(invalidGrant, Ended, errors.New("it ends now"))
	}
	return claims, person.Areas, nil
}
