// How the stand-in for K02 signs people in at K01 (K02 LLD part 4, 3 and 4). The customer's IDM is left
// out: it always finds the visitor whom the test has named.

package trusttest

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	codeGrant     = "authorization_code"
	identityInput = "urn:ietf:params:oauth:token-type:id_token"
	identityType  = "JWT"
	requestPrefix = "urn:ietf:params:oauth:request_uri:"
	browserCookie = "__Host-k02-sign-in"
	connection    = "staff"    // the IDM that signs everybody in
	another       = "partners" // a further one, which does the same
	sessionLife   = 8 * time.Hour
	sessionIdle   = 30 * time.Minute
)

// Visitor is who comes to K02 with a browser.
type Visitor struct {
	Person wire.Pseudonym
	// Areas are those of the person in alphabetical order; none means the default one.
	Areas []wire.Area
	// Failure is the error with which K02 sends the browser back instead, such as access_denied.
	Failure string
	// Halted says that a halt stops the sign-in: the browser comes back with temporarily_unavailable and
	// the class of the error.
	Halted bool
}

// signIn is what K02 knows about a sign-in, from the pushed request to the end of the session.
type signIn struct {
	request url.Values
	browser string
	visitor Visitor
	session wire.ID
	at      time.Time
}

// token returns the claims every token of a session begins with.
func (s *signIn) token(area wire.Area) callctx.Token {
	return callctx.Token{Subject: s.visitor.Person, Area: area, AuthTime: s.at.Unix()}
}

// Visit says who signs in from now on.
func (i *Issuer) Visit(visitor Visitor) {
	if len(visitor.Areas) == 0 {
		visitor.Areas = []wire.Area{defaultArea}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.visitor = visitor
}

// Idle says how long a session goes on without another token, as if the operator had changed it. Every
// answer from now on says so; the stand-in itself ends no session for that reason.
func (i *Issuer) Idle(idle time.Duration) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.idle = idle
}

// idleSeconds returns the same as K01 reads it.
func (i *Issuer) idleSeconds() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return int(cmp.Or(i.idle, sessionIdle).Seconds())
}

// Sessions returns how many sessions of a person have not ended.
func (i *Issuer) Sessions(person wire.Pseudonym) int {
	i.mu.Lock()
	defer i.mu.Unlock()
	count := 0
	for _, each := range i.sessions {
		if each.visitor.Person == person {
			count++
		}
	}
	return count
}

// next keeps a sign-in under a new value that is good once, and returns the value.
func (i *Issuer) next(begun *signIn) string {
	value := rand.Text()
	i.mu.Lock()
	defer i.mu.Unlock()
	i.signIns[value] = begun
	return value
}

// take returns the sign-in that goes on with a value, or nil.
func (i *Issuer) take(value string) *signIn {
	i.mu.Lock()
	defer i.mu.Unlock()
	begun := i.signIns[value]
	delete(i.signIns, value)
	return begun
}

// pushAuthorization keeps the request for a sign-in.
func (i *Issuer) pushAuthorization(_ context.Context, request *server.Request) (*server.Answer, error) {
	if refused := i.failing(); refused != nil {
		return refused, nil
	}
	form, err := url.ParseQuery(string(request.Body))
	if err != nil || form.Get("client_id") != "s-"+request.Call.Caller {
		return refuse(http.StatusUnauthorized, "invalid_client"), nil
	}
	if hint := form.Get("idp_hint"); hint != "" && hint != connection && hint != another {
		return OAuth(WrongConnection()), nil
	}
	return server.JSON(http.StatusCreated, map[string]any{
		"request_uri": requestPrefix + i.next(&signIn{request: form}), "expires_in": 60,
	}), nil
}

