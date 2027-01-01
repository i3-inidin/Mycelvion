// The access token of K02 and its offline verification (K02 LLD 4; contract k02.access-token.v1).

package callctx

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The fixed values of K02 LLD 4.
const (
	tokenType    = "at+jwt"
	tokenPurpose = "k02.access-token"
	skew         = 30 * time.Second
	maxLifetime  = 5 * time.Minute
	maxStepLife  = 3 * time.Minute
)

// ErrToken is wrapped by every reason to refuse a token or its proof.
var ErrToken = errors.New("access token refused")

// ErrRevoked is wrapped, besides ErrToken, when something the token names was revoked.
var ErrRevoked = errors.New("revoked")

// ErrUnverifiable is wrapped when a token can be neither accepted nor refused, because the keys or
// the cut-off list are not available. The component halts then (ADR-0014).
var ErrUnverifiable = errors.New("access token cannot be verified")

// ErrOverloaded is wrapped when signature and times of a token are right and its proof cannot be remembered, because
// too many calls with a proof have come in the last two minutes. Whether the token was revoked is not checked then.
var ErrOverloaded = errors.New("no place for another proof of possession")

//go:embed generated/k02.access-token.v1.json
var tokenContract []byte

var claims = contract.MustLoad(tokenContract)

// Actor is who acts for the subject (RFC 8693, 4.1).
type Actor struct {
	Subject wire.Pseudonym `json:"sub"`
	Runtime wire.ID        `json:"rt,omitzero"`
	Actor   *Actor         `json:"act,omitzero"`
}

// Step binds a token to one step of a signed task plan (ADR-0020).
type Step struct {
	Plan    wire.ID `json:"pln"`
	Number  int     `json:"n"`
	Attempt int     `json:"att"`
	Target  string  `json:"tgt,omitzero"`
	Derived int     `json:"drv,omitzero"`
}

// Token holds the claims of an access token.
type Token struct {
	Issuer       string         `json:"iss"`
	Subject      wire.Pseudonym `json:"sub"`
	Actor        *Actor         `json:"act,omitzero"`
	Instructor   wire.Pseudonym `json:"ins,omitzero"`
	Requester    string         `json:"req,omitzero"`
	Audience     string         `json:"aud"`
	Scope        string         `json:"scope"`
	Area         wire.Area      `json:"area"`
	Delegation   wire.ID        `json:"del,omitzero"`
	Step         *Step          `json:"stp,omitzero"`
	Autonomy     string         `json:"aut,omitzero"`
	Confirmation Confirmation   `json:"cnf"`
	Client       wire.Pseudonym `json:"client_id"`
	AuthTime     int64          `json:"auth_time,omitzero"`
	IssuedAt     int64          `json:"iat"`
	Expires      int64          `json:"exp"`
	ID           wire.ID        `json:"jti"`

	signed string
}

// Confirmation binds a token to a key (RFC 7800, RFC 9449).
type Confirmation struct {
	Thumbprint string `json:"jkt"`
}

// Signed returns the token as it came in, for its exchange at K02. It is worthless without the key it
// is bound to, but still never belongs into a log.
func (t *Token) Signed() string {
	return t.signed
}

// Agent returns the agent in the actor chain, if there is one.
func (t *Token) Agent() (wire.Pseudonym, bool) {
	for actor := t.Actor; actor != nil; actor = actor.Actor {
		if actor.Subject.IsAgent() {
			return actor.Subject, true
		}
	}
	return "", false
}

// Acting returns who acts for the subject: the agent, or without one the component in between, or
// nobody.
func (t *Token) Acting() wire.Pseudonym {
	if agent, found := t.Agent(); found {
		return agent
	}
	if t.Actor != nil {
		return t.Actor.Subject
	}
	return ""
}

// HasScope reports whether the token allows an action on a resource, given as in the claim.
func (t *Token) HasScope(scope string) bool {
	for entry := range strings.FieldsSeq(t.Scope) {
		if entry == scope {
			return true
		}
	}
	return false
}

// Cutoffs tells from when on tokens are invalid (K02 LLD 6.4).
type Cutoffs interface {
	// RevokedBefore returns the cut-off of something a token names, or the zero time. The kind is
	// that of the revocation list: principal, agent, runtime, delegation, area or task_plan. It
	// returns an error when the list is too old to decide.
	RevokedBefore(ctx context.Context, kind, id string) (time.Time, error)
}

// Verifier checks the token of a request for one component.
type Verifier struct {
	// Issuer is the address of the installation's K02.
	Issuer string
	// Audience is the component's own number, e.g. k09.
	Audience string
	// Keys runs a check with the verification keys of k02.access-token, which are at most five minutes old.
	Keys jose.Keys
	// Cutoffs returns what was revoked.
	Cutoffs Cutoffs
	// Proofs checks the proofs of possession.
	Proofs Proofs
	// Clock is the time source; nil means the system clock.
	Clock func() time.Time
}

