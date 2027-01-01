// The way back from the IDM: who came, whether they may use the platform, and the code for the client
// (K02 LLD part 4, 3).

package signin

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// Grant is what a code stands for: who has signed in, and who may redeem it.
type Grant struct {
	Person wire.Pseudonym `json:"person"`
	// SignedIn is when the person proved to the IDM who they are; Class and Methods say how, and Assertion
	// is the hash of what the IDM has said.
	SignedIn  time.Time `json:"signed_in"`
	Class     string    `json:"class"`
	Methods   []string  `json:"methods"`
	Assertion wire.Hash `json:"assertion,omitzero"`
	// The rest is from the request.
	Client    wire.Pseudonym `json:"client"`
	Redirect  string         `json:"redirect"`
	Nonce     string         `json:"nonce"`
	Scope     tokens.Scope   `json:"scope"`
	Challenge string         `json:"challenge"`
	Key       string         `json:"key"`
}

// Return is what a browser brings back from an IDM.
type Return struct {
	// Connection is the ID of the IDM whose address K02 was called at.
	Connection string
	State      string
	// Browser is the value that Begin got.
	Browser string
	Answer  Answer
}

// Finish takes the answer of an IDM and returns the way to the client: with a code when the person is
// signed in, and with an error when not. Before the browser goes on, the outcome is in the evidence
// chain (I-03). An error is a Refusal when the browser has not begun the sign-in.
func (p *Provider) Finish(ctx context.Context, back Return) (*Step, error) {
	var attempt begun
	found, err := p.settings.Tickets.Take(ctx, ForAttempt, back.State, &attempt)
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, ErrStale
	}
	ctx, cancel := attempt.follow(ctx)
	defer cancel()
	request := attempt.Request
	if attempt.Browser != wire.SHA256([]byte(back.Browser)) {
		// The client that began this belongs to somebody else, so this browser does not go there.
		stranger := Outcome{Connection: request.Connection, Principal: request.Client}
		return nil, p.refuse(ctx, stranger, Refuse(OtherBrowser, errors.New("no cookie, or another one")))
	}
	step := &Step{Run: attempt.Run, Connection: request.Connection}
	granted, err := p.identify(ctx, attempt, back, step)
	outcome := Outcome{
		Connection: request.Connection, Principal: cmp.Or(granted.Person, request.Client), Unnamed: step.Unnamed,
	}
	var refusal *Refusal
	if errors.As(err, &refusal) {
		err = p.refuse(ctx, outcome, refusal)
	}
	if err != nil {
		p.troubles.note(step, err)
		return p.end(step, request, err)
	}
	code := rand.Text()
	err = p.settings.Tickets.Put(ctx, Ticket{Kind: ForCode, Value: code, Content: granted, Life: codeLife})
	if err == nil {
		_, err = p.settings.Records.SignedIn(ctx, outcome)
	}
	if err != nil {
		return p.end(step, request, err)
	}
	step.Address = p.back(request, url.Values{"code": {code}})
	return step, nil
}

// refuse records a sign-in that ends with a refusal, and returns the refusal, or the reason why it cannot be
// recorded.
func (p *Provider) refuse(ctx context.Context, outcome Outcome, refusal *Refusal) error {
	outcome.Reason = refusal.Reason
	evidence, err := p.settings.Records.SignedIn(ctx, outcome)
	if err != nil {
		return err
	}
	refusal.Evidence = evidence
	return refusal
}

// identify asks the IDM who came back and the directory whether they may use the platform. With an
// error the grant names the person, if they are known. It notes in the step when the names stay the old ones.
func (p *Provider) identify(ctx context.Context, attempt begun, back Return, step *Step) (Grant, error) {
	request := attempt.Request
	granted := Grant{
		Client: request.Client, Redirect: request.Redirect, Nonce: request.Nonce, Scope: request.Scope,
		Challenge: request.Challenge, Key: request.Key,
	}
	if back.Connection != request.Connection {
		return granted, Refuse(OtherIDM, fmt.Errorf("the answer came over %.40q", back.Connection))
	}
	there, err := p.connection(request.Connection)
	if err != nil {
		return granted, err
	}
	said, err := there.Complete(ctx, attempt.attempt(back.State), back.Answer)
	if err != nil {
		return granted, err
	}
	if request.Again && said.SignedIn.Before(attempt.Started.Add(-tolerance)) {
		return granted, Refuse(SignInTime, errors.New("the person did not sign in anew"))
	}
	granted.SignedIn, granted.Class, granted.Methods = said.SignedIn, said.Class, said.Methods
	granted.Assertion = said.Assertion
	person, unnamed, err := p.settings.Directory.SignIn(ctx, directory.Observation{
		Subject: said.Subject, Names: said.Names, Groups: said.Groups,
	})
	step.Unnamed = unnamed
	if person != nil {
		granted.Person = person.Pseudonym
	}
	switch {
	case err != nil:
		return granted, refusedBy(err)
	case said.SignedIn.Before(person.RevokedBefore):
		return granted, Refuse(CutOff, errors.New("the person signed in before their access was cut off"))
	}
	return granted, nil
}
