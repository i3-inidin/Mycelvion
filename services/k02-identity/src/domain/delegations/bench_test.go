// The bench of the tests: one agent at work, somebody who has just signed in, and K03 that says what the test
// wants.

package delegations_test

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

const (
	day = 24 * time.Hour

	works wire.Area = "works"

	// person delegates, owner and overseer answer for the agent, other is active in the area as well.
	person   wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	owner    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	overseer wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
	other    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp44"
	gone     wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp45"

	agent wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp46"

	telling = "https://idm.example.org"
)

// errSilent is what everybody gets while K03 does not answer.
var errSilent = errors.New("no answer")

// errLocked is what reading the words of a delegation gives while their key is halted.
var errLocked = errors.New("the key is halted")

// bench plays everything that the rules work with. It is the book of its changes as well.
type bench struct {
	*delegations.Delegations
	// Book has what no test needs.
	delegations.Book

	agent agents.Definition
	proof *delegations.Proof
	// entitled is what K03 allows whoever asks; silent says that K03 does not answer.
	entitled []agents.Action
	silent   bool
	asked    int
	// locked says that nobody can read the words of a delegation.
	locked bool

	kept  map[wire.ID]delegations.Delegation
	ended []delegations.End
}

// newBench returns a bench whose area lets agents work under supervision, for 60 days at most.
func newBench() *bench {
	made := &bench{
		agent: agents.Definition{ID: agent, State: agents.Active, Terms: agents.Terms{
			Name: "travel-costs", Owner: owner, Responsible: overseer, Area: works, Ceiling: agents.Unattended,
			Scopes: []string{"read:knowledge", "write:target/mail"},
		}},
		proof: &delegations.Proof{
			SignIn: delegations.SignIn{Assertion: wire.SHA256([]byte("signed in")), Time: wire.Now(), Class: "1"},
			Issuer: telling,
		},
		kept: map[wire.ID]delegations.Delegation{},
	}
	made.Delegations = delegations.New(made, readable{made}, records{made}, agents.AreaRules{
		works: {Ceiling: agents.Supervised, Delegation: 60 * day, Confirmation: 30 * day},
	}, map[string]bool{telling: true})
	return made
}

// terms are those of the delegation of the tests.
func terms() delegations.Terms {
	return delegations.Terms{
		Agent: agent, Scopes: []string{"read:space/contracts", "write:target/mail"},
		Reason: delegations.Reason{Code: "travel", Text: "my trip to Tartu"},
		Mode:   delegations.Interactive, Autonomy: agents.Supervised, Expires: wire.At(time.Now().Add(20 * day)),
	}
}

// keep puts a delegation of the person into the book, changed as a test needs it.
func (b *bench) keep(changes ...func(*delegations.Delegation)) wire.ID {
	made := delegations.Delegation{ID: wire.NewID(), Delegator: person, Area: works, Terms: terms()}
	for _, change := range changes {
		change(&made)
	}
	b.kept[made.ID] = made
	return made.ID
}

// as returns a person who asks in the area of the tests.
func as(person wire.Pseudonym) agents.Person { return agents.Person{ID: person, Area: works} }

// said returns the reason of a refusal, or the text of another error.
func said(err error) string {
	var refused *refusal.Refusal
	switch {
	case err == nil:
		return ""
	case errors.As(err, &refused):
		return string(refused.Reason)
	case refusal.IsDenial(err):
		return "denied"
	}
	return err.Error()
}

// Require implements agents.Access.
func (b *bench) Require(_ context.Context, action agents.Action, _ wire.Area) error {
	b.asked++
	switch {
	case b.silent:
		return errSilent
	case slices.Contains(b.entitled, action):
		return nil
	}
	return &refusal.Denial{}
}

// Scope implements agents.Access. The scopes of an agent were checked when somebody gave them to it.
func (b *bench) Scope(string) (bool, error) { return false, errSilent }

// Receiver implements delegations.Book.
func (b *bench) Receiver(_ context.Context, id wire.Pseudonym) (*agents.Definition, error) {
	if id != b.agent.ID {
		return nil, nil
	}
	return &b.agent, nil
}

// Active implements agents.Book.
func (b *bench) Active(_ context.Context, person wire.Pseudonym, area wire.Area) (bool, error) {
	return person != gone && area == works, nil
}

// SignedIn implements delegations.Book.
func (b *bench) SignedIn(
	_ context.Context, _ wire.Pseudonym, at time.Time, age time.Duration,
) (*delegations.Proof, error) {
	if time.Since(at) > age {
		return nil, nil
	}
	return b.proof, nil
}

// Delegate implements delegations.Book.
func (b *bench) Delegate(
	_ context.Context, made delegations.Delegation,
) (delegations.Delegation, error) {
	made.Evidence.Sequence = 7
	b.kept[made.ID] = made
	return made, nil
}

// Revoke implements delegations.Book.
func (b *bench) Revoke(_ context.Context, _ wire.ID, why delegations.End) error {
	b.ended = append(b.ended, why)
	return nil
}

// readable are the agents for reading.
type readable struct{ *bench }

// Agent implements agents.Records.
func (r readable) Agent(_ context.Context, id wire.Pseudonym) (*agents.Standing, error) {
	if id != r.agent.ID {
		return nil, nil
	}
	return &agents.Standing{Definition: r.agent}, nil
}

// Agents implements agents.Records.
func (r readable) Agents(context.Context, agents.Filter) ([]agents.Definition, error) {
	return nil, errSilent
}

// Hidden implements agents.Records.
func (r readable) Hidden(context.Context, agents.Filter) (bool, error) { return false, errSilent }

// records are the delegations for reading.
type records struct{ *bench }

// Delegation implements delegations.Records.
func (r records) Delegation(
	_ context.Context, id wire.ID, reader wire.Pseudonym,
) (*delegations.Delegation, error) {
	found, known := r.kept[id]
	if !known {
		return nil, nil
	}
	switch {
	case found.Delegator != reader:
		found.Reason.Text = ""
	case r.locked:
		return nil, errLocked
	}
	found.State = found.StateAt(time.Now())
	return &found, nil
}

// Delegations implements delegations.Records.
func (r records) Delegations(
	_ context.Context, filter delegations.Filter,
) ([]delegations.Delegation, error) {
	var found []delegations.Delegation
	for _, each := range r.kept {
		if !filter.Concerned || each.Delegator == filter.Reader || r.agent.AnsweredBy(filter.Reader) {
			found = append(found, each)
		}
	}
	return found, nil
}

// Hidden implements delegations.Records.
func (r records) Hidden(ctx context.Context, filter delegations.Filter) (bool, error) {
	filter.Concerned = true
	seen, err := r.Delegations(ctx, filter)
	return len(seen) < len(r.kept), err
}