// Verify returns the token of a request, or nil when the request has none.
func (v *Verifier) Verify(request *http.Request) (*Token, error) {
	values := request.Header.Values("Authorization")
	if len(values) == 0 {
		return nil, nil
	}
	text, found := strings.CutPrefix(values[0], "Bearer ")
	if !found || len(values) > 1 {
		return nil, fmt.Errorf("authorization header is not one bearer token: %w", ErrToken)
	}
	token, err := v.verifyToken(request.Context(), text)
	if err != nil {
		return nil, err
	}
	if err := v.Proofs.verify(request, text, token.Confirmation.Thumbprint, v.now()); err != nil {
		return nil, err
	}
	token.signed = text
	return token, v.checkCutoffs(request.Context(), token)
}

// VerifyText returns the token in a text that comes without a proof of its own, such as the subject
// token of an exchange at K02. Who presents it, and whether they may, is for the caller to check.
// A revoked token comes back together with ErrRevoked, so that the refusal can name whose it was.
func (v *Verifier) VerifyText(ctx context.Context, text string) (*Token, error) {
	token, err := v.verifyToken(ctx, text)
	if err != nil {
		return nil, err
	}
	token.signed = text
	return token, v.checkCutoffs(ctx, token)
}

// verifyToken checks signature, form, issuer, audience and times.
func (v *Verifier) verifyToken(ctx context.Context, text string) (*Token, error) {
	message, err := v.Keys.VerifyCompact(ctx, text, tokenPurpose, jose.Expectation{
		Type: tokenType, Algorithms: []jose.Algorithm{jose.MLDSA65},
	})
	if errors.Is(err, jose.ErrNoKeys) {
		return nil, fmt.Errorf("%w: %w", ErrUnverifiable, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrToken, err)
	}
	if err := claims.CheckDocument(message.Payload); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrToken, err)
	}
	var token Token
	if err := json.Unmarshal(message.Payload, &token); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrToken, err)
	}
	if token.Issuer != v.Issuer || token.Audience != v.Audience {
		return nil, fmt.Errorf("issuer %.200q, audience %q: %w", token.Issuer, token.Audience, ErrToken)
	}
	return &token, token.checkTimes(v.now())
}

// checkTimes checks that the token is valid now and not longer than K02 may issue it.
func (t *Token) checkTimes(now time.Time) error {
	issued, expires := time.Unix(t.IssuedAt, 0), time.Unix(t.Expires, 0)
	limit := maxLifetime
	if t.Step != nil {
		limit = maxStepLife
	}
	switch {
	case !now.Before(expires.Add(skew)):
		return fmt.Errorf("expired at %s: %w", expires.UTC().Format(time.RFC3339), ErrToken)
	case issued.After(now.Add(skew)):
		return fmt.Errorf("issued in the future: %w", ErrToken)
	case expires.Sub(issued) > limit:
		return fmt.Errorf("lifetime of %s: %w", expires.Sub(issued), ErrToken)
	}
	return nil
}

// revocable is something a token names that K02 can revoke, with the time that must not be before
// the cut-off.
type revocable struct {
	kind, id string
	since    int64
}

// revocables lists everything in the token that can be revoked. For people the sign-in counts, for
// everything else the issue of the token.
func (t *Token) revocables() []revocable {
	signedIn := t.IssuedAt
	if t.AuthTime != 0 {
		signedIn = min(signedIn, t.AuthTime)
	}
	list := []revocable{
		{"principal", string(t.Subject), signedIn},
		{"principal", string(t.Instructor), signedIn},
		{"area", string(t.Area), t.IssuedAt},
		{"delegation", string(t.Delegation), t.IssuedAt},
	}
	if t.Step != nil {
		list = append(list, revocable{"task_plan", string(t.Step.Plan), t.IssuedAt})
	}
	for actor := t.Actor; actor != nil; actor = actor.Actor {
		kind := "principal"
		if actor.Subject.IsAgent() {
			kind = "agent"
		}
		list = append(list,
			revocable{kind, string(actor.Subject), t.IssuedAt},
			revocable{"runtime", string(actor.Runtime), t.IssuedAt})
	}
	return list
}

// checkCutoffs refuses a token when something it names was revoked after it was issued, or after the
// sign-in it goes back to.
func (v *Verifier) checkCutoffs(ctx context.Context, token *Token) error {
	for _, each := range token.revocables() {
		if each.id == "" {
			continue
		}
		cutoff, err := v.Cutoffs.RevokedBefore(ctx, each.kind, each.id)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrUnverifiable, err)
		}
		if !cutoff.IsZero() && time.Unix(each.since, 0).Before(cutoff) {
			return fmt.Errorf("the token's %s: %w: %w", each.kind, ErrRevoked, ErrToken)
		}
	}
	return nil
}

// now returns the current time.
func (v *Verifier) now() time.Time {
	if v.Clock != nil {
		return v.Clock()
	}
	return time.Now()
}
