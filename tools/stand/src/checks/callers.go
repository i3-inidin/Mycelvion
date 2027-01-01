// The stand as other components and as the people behind them. People sign in over their browser, and the
// stand calls the units for them as K01 does (K02 LLD part 4). It stops doing so when K01 has a door for
// people.

package checks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	// entrance is the component that people come in by. For their sessions the stand plays a unit of its own, and
	// clientID is the name of that one at K02.
	entrance = "k01"
	clientID = "s-" + containers.Entrance

	identityContract = "k02.identity.v1"
	platformAddress  = "https://" + outside.PlatformHost

	formType     = "application/x-www-form-urlencoded"
	codeGrant    = "authorization_code"
	furtherGrant = "urn:ietf:params:oauth:grant-type:token-exchange"
	sessionType  = "urn:ietf:params:oauth:token-type:id_token"
	accessType   = "urn:ietf:params:oauth:token-type:access_token"
)

// callers calls the units of a running stand.
type callers struct {
	stand *containers.Stand
	units *installation.Installation
	// single says that every call is made one time only, whatever the unit answers.
	single bool
	// patience is how long an answer may take, if that is not the usual time.
	patience time.Duration
}

// client returns a client for a contract that shows the certificate of a workload. Without tokens it calls
// for nobody but the workload.
func (c callers) client(ctx context.Context, as, name string, tokens client.Tokens) (*client.Client, error) {
	return c.clientOf(ctx, as, c.units.Provider(name), c.units.Contract(name), tokens)
}

// clientOf lets the stand act as a caller of one unit, which may be one of several with the same contract.
func (c callers) clientOf(
	ctx context.Context, as, provider string, provided *contract.Contract, tokens client.Tokens,
) (*client.Client, error) {
	own, err := c.stand.Identity(ctx, as)
	if err != nil {
		return nil, err
	}
	component, _, _ := strings.Cut(as, "-")
	var way http.RoundTripper = own.Transport(provider)
	if c.single {
		way = once{way}
	}
	return client.New(client.Provider{
		Workload: provider, Address: c.stand.Address(provider), Contract: provided, Timeout: c.patience,
	}, way, problem.Shared(component), tokens), nil
}

// holder is a component at the token endpoint of K02, with the key to which its tokens are bound.
type holder struct {
	key     *jose.LocalSigner
	calls   *client.Client
	address string
}

// holder returns a component that has no token yet.
func (c callers) holder(ctx context.Context, as string) (*holder, error) {
	key, keyErr := jose.GenerateLocalSigner()
	calls, callsErr := c.client(ctx, as, identityContract, nil)
	if err := errors.Join(keyErr, callsErr); err != nil {
		return nil, err
	}
	return &holder{key, calls, c.stand.Address(c.units.Provider(identityContract))}, nil
}

// person is somebody who has signed in over the entrance of the stand, which keeps the id_token of the session. It
// implements client.Tokens.
type person struct {
	*holder
	// name is the one at the identity provider.
	name    string
	id      wire.Pseudonym
	session string
	// visit is the name of the session at K02.
	visit wire.ID
}

// signIn takes somebody through the sign-in at the customer's identity provider. All of it belongs to the
// run of the context.
func (c callers) signIn(ctx context.Context, name string) (*person, error) {
	at, err := c.holder(ctx, containers.Entrance)
	if err != nil {
		return nil, err
	}
	verifier, state := rand.Text()+rand.Text(), rand.Text()
	challenge := sha256.Sum256([]byte(verifier))
	var pushed struct {
		Request string `json:"request_uri"`
	}
	_, err = at.calls.Call(ctx, "pushAuthorization", client.Input{MediaType: formType, Raw: []byte(url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {outside.Home}, "scope": {"openid"},
		"state": {state}, "nonce": {rand.Text()}, "dpop_jkt": {at.key.Public().Thumbprint()},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}.Encode())}, &pushed)
	if err != nil {
		return nil, err
	}
	code, err := c.visit(ctx, name, pushed.Request, state)
	if err != nil {
		return nil, fmt.Errorf("the sign-in of %s: %w", name, err)
	}
	_, session, err := at.ask(ctx, url.Values{
		"grant_type": {codeGrant}, "client_id": {clientID}, "redirect_uri": {outside.Home},
		"code": {code}, "code_verifier": {verifier},
	})
	if err != nil {
		return nil, err
	}
	about, err := claimsOf(session)
	return &person{at, name, about.Subject, session, about.Session}, err
}