// authorize sends the browser on. The IDM has nothing to ask, so the way leads to the callback at once.
func (i *Issuer) authorize(_ context.Context, request *server.Request) (*server.Answer, error) {
	begun := i.take(strings.TrimPrefix(request.Query.Get("request_uri"), requestPrefix))
	if begun == nil || begun.request.Get("client_id") != request.Query.Get("client_id") {
		return nowhere(), nil
	}
	begun.browser = rand.Text()
	cookie := http.Cookie{
		Name: browserCookie, Value: begun.browser, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	back := url.Values{"state": {i.next(begun)}, "code": {"of the IDM"}}
	next := i.Address + "/v1/callback/" + connection + "?" + back.Encode()
	return redirect(next).WithHeader("Set-Cookie", cookie.String()), nil
}

// callback sends the browser back to K01. It must bring the cookie of K02 and no other one.
func (i *Issuer) callback(_ context.Context, request *server.Request) (*server.Answer, error) {
	begun := i.take(request.Query.Get("state"))
	if begun == nil || request.Header.Get("Cookie") != browserCookie+"="+begun.browser {
		return nowhere(), nil
	}
	i.mu.Lock()
	begun.visitor = i.visitor
	i.mu.Unlock()
	back := url.Values{"state": {begun.request.Get("state")}, "iss": {i.Address}}
	switch {
	case begun.visitor.Halted:
		back.Set("error", unavailable)
		back.Set("error_class", string(problem.Halted))
	case begun.visitor.Failure != "":
		back.Set("error", begun.visitor.Failure)
	default:
		begun.at, begun.session = time.Now(), wire.NewID()
		back.Set("code", i.next(begun))
	}
	return redirect(begun.request.Get("redirect_uri") + "?" + back.Encode()), nil
}

// grant returns the claims of the token that a form asks for, and for a code the sign-in it ends.
func (i *Issuer) grant(form url.Values, holder string, key jose.PublicKey) (callctx.Token, *signIn, error) {
	var (
		claims   callctx.Token
		begun    *signIn
		audience = form.Get("audience")
		err      error
	)
	switch {
	case form.Get("grant_type") == codeGrant:
		audience = holder
		if begun, err = i.redeem(form, key); err == nil {
			claims = begun.token(begun.visitor.Areas[0])
		}
	case form.Get("grant_type") != exchange:
		claims.Subject, claims.Area = wire.Pseudonym("s-"+holder), wire.Area(form.Get("area"))
	case form.Get("subject_token_type") == identityInput:
		claims, err = i.resume(form)
	default:
		claims, err = i.read(form.Get("subject_token"), holder)
	}
	claims.Audience = audience
	return claims, begun, err
}

// redeem returns the sign-in that a code ends. All of the form must fit the pushed request.
func (i *Issuer) redeem(form url.Values, key jose.PublicKey) (*signIn, error) {
	begun := i.take(form.Get("code"))
	if begun == nil || begun.session == "" {
		return nil, errors.New("no such code")
	}
	hash := sha256.Sum256([]byte(form.Get("code_verifier")))
	if begun.request.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) ||
		begun.request.Get("dpop_jkt") != key.Thumbprint() ||
		begun.request.Get("client_id") != form.Get("client_id") ||
		begun.request.Get("redirect_uri") != form.Get("redirect_uri") {
		return nil, errors.New("the code belongs to another request")
	}
	return begun, nil
}

// open begins the session of a sign-in and returns its id_token (contract k02.id-token.v1).
func (i *Issuer) open(ctx context.Context, begun *signIn) (string, error) {
	payload, err := json.Marshal(map[string]any{
		"iss": i.Address, "sub": begun.visitor.Person, "aud": begun.request.Get("client_id"),
		"sid": begun.session, "nonce": begun.request.Get("nonce"), "areas": begun.visitor.Areas,
		"auth_time": begun.at.Unix(), "iat": begun.at.Unix(), "exp": begun.at.Add(sessionLife).Unix(),
	})
	if err != nil {
		return "", err
	}
	text, err := jose.SignCompact(ctx, i.signer, jose.Header{Type: identityType}, payload)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.sessions[text] = begun
	return text, err
}

// resume returns the claims of a further token for a session, whose id_token the form shows.
func (i *Issuer) resume(form url.Values) (callctx.Token, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	begun := i.sessions[form.Get("subject_token")]
	if begun == nil || slices.Contains(i.ended, begun.visitor.Person) {
		return callctx.Token{}, errors.New("the session has ended")
	}
	area := begun.visitor.Areas[0]
	if form.Has("area") {
		area = wire.Area(form.Get("area"))
	}
	if !slices.Contains(begun.visitor.Areas, area) {
		return callctx.Token{}, errors.New("not an area of the person")
	}
	return begun.token(area), nil
}

// endSession ends one session. One that has ended already is no error.
func (i *Issuer) endSession(_ context.Context, request *server.Request) (*server.Answer, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for text, each := range i.sessions {
		if string(each.session) == request.Path["session"] {
			delete(i.sessions, text)
		}
	}
	return server.Empty(http.StatusNoContent), nil
}

// clientKeys publishes a key with which K02 proves itself at the IDM.
func (i *Issuer) clientKeys(context.Context, *server.Request) (*server.Answer, error) {
	answer, err := keySet(i.signer.Public())
	return answer.WithHeader("Cache-Control", "max-age=300"), err
}

// redirect sends a browser to another address.
func redirect(address string) *server.Answer {
	return server.Empty(http.StatusFound).WithHeader("Location", address)
}

// nowhere is the page of a sign-in that cannot go on.
func nowhere() *server.Answer {
	return &server.Answer{
		Status: http.StatusBadRequest, Raw: []byte("The sign-in cannot go on here."), MediaType: "text/plain",
	}
}
