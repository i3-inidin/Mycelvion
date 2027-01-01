// K02 as the OpenID provider of K01: from the request of a client to the IDM (K02 LLD part 4, 3).

package signin

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	// RequestLife is how long a pushed request waits for the browser, codeLife a code for the client.
	RequestLife = time.Minute
	codeLife    = time.Minute
	// AttemptLife is how long a person may take at the IDM.
	AttemptLife = 10 * time.Minute

	// requestPrefix begins every request_uri (RFC 9126, 2.2).
	requestPrefix = "urn:ietf:params:oauth:request_uri:"
	// tolerance is how far the clocks of K02 and an IDM may be apart (K02 LLD 8).
	tolerance = 30 * time.Second
)

// ErrStale says that a value from a browser leads to nothing: it was used already, it has expired, or
// it never existed.
var ErrStale = errors.New("the sign-in was used already, has expired or never existed")

// Directory decides who may use the platform.
type Directory interface {
	// SignIn takes over what the IDM says about somebody who has just signed in there. With one of
	// the directory's errors it returns the person as well, if they are known. Unnamed says that it could
	// not take over the names, because their key is halted.
	SignIn(ctx context.Context, seen directory.Observation) (person *directory.Person, unnamed bool, err error)
}

// Kind says what a value in a browser stands for.
type Kind string

// The kinds of values.
const (
	// ForRequest is a request_uri, ForAttempt a state for the IDM, ForCode a code for the client.
	ForRequest Kind = "request"
	ForAttempt Kind = "attempt"
	ForCode    Kind = "code"
)

// Ticket is a random value that a browser carries, and what K02 has to know when it comes back.
type Ticket struct {
	Kind    Kind
	Value   string
	Content any
	Life    time.Duration
}

// Tickets keeps what belongs to the values in browsers.
type Tickets interface {
	Put(ctx context.Context, ticket Ticket) error
	// Take reads the content that belongs to a value and removes it, so that a value is good once. It
	// returns false when nothing belongs to the value any more.
	Take(ctx context.Context, kind Kind, value string, content any) (bool, error)
}

// Outcome is what the evidence chain gets to know about a sign-in.
type Outcome struct {
	Connection string
	// Principal is the person or, as long as nobody knows who that is, the client.
	Principal wire.Pseudonym
	// Reason is empty when the person was signed in.
	Reason Reason
	// Unnamed says that the names may be old ones, because their key is halted.
	Unnamed bool
}

// Records takes every outcome before it has an effect.
type Records interface {
	SignedIn(ctx context.Context, outcome Outcome) (wire.EvidenceRef, error)
}

// Settings are what a provider works with.
type Settings struct {
	// Address is the public address of K02, which every answer names as its issuer.
	Address string
	Clients Clients
	// Connections are the IDMs over which people sign in; the first one counts when a client names none.
	Connections []IDM
	Directory   Directory
	Tickets     Tickets
	Records     Records
}

// Provider leads people through their IDM and back to the client.
type Provider struct {
	settings Settings
	troubles troubles
}

// NewProvider returns a provider.
func NewProvider(settings Settings) *Provider {
	return &Provider{settings: settings, troubles: troubles{last: map[string]trouble{}}}
}

// Step is where the browser of a person goes next.
type Step struct {
	Address string
	// Run is the run of the sign-in; the call of the browser has another one. Connection is the ID of
	// the IDM.
	Run        wire.ID
	Connection string
	// Failure says why the browser goes back to the client without a code. It is a Refusal, or
	// something that will pass.
	Failure error
	// Unnamed says that the names of the person may be old ones, because their key is halted.
	Unnamed bool
}

// pushed is a request with the run it belongs to.
type pushed struct {
	Request Request       `json:"request"`
	Purpose string        `json:"purpose"`
	Run     wire.ID       `json:"run"`
	Trace   callctx.Trace `json:"trace"`
}

// follow returns the context of the run of the request, for what the browser causes later.
func (p pushed) follow(ctx context.Context) (context.Context, context.CancelFunc) {
	return callctx.With(ctx, callctx.Call{Purpose: p.Purpose, Run: p.Run, Trace: p.Trace})
}

