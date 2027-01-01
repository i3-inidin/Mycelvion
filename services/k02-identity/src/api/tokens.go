// The token endpoint and the keys that others verify with (K02 LLD 4 and 5; operations token, jwks
// and clientKeys).

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

const (
	issuedType   = "urn:ietf:params:oauth:token-type:access_token"
	identityType = "urn:ietf:params:oauth:token-type:id_token"
	keySetType   = "application/jwk-set+json"
	// keysAge is how long a verifier may use the keys without asking again (K02 LLD 4.3).
	keysAge = "max-age=300"
)

// grants has the grants of OAuth by the names they have in the evidence chain.
var grants = map[string]string{
	"client_credentials":                              tokens.OwnAccount,
	"urn:ietf:params:oauth:grant-type:token-exchange": tokens.Exchange,
	"authorization_code":                              tokens.Redeem,
}

// laterFields are the fields of an exchange that belong to agents and to components in between.
var laterFields = []string{"actor_token", "plan_step", "retry_of"}

// Keys returns the verification keys of one purpose.
type Keys func(ctx context.Context) (jose.KeySet, error)

// Tokens returns the handlers of the token service.
func Tokens(issuer *tokens.Issuer, keys Keys) server.Handlers {
	endpoint := &tokenEndpoint{issuer: issuer}
	return server.Handlers{"token": endpoint.token, "jwks": keys.publish}
}

// ClientKeys returns the handler of the keys by which the customer's IDM recognises K02.
func ClientKeys(keys Keys) server.Handlers {
	return server.Handlers{"clientKeys": keys.publish}
}

// publish answers jwks and clientKeys.
func (k Keys) publish(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	set, err := k(ctx)
	if err != nil {
		return nil, err
	}
	answer := &server.Answer{Status: http.StatusOK, Body: set, MediaType: keySetType}
	return answer.WithHeader("Cache-Control", keysAge), nil
}

// tokenEndpoint answers token.
type tokenEndpoint struct {
	issuer *tokens.Issuer
	proofs callctx.Proofs
}

// token gives a component a token. The component is known by its certificate; the token is bound to
// the key of its proof.
func (e *tokenEndpoint) token(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if request.Call.Caller == "" {
		return oauthError(http.StatusUnauthorized, "invalid_client", nil), nil
	}
	form, err := url.ParseQuery(string(request.Body))
	if err != nil {
		return nil, fmt.Errorf("read a form that matches the contract: %w", err)
	}
	wanted := tokens.Request{
		Grant: grants[form.Get("grant_type")], Holder: tokens.Holder{Name: request.Call.Caller},
		Audience: form.Get("audience"), Scope: tokens.ParseScope(form.Get("scope")),
		Area: wire.Area(form.Get("area")), Subject: form.Get("subject_token"),
		OfSession: form.Get("subject_token_type") == identityType,
		Code: tokens.Code{
			Value: form.Get("code"), Client: wire.Pseudonym(form.Get("client_id")),
			Redirect: form.Get("redirect_uri"), Verifier: form.Get("code_verifier"),
		},
	}
	key, err := e.proofs.Key(request.Original, time.Now())
	if errors.Is(err, callctx.ErrOverloaded) {
		return nil, Catalogue.New("unavailable.overloaded", problem.WithCause(err))
	}
	if err != nil {
		return nil, denied(e.issuer.Refuse(ctx, wanted, tokens.WithoutProof(err)))
	}
	wanted.Holder.Key = key.Thumbprint()
	if isLater(form) {
		return nil, denied(e.issuer.Refuse(ctx, wanted, tokens.Unbuilt()))
	}
	issued, err := e.issuer.Issue(ctx, wanted)
	if err != nil {
		return nil, denied(err)
	}
	return server.JSON(http.StatusOK, tokenResponse{
		Token: issued.Text, Kind: "DPoP", Life: int(issued.Life.Seconds()), Issued: issuedType,
		Scope: issued.Scope, Identity: issued.Identity, Idle: int(issued.Idle.Seconds()),
	}), nil
}

// tokenResponse is TokenResponse in the contract.
type tokenResponse struct {
	Token    string `json:"access_token"`
	Kind     string `json:"token_type"`
	Life     int    `json:"expires_in"`
	Issued   string `json:"issued_token_type"`
	Scope    string `json:"scope"`
	Identity string `json:"id_token,omitzero"`
	Idle     int    `json:"session_idle,omitzero"`
}

// isLater reports whether a request needs something that K02 does not do yet: a subject that is no
// token of K02, an agent, or a component in between.
func isLater(form url.Values) bool {
	for _, field := range laterFields {
		if form.Has(field) {
			return true
		}
	}
	kind := form.Get("subject_token_type")
	return form.Has("subject_token") && kind != issuedType && kind != identityType
}

// denied makes a problem of a refusal, so that the log has its reason. Other errors stay as they are.
func denied(err error) error {
	var refusal *tokens.Refusal
	if errors.As(err, &refusal) {
		return Catalogue.New("forbidden.denied", problem.WithCause(refusal), problem.WithEvidence(refusal.Evidence))
	}
	return err
}

// OAuth gives the errors of the operations for clients the form of RFC 6749, 5.2, with the problem as a
// further field. An error inside K02 has no such form and stays a problem.
func OAuth(failure *problem.Problem) *server.Answer { return inOAuth(failure, failure) }

// Stranger is OAuth for a caller without a certificate, who gets no problem: it would tell them what K02
// expects, and how busy it is.
func Stranger(failure *problem.Problem) *server.Answer { return inOAuth(failure, nil) }

// inOAuth returns the error of OAuth for a failure, with the problem that the caller may see.
func inOAuth(failure, shown *problem.Problem) *server.Answer {
	var refusal *tokens.Refusal
	var fault *signin.Fault
	switch {
	case errors.As(failure, &refusal):
		return oauthError(http.StatusBadRequest, refusal.Answer, shown)
	case errors.As(failure, &fault) && fault.Answer == signin.InvalidClient:
		return oauthError(http.StatusUnauthorized, fault.Answer, shown)
	case errors.As(failure, &fault):
		return oauthError(http.StatusBadRequest, fault.Answer, shown)
	case failure.Class == problem.Invalid:
		return oauthError(http.StatusBadRequest, "invalid_request", shown)
	case failure.Class == problem.Halted, failure.Class == problem.Unavailable:
		return oauthError(http.StatusServiceUnavailable, "temporarily_unavailable", shown)
	}
	return nil
}

// oauthError is OAuthError in the contract. It does not say what exactly was wrong.
func oauthError(status int, name string, shown *problem.Problem) *server.Answer {
	return server.JSON(status, struct {
		Name    string           `json:"error"`
		Problem *problem.Problem `json:"problem,omitzero"`
	}{name, shown})
}