// uncoded is what the browser brings back to K01 instead of a code.
type uncoded string

// Error implements error.
func (u uncoded) Error() string {
	return fmt.Sprintf("K01 gets no code from the browser, but the error %q", string(u))
}

// visit lets the browser of a person go through a sign-in and returns the code that it brings back.
func (c callers) visit(ctx context.Context, name, request, state string) (string, error) {
	way, wayErr := c.stand.Way()
	people, peopleErr := c.stand.People()
	if err := errors.Join(wayErr, peopleErr); err != nil {
		return "", err
	}
	defer way.CloseIdleConnections()
	browser, err := outside.NewBrowser(way, outside.Home)
	if err != nil {
		return "", err
	}
	reached, err := browser.Open(ctx, platformAddress+"/v1/authorize?"+
		url.Values{"client_id": {clientID}, "request_uri": {request}}.Encode())
	if err == nil && reached == nil {
		reached, err = browser.Login(ctx, name, people[name])
	}
	switch {
	case err != nil:
		return "", err
	case reached == nil:
		return "", fmt.Errorf("the browser does not get to K01, but to this page:\n%s", browser.Page())
	}
	answer := reached.Query()
	if answer.Get("code") == "" || answer.Get("state") != state || answer.Get("iss") != platformAddress {
		return "", uncoded(answer.Get("error"))
	}
	return answer.Get("code"), nil
}

// ask sends a form to the token endpoint with a proof of the key. It returns the access token, and the
// id_token if K02 gives one.
func (h *holder) ask(ctx context.Context, form url.Values) (access, session string, err error) {
	proof, err := http.NewRequestWithContext(ctx, http.MethodPost, h.address+"/v1/token", http.NoBody)
	if err != nil {
		return "", "", err
	}
	if err := callctx.Prove(ctx, proof, h.key); err != nil {
		return "", "", err
	}
	name := http.CanonicalHeaderKey(callctx.HeaderProof)
	var answer struct {
		Access  string `json:"access_token"`
		Session string `json:"id_token"`
	}
	_, err = h.calls.Call(ctx, "token", client.Input{
		Header: http.Header{name: {proof.Header.Get(name)}}, MediaType: formType, Raw: []byte(form.Encode()),
	}, &answer)
	return answer.Access, answer.Session, err
}

// Token implements client.Tokens: every call gets a token of its own.
func (p *person) Token(ctx context.Context, _ callctx.Call, audience string) (string, *jose.LocalSigner, error) {
	token, _, err := p.ask(ctx, url.Values{
		"grant_type": {furtherGrant}, "audience": {audience},
		"subject_token": {p.session}, "subject_token_type": {sessionType},
	})
	return token, p.key, err
}

// behind returns a context whose calls are for the person.
func (p *person) behind(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Token = &callctx.Token{Subject: p.id}
	return callctx.With(ctx, call)
}

// claims are what an id_token says: whom it is about, and which session it stands for.
type claims struct {
	Subject wire.Pseudonym `json:"sub"`
	Session wire.ID        `json:"sid"`
}

// claimsOf reads an id_token. The stand believes it without a look at the signature, because it comes
// straight from K02.
func claimsOf(token string) (about claims, err error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return claims{}, fmt.Errorf("K02 gives an id_token with %d parts", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims{}, fmt.Errorf("read an id_token: %w", err)
	}
	if err := json.Unmarshal(payload, &about); err != nil {
		return claims{}, fmt.Errorf("read an id_token: %w", err)
	}
	return about, nil
}
