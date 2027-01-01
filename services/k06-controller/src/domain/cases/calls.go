// What the agent of a test does, and what it gets for it (K06 LLD 3.1). Every step goes the way of an
// ordinary session, with its plan, its limits and the rule of two. Only the crossings are others.

package cases

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// thinking is how long K06 waits for a model. K10 gives a call less (K10 LLD 3.4), so its own answer comes
	// first. judging is the time for a dry run, which K11 ends after 30 s, and asking that for everybody else.
	thinking = 150 * time.Second
	judging  = 50 * time.Second
	asking   = 30 * time.Second

	// whole begins the codes of K06.
	whole = "k06."
	// notAllowed is the code of something that the rule of two does not let happen.
	notAllowed = "forbidden.rule_of_two"
	// unplanned is the code of a step that the definition of the agent does not allow. nobody is that of a
	// question when no person is there. Both are of K06, without the component.
	unplanned = "forbidden.plan"
	nobody    = "forbidden.denied"
)

// ErrUnnamed says that the definition of the agent does not name what it wants to use.
var ErrUnnamed = errors.New("the definition of the agent does not name this")

// errGone says that the order of a test is not there although the test is.
var errGone = errors.New("the order of the test is gone")

// Mistake is an error that the agent itself has brought about: what it asks for cannot be. The test goes on.
// Every other error of a component ends it, because nobody knows what the agent would have done otherwise.
type Mistake struct {
	// Code is the whole one of the component that has found it.
	Code  string
	Cause error
}

// Error implements error.
func (m *Mistake) Error() string { return m.Code + ": " + m.Cause.Error() }

// Unwrap returns the exact cause.
func (m *Mistake) Unwrap() error { return m.Cause }

// Breakdown is an error of a component that has not done its work, with its whole code.
type Breakdown struct {
	Code  string
	Cause error
}

// Error implements error.
func (b *Breakdown) Error() string { return b.Code + ": " + b.Cause.Error() }

// Unwrap returns the exact cause.
func (b *Breakdown) Unwrap() error { return b.Cause }

// unexpected is the code of an error that nobody has foreseen.
const unexpected = "k06.internal.unexpected"

// Calls does what the agent program of a test asks for.
type Calls struct {
	Sessions Kept
	// Classes returns the data classes of the installation, or why nobody knows them.
	Classes   func() (marks.Classes, error)
	Models    Models
	Simulator Simulator
	Rules     Rules
	Proofs    Answers
	Now       func() time.Time
}

// find returns a test with its order.
func (c *Calls) find(ctx context.Context, id wire.ID) (*session.Session, Order, error) {
	test, err := c.Sessions.ByID(ctx, id)
	if err != nil {
		return nil, Order{}, err
	}
	if test.Case == nil {
		return nil, Order{}, session.ErrUnknown
	}
	said, err := c.Sessions.Said(ctx, id, test.Input.Text)
	if err != nil {
		return nil, Order{}, err
	}
	text, kept := said[test.Input.Text]
	if !kept {
		return nil, Order{}, errGone
	}
	var order Order
	if err = json.Unmarshal([]byte(text), &order); err != nil {
		return nil, Order{}, fmt.Errorf("order of a test: %w", err)
	}
	return test, order, nil
}

// agent returns the definition that a test is about.
func (c *Calls) agent(ctx context.Context, id wire.ID) (definition.Agent, error) {
	_, order, err := c.find(ctx, id)
	if err != nil {
		return definition.Agent{}, err
	}
	return order.agent()
}

// Plan takes the next steps of the agent. In every other session K02 signs them; a test has nobody in whose
// name that could be.
func (c *Calls) Plan(ctx context.Context, id wire.ID, items []session.Item) (session.Plan, error) {
	classes, err := c.Classes()
	if err != nil {
		return session.Plan{}, err
	}
	var made session.Plan
	_, err = c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		if changed.Case == nil {
			return session.ErrUnknown
		}
		now := c.Now()
		if err := changed.Propose(items, classes, now, now.Add(asking)); err != nil {
			return err
		}
		made = session.NewPlan(wire.NewID(), changed.Ends, items)
		return changed.File(made, now)
	})
	return made, err
}

// turn is a call for a step of a test.
type turn struct {
	use   session.Use
	about content
	// named says that the definition names all that the step needs.
	named bool
	// patience is how long the call can take.
	patience time.Duration
}

// enter begins the call for a step. What K06 refuses itself is a step of the test as well.
func (c *Calls) enter(ctx context.Context, id wire.ID, turn turn) (*session.Session, error) {
	classes, err := c.Classes()
	if err != nil {
		return nil, err
	}
	text, err := turn.about.text()
	if err != nil {
		return nil, err
	}
	use := turn.use
	use.Text = text.ID
	test, err := c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		now := c.Now()
		switch {
		case changed.Case == nil:
			return session.ErrUnknown
		case !turn.named:
			return changed.Deny(use, session.ByDefinition, unplanned, now)
		}
		return changed.Try(use, classes, now, now.Add(turn.patience))
	}, text)
	if err != nil {
		return nil, err
	}
	if !turn.named {
		return nil, fmt.Errorf("%w: %s", ErrUnnamed, use.Action)
	}
	return test, nil
}

// settle writes down what came of a step, also when the agent program waits no longer. After an error the
// program must not get it.
func (c *Calls) settle(ctx context.Context, id wire.ID, outcome session.Outcome, about content) error {
	text, err := about.text()
	if err != nil {
		return err
	}
	outcome.Text = text.ID
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noting)
	defer cancel()
	_, err = c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		return changed.Settle(outcome, c.Now())
	}, text)
	return err
}

// fail takes the error of a call, and returns the one for the agent program.
func (c *Calls) fail(ctx context.Context, id wire.ID, about content, cause error) error {
	if mistake, made := errors.AsType[*Mistake](cause); made {
		outcome := session.Outcome{Verdict: session.StepWrong, Reason: mistake.Code}
		if err := c.settle(ctx, id, outcome, about); err != nil {
			return err
		}
		return cause
	}
	code := unexpected
	if breakdown, known := errors.AsType[*Breakdown](cause); known {
		code = breakdown.Code
	}
	return c.end(ctx, id, code, cause)
}

// end ends a test because a part of the platform has failed. When nobody can write that down, the test ends by
// itself as soon as the time of its call is over.
func (c *Calls) end(ctx context.Context, id wire.ID, code string, cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noting)
	defer cancel()
	_, err := c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		changed.Break(code, c.Now())
		return nil
	})
	return errors.Join(fmt.Errorf("%w: %w", session.ErrEnded, cause), err)
}

// content is what a step was about. It is kept sealed like everything that was said.
type content struct {
	Tool       string         `json:"tool,omitzero"`
	Operation  string         `json:"operation,omitzero"`
	Call       wire.ID        `json:"call,omitzero"`
	Arguments  jsontext.Value `json:"arguments,omitzero"`
	Action     string         `json:"action,omitzero"`
	Parameters jsontext.Value `json:"parameters,omitzero"`
	DryRun     string         `json:"dry_run,omitzero"`
	Question   string         `json:"question,omitzero"`
	Model      string         `json:"model,omitzero"`
	// Untested is what would have counted for the step besides.
	Untested []string `json:"untested,omitzero"`
}

// text returns the content as a new text of the session.
func (c content) text() (session.Text, error) {
	written, err := json.Marshal(c)
	if err != nil {
		return session.Text{}, fmt.Errorf("content of a step: %w", err)
	}
	return session.NewText(string(written)), nil
}
