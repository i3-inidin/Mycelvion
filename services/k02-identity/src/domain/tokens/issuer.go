// The issue of tokens: whom a token is about and what it is for is decided first; then it is made,
// recorded and given out.

package tokens

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	tokenType = "at+jwt"
	// life is the longest life of a token that is not for a single step (K02 LLD 4.2).
	life = 5 * time.Minute
)

//go:embed generated/k02.access-token.v1.json
var claimsText []byte

// claimsContract says what every verifier expects in a token.
var claimsContract = contract.MustLoad(claimsText)

// Settings are what an issuer works with.
type Settings struct {
	// Address is the public address of K02, which every token names as its issuer.
	Address   string
	Services  Services
	Audiences Audiences
	Directory Directory
	Sessions  Sessions
	Records   Records
	// Signer signs with the key for access tokens; Keys and Cutoffs check the tokens K02 gets back.
	Signer  jose.Signer
	Keys    jose.Keys
	Cutoffs callctx.Cutoffs
}

// Issuer issues access tokens.
type Issuer struct {
	settings Settings
}

// NewIssuer returns an issuer.
func NewIssuer(settings Settings) *Issuer {
	return &Issuer{settings}
}

// Issue answers a request with a token. An error is a recorded Refusal, or the reason why nothing can
// be decided or recorded now.
func (i *Issuer) Issue(ctx context.Context, request Request) (*Issued, error) {
	claims, session, err := i.decide(ctx, request)
	var refusal *Refusal
	switch {
	case errors.As(err, &refusal):
		return nil, i.refuse(ctx, request, claims.Subject, refusal)
	case err != nil:
		return nil, err
	}
	return i.give(ctx, request, claims, session)
}

// Refuse records that a request gets no token, and returns the refusal.
func (i *Issuer) Refuse(ctx context.Context, request Request, refusal *Refusal) error {
	return i.refuse(ctx, request, "", refusal)
}

// refuse records a refusal with the principal, as far as it is known.
func (i *Issuer) refuse(
	ctx context.Context, request Request, principal wire.Pseudonym, refusal *Refusal,
) error {
	if principal == "" {
		principal = request.Holder.Pseudonym()
	}
	reference, err := i.settings.Records.Exchanged(ctx, Decision{
		Grant: request.Grant, Audience: request.audience(), Scope: request.Scope,
		Principal: principal, Reason: refusal.Reason,
	})
	if err != nil {
		return err
	}
	refusal.Evidence = reference
	return refusal
}

// decide returns whom a token is about, what it is for, and until when it is valid; for one of a session
// also what the answer says about that. With a refusal it returns the subject, if that is known.
func (i *Issuer) decide(ctx context.Context, request Request) (callctx.Token, ofSession, error) {
	switch {
	case request.Grant == Redeem:
		return i.redeem(ctx, request)
	case request.Grant == OwnAccount:
		claims, err := i.ownAccount(ctx, request)
		return claims, ofSession{}, err
	case request.Grant == Exchange && request.OfSession:
		return i.resume(ctx, request)
	case request.Grant == Exchange:
		claims, err := i.exchange(ctx, request)
		return claims, ofSession{}, err
	}
	return callctx.Token{}, ofSession{}, Unbuilt()
}

// ownAccount decides about a component's own token.
func (i *Issuer) ownAccount(ctx context.Context, request Request) (callctx.Token, error) {
	claims := callctx.Token{Subject: request.Holder.Pseudonym(), Area: request.Area}
	service, listed := i.settings.Services[claims.Subject]
	if !listed {
		return claims, refuse(unauthorizedClient, NotListed, nil)
	}
	if err := i.settings.Audiences.permit(request); err != nil {
		return claims, err
	}
	if claims.Area == "" {
		claims.Area = service.Areas[0]
	}
	if !slices.Contains(service.Areas, claims.Area) {
		return claims, refuse(invalidGrant, OtherArea, nil)
	}
	scope, err := narrow(request.Scope, service.Scope)
	if err != nil {
		return claims, err
	}
	now, err := i.settings.Directory.Now(ctx)
	claims.Scope, claims.IssuedAt, claims.Expires = scope.String(), now.Unix(), now.Add(life).Unix()
	return claims, err
}

