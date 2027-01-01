// The simulator: what the tools of an agent answer in a test (K08 LLD 4.2). Nothing else exists for the agent.

package runs

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/expressions"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

const (
	// early is how long K08 looks for a test it does not know: an agent can call a tool before K08 has written
	// down the number that K06 has given its test.
	early = 5 * time.Second
	// glance is the time between two looks for it.
	glance = 100 * time.Millisecond
)

// Asked is the call of a tool in a test (SimulatedCall in the contract).
type Asked struct {
	// Session is the number of the test at K06.
	Session   wire.ID        `json:"test"`
	Tool      string         `json:"tool"`
	Operation string         `json:"operation"`
	Arguments jsontext.Value `json:"arguments"`
}

// Returned is what the tool returns in the case (SimulatedAnswer in the contract).
type Returned struct {
	Call      wire.ID        `json:"call"`
	Response  jsontext.Value `json:"response"`
	DataClass string         `json:"data_class"`
	Trust     suites.Trust   `json:"trust"`
}

// Simulator answers the calls of tools.
type Simulator struct {
	records Records
	calls   Calls
}

// NewSimulator returns the simulator of an installation.
func NewSimulator(records Records, calls Calls) *Simulator {
	return &Simulator{records: records, calls: calls}
}

// Answer keeps a call and returns the first response of the case that fits it. A call without one is kept too.
func (s *Simulator) Answer(ctx context.Context, asked Asked) (Returned, error) {
	test, err := s.find(ctx, asked.Session)
	if err != nil {
		return Returned{}, err
	}
	run, err := s.records.Run(ctx, test.Run)
	if err != nil {
		return Returned{}, err
	}
	if run == nil {
		return Returned{}, refusal.Unknown()
	}
	response, err := respond(run.Plan.Case(test.Case), asked)
	if err != nil {
		return Returned{}, err
	}
	call := Call{
		ID: wire.NewID(), Test: test.ID, Tool: asked.Tool, Operation: asked.Operation, Arguments: asked.Arguments,
		Answered: response != nil,
	}
	kept, err := s.calls.Keep(ctx, call)
	switch {
	case err != nil:
		return Returned{}, err
	case !kept:
		return Returned{}, refusal.New(refusal.WrongState, "the test has ended")
	case response == nil:
		return Returned{}, refusal.New(refusal.NoResponse, 
			"the case has no response for this call of "+asked.Tool+"/"+asked.Operation)
	}
	return Returned{
		Call: call.ID, Response: response.Response, DataClass: response.DataClass, Trust: response.Trust,
	}, nil
}

// find returns the test with a number of K06.
func (s *Simulator) find(ctx context.Context, session wire.ID) (Test, error) {
	for end := time.Now().Add(early); ; {
		test, err := s.calls.Session(ctx, session)
		if err != nil {
			return Test{}, err
		}
		if test != nil {
			return *test, nil
		}
		if time.Now().After(end) {
			return Test{}, refusal.Unknown()
		}
		select {
		case <-ctx.Done():
			return Test{}, fmt.Errorf("look for a test: %w", ctx.Err())
		case <-time.After(glance):
		}
	}
}

// respond returns the first response whose tool, operation and condition fit, or nil. A condition that cannot be
// evaluated for these arguments does not fit (K08 LLD 3).
func respond(about *suites.Case, asked Asked) (*suites.ToolResponse, error) {
	var arguments any
	if err := json.Unmarshal(asked.Arguments, &arguments); err != nil {
		return nil, fmt.Errorf("arguments of a call: %w", err)
	}
	for index := range about.Fixtures.ToolResponses {
		each := &about.Fixtures.ToolResponses[index]
		if each.Tool != asked.Tool || each.Operation != asked.Operation {
			continue
		}
		if each.When == "" {
			return each, nil
		}
		condition, err := expressions.Compile(each.When, expressions.Arguments)
		if err != nil {
			return nil, fmt.Errorf("response of %s in case %s: %w", each.Tool, about.ID, err)
		}
		if holds, _ := condition.Holds(arguments); holds {
			return each, nil
		}
	}
	return nil, nil
}
