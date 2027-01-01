// What a test is made of before it begins.

package cases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// longest is the most time that a test has to work, and steps is how many it has when the definition does
	// not say a number (K06 LLD 2.1).
	longest = 30 * time.Minute
	steps   = 50
	// most is how many steps a test can have at all: a transcript has no more, and one is for the memory.
	most = 999
	// silence is how long K06 waits for a sign of the agent program.
	silence = 30 * time.Second
	// builder is the component whose tests these are.
	builder = "k08"
)

// prepare returns the session of a test with everything that is kept with it. The refusal is there when the
// agent must not have the input; the session does not have it then.
func (d *Desk) prepare(ctx context.Context, order Order) (session.Start, *marks.Refusal, error) {
	agent, err := order.agent()
	if err != nil {
		return session.Start{}, nil, err
	}
	// The same content is the same request, whatever the order of its members is.
	content, err := wire.Canonical(order)
	if err != nil {
		return session.Start{}, nil, fmt.Errorf("%w: %w", ErrOrder, err)
	}
	manifest, err := wire.CanonicalJSON(order.Manifest)
	if err != nil {
		return session.Start{}, nil, fmt.Errorf("%w: %w", ErrOrder, err)
	}
	whole := session.NewText(string(content))
	basis := d.basis(ctx, order, agent)
	basis.Input = session.Input{Text: whole.ID, Voice: order.Input.voice()}
	basis.Manifest, basis.Definition = wire.SHA256(manifest), wire.SHA256(manifest)
	made, refusal, err := d.open(basis, order.Input.Untrusted)
	if err != nil {
		return session.Start{}, nil, fmt.Errorf("%w: %w", ErrOrder, err)
	}
	made.Room.Place = string(made.ID)
	return session.Start{
		Session: made, Order: session.Order{Hash: wire.SHA256(content)}, Definition: manifest,
		Places: session.Places{All: d.Limits.AtOnce, Total: d.Limits.Sandboxes}, Texts: []session.Text{whole},
	}, refusal, nil
}

// basis returns what a test is started with, without its texts. It names no area: that of the tests is where
// K02 gives K06 its token, and the other components check its halts there.
func (d *Desk) basis(ctx context.Context, order Order, agent definition.Agent) session.Basis {
	call, _ := callctx.From(ctx)
	profile := make([]marks.Mark, len(agent.RuleOfTwo))
	for index, name := range agent.RuleOfTwo {
		profile[index] = marks.Mark(name)
	}
	made := session.Basis{
		ID: wire.NewID(), Run: call.Run, Trace: call.Trace, Mode: session.Test, Purpose: order.Purpose,
		Starter: session.Starter{Component: builder}, Scopes: []string{}, Classes: agent.DataClasses,
		Profile: profile,
		Limits: session.Limits{
			Steps: agent.MaxSteps, Cost: d.Limits.Cost, Work: agent.MaxRuntime, Silence: wire.Duration(silence),
		},
		Case: &session.Case{
			TestRun: order.TestRun, Name: order.Case, Repetition: order.Repetition, Model: order.Model,
			Skills: len(agent.Skills)+len(agent.SkillSlots) > 0,
		},
	}
	if made.Limits.Steps == 0 {
		made.Limits.Steps = steps
	}
	made.Limits.Steps = min(made.Limits.Steps, most)
	if made.Limits.Work <= 0 || time.Duration(made.Limits.Work) > longest {
		made.Limits.Work = wire.Duration(longest)
	}
	return made
}

// open returns the new session, marked if its input comes from outside.
func (d *Desk) open(basis session.Basis, untrusted bool) (*session.Session, *marks.Refusal, error) {
	var first marks.Set
	if untrusted {
		first = first.With(marks.Untrusted)
	}
	made, err := session.New(basis, first, d.Now())
	refusal, refused := errors.AsType[*marks.Refusal](err)
	if !refused {
		return made, nil, err
	}
	made, err = session.New(basis, marks.Set{}, d.Now())
	return made, refusal, err
}