// Push keeps the request of the unit with the given name in its certificate. It returns the
// request_uri with which the browser of the person refers to it. An error can be a Fault.
func (p *Provider) Push(ctx context.Context, name string, request Request) (string, error) {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return "", errors.New("a sign-in belongs to a run")
	}
	request, err := p.settings.Clients.admit(name, request)
	if err != nil {
		return "", err
	}
	if len(p.settings.Connections) == 0 {
		return "", fmt.Errorf("%w: the configuration has none for a sign-in", ErrNoIDM)
	}
	if request.Connection == "" {
		request.Connection = p.settings.Connections[0].ID()
	}
	if _, err := p.connection(request.Connection); err != nil {
		return "", &Fault{"invalid_request", fmt.Errorf("%w: %w", ErrUnknownIDM, err)}
	}
	value := rand.Text()
	return requestPrefix + value, p.settings.Tickets.Put(ctx, Ticket{
		Kind: ForRequest, Value: value, Life: RequestLife,
		Content: pushed{Request: request, Purpose: call.Purpose, Run: call.Run, Trace: call.Trace},
	})
}

// connection returns the IDM with an ID. The configuration may have changed since a client named it.
func (p *Provider) connection(id string) (IDM, error) {
	index := slices.IndexFunc(p.settings.Connections, func(one IDM) bool { return one.ID() == id })
	if index < 0 {
		return nil, fmt.Errorf("%w: the configuration has no sign-in over %.40q", ErrNoIDM, id)
	}
	return p.settings.Connections[index], nil
}

// begun is a sign-in at the IDM that K02 waits for.
type begun struct {
	pushed

	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	// Browser is the hash of the value by which K02 recognises the browser.
	Browser wire.Hash `json:"browser"`
	Started time.Time `json:"started"`
}

// attempt returns what the IDM is asked for.
func (b begun) attempt(state string) Attempt {
	return Attempt{
		State: state, Nonce: b.Nonce, Verifier: b.Verifier,
		Again: b.Request.Again, MaxAge: time.Duration(b.Request.MaxAge) * time.Second,
	}
}

// Begin takes a pushed request and returns the way to the IDM. The value browser is what K02 has set
// in the browser, so that nobody else can go on with this sign-in.
func (p *Provider) Begin(ctx context.Context, client wire.Pseudonym, uri, browser string) (*Step, error) {
	var asked pushed
	value, _ := strings.CutPrefix(uri, requestPrefix)
	found, err := p.settings.Tickets.Take(ctx, ForRequest, value, &asked)
	switch {
	case err != nil:
		return nil, err
	case !found || asked.Request.Client != client:
		return nil, ErrStale
	}
	ctx, cancel := asked.follow(ctx)
	defer cancel()
	attempt := begun{
		pushed: asked, Nonce: rand.Text(), Verifier: rand.Text() + rand.Text(),
		Browser: wire.SHA256([]byte(browser)), Started: time.Now(),
	}
	state, step := rand.Text(), &Step{Run: asked.Run, Connection: asked.Request.Connection}
	there, err := p.connection(step.Connection)
	if err == nil {
		step.Address, err = there.Begin(attempt.attempt(state))
	}
	if err == nil {
		err = p.settings.Tickets.Put(ctx, Ticket{
			Kind: ForAttempt, Value: state, Content: attempt, Life: AttemptLife,
		})
	}
	if err != nil {
		return p.end(step, asked.Request, err)
	}
	return step, nil
}

// end sends the browser back to the client without a code, if the client can do something about the
// error. A defect stays an error: somebody has to look at it.
func (p *Provider) end(step *Step, request Request, err error) (*Step, error) {
	answer := url.Values{"error": {unavailable}}
	var refusal *Refusal
	switch {
	case errors.As(err, &refusal):
		answer.Set("error", refusal.answer())
	case errors.Is(err, ErrNotAccepted):
		answer.Set("error", serverError) // trying again does not help, an administrator has to look at the connection
	case !passes(err):
		return nil, err
	case isHalt(err):
		answer.Set(errorClass, string(problem.Halted))
	}
	step.Address, step.Failure = p.back(request, answer), err
	return step, nil
}

// back returns the address of the client with an answer (RFC 6749, 4.1.2; RFC 9207).
func (p *Provider) back(request Request, answer url.Values) string {
	answer.Set("state", request.State)
	answer.Set("iss", p.settings.Address)
	separator := "?"
	if strings.Contains(request.Redirect, "?") {
		separator = "&"
	}
	return request.Redirect + separator + answer.Encode()
}