// exchange decides about a token for the next component. Subject, area and time of the sign-in stay
// as they are. The component that goes on with the token does not become an actor: it does what the
// person asked for.
func (i *Issuer) exchange(ctx context.Context, request Request) (callctx.Token, error) {
	given, err := i.read(ctx, request)
	if err == nil {
		err = i.settings.Audiences.permit(request)
	}
	if err != nil {
		return given, err
	}
	now, err := i.standing(ctx, given)
	if err != nil {
		return given, err
	}
	if request.Area != "" && request.Area != given.Area {
		return given, refuse(invalidGrant, OtherArea, nil)
	}
	scope, err := narrow(request.Scope, ParseScope(given.Scope))
	if err != nil {
		return given, err
	}
	expires := min(given.Expires, now.Add(life).Unix())
	if expires <= now.Unix() {
		return given, refuse(invalidGrant, BadSubject, errors.New("expired"))
	}
	return callctx.Token{
		Subject: given.Subject, Actor: given.Actor, Area: given.Area, Scope: scope.String(),
		AuthTime: given.AuthTime, IssuedAt: now.Unix(), Expires: expires,
	}, nil
}

// read returns the token to be exchanged. It must be made out to the holder, whose certificate says
// who it is; so nobody can use a token they have found.
func (i *Issuer) read(ctx context.Context, request Request) (callctx.Token, error) {
	verifier := callctx.Verifier{
		Issuer: i.settings.Address, Audience: request.Holder.Component(),
		Keys: i.settings.Keys, Cutoffs: i.settings.Cutoffs,
	}
	given, err := verifier.VerifyText(ctx, request.Subject)
	switch {
	case errors.Is(err, callctx.ErrRevoked):
		return *given, refuse(invalidGrant, Revoked, err)
	case errors.Is(err, callctx.ErrToken):
		return callctx.Token{}, refuse(invalidGrant, BadSubject, err)
	case err != nil:
		return callctx.Token{}, err
	}
	if _, found := given.Agent(); found {
		return *given, refuse(invalidGrant, AgentSubject, nil)
	}
	return *given, nil
}

// standing checks that the subject of a token may still use the platform in the token's area, and
// returns the time at which this was true.
func (i *Issuer) standing(ctx context.Context, given callctx.Token) (time.Time, error) {
	if service, listed := i.settings.Services[given.Subject]; listed {
		if !slices.Contains(service.Areas, given.Area) {
			return time.Time{}, refuse(invalidGrant, OtherArea, nil)
		}
		return i.settings.Directory.Now(ctx)
	}
	person, err := i.settings.Directory.Get(ctx, given.Subject)
	switch {
	case err != nil:
		return time.Time{}, err
	case person == nil || person.State != directory.Active:
		return time.Time{}, refuse(invalidGrant, Inactive, nil)
	case !slices.Contains(person.Areas, given.Area):
		return time.Time{}, refuse(invalidGrant, OtherArea, nil)
	}
	return person.AsOf, nil
}

// give signs a token, records it, and only then lets it go. So no entry speaks of a token that was
// never made, and no token leaves without its entry (I-03). When a session has begun it gives the
// id_token as well.
func (i *Issuer) give(
	ctx context.Context, request Request, claims callctx.Token, session ofSession,
) (*Issued, error) {
	claims.Issuer, claims.Audience, claims.ID = i.settings.Address, request.audience(), wire.NewID()
	claims.Client = request.Holder.Pseudonym()
	claims.Confirmation = callctx.Confirmation{Thumbprint: request.Holder.Key}
	text, err := i.sign(ctx, tokenType, claimsContract, claims)
	if err != nil {
		return nil, err
	}
	issued := &Issued{
		Text: text, Scope: claims.Scope, Life: time.Duration(claims.Expires-claims.IssuedAt) * time.Second,
		Idle: session.idle,
	}
	if session.begun != nil {
		if issued.Identity, err = i.sign(ctx, identityType, identityContract, session.begun); err != nil {
			return nil, err
		}
	}
	if _, err := i.settings.Records.Exchanged(ctx, Decision{
		Grant: request.Grant, Audience: request.audience(), Scope: ParseScope(claims.Scope),
		Principal: claims.Subject, Token: &claims,
	}); err != nil {
		return nil, err
	}
	return issued, nil
}

// sign returns a token of a type with claims, if they are what its reader expects.
func (i *Issuer) sign(ctx context.Context, kind string, form *contract.Contract, claims any) (string, error) {
	payload, err := json.Marshal(claims)
	if err == nil {
		err = form.CheckDocument(payload)
	}
	if err != nil {
		return "", fmt.Errorf("claims of a new token: %w", err)
	}
	return jose.SignCompact(ctx, i.settings.Signer, jose.Header{Type: kind}, payload)
}
