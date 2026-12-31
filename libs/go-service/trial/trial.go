// Package trial calls an operation of a unit with a sample message, for tests that know nothing but
// the contract: the contract test of one unit and the checks of a whole installation.
package trial

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// streamWait bounds how long a stream may take to its first event.
const streamWait = 10 * time.Second

// errSeen ends a stream after its first event.
var errSeen = errors.New("event seen")

// Call sends a sample to an operation and returns the unit's refusal. Nothing means that the unit
// answered as the contract says, of a stream with a first event, or with an error in a form of its own that
// has no problem. An error means that there was no answer, or one that does not match the contract. The context carries the run, and a purpose that the
// call has unless the contract asks for another.
func Call(ctx context.Context, calls *client.Client, operation *contract.Operation) (*problem.Problem, error) {
	request, err := sample.NewRequest(operation)
	if err != nil {
		return nil, err
	}
	ctx, cancel := purposed(ctx, operation, request)
	defer cancel()
	err = send(ctx, calls, operation, client.Input{
		Path: request.Path, Query: request.Query, Header: request.Header,
		Raw: request.Body, MediaType: request.MediaType,
	})
	var declared *client.Declared
	if err == nil {
		return nil, nil
	}
	if errors.As(err, &declared) {
		return declared.Problem, nil
	}
	if received, refused := client.Received(err); refused {
		return received, nil
	}
	return nil, err
}

// purposed returns the context for a call. Some contracts fix the purpose, e.g. for what a component
// does on its own account; the sample then has it.
func purposed(
	ctx context.Context, operation *contract.Operation, request sample.Request,
) (context.Context, context.CancelFunc) {
	call, inRun := callctx.From(ctx)
	fixed := request.Header.Get(callctx.HeaderPurpose)
	if !inRun || fixed == "" {
		return context.WithCancel(ctx)
	}
	header := request.Header.Clone()
	call.Write(header)
	if operation.CheckParameters(request.Path, request.Query, header) == nil {
		return context.WithCancel(ctx)
	}
	call.Purpose = fixed
	return callctx.With(ctx, call)
}

// send calls an operation; of a stream it takes the first event.
func send(ctx context.Context, calls *client.Client, operation *contract.Operation, input client.Input) error {
	if len(operation.Events) == 0 {
		_, err := calls.Call(ctx, operation.ID, input, nil)
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := calls.Watch(ctx, operation.ID, input, streamWait, func(string, []byte) error { return errSeen })
	if errors.Is(err, errSeen) {
		return nil
	}
	return err
}
