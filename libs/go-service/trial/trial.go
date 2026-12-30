// Package trial calls an operation of a unit with a sample message, for tests that know nothing but
// the contract: the contract test of one unit and the checks of a whole installation.
package trial

import (
	"context"
	"errors"
	"time"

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
// answered as the contract says, of a stream with a first event. An error means that there was no
// answer, or one that does not match the contract. The context carries the run.
func Call(ctx context.Context, calls *client.Client, operation *contract.Operation) (*problem.Problem, error) {
	request, err := sample.NewRequest(operation)
	if err != nil {
		return nil, err
	}
	err = send(ctx, calls, operation, client.Input{
		Path: request.Path, Query: request.Query, Header: request.Header,
		Raw: request.Body, MediaType: request.MediaType,
	})
	var declared *client.Declared
	if err == nil || errors.As(err, &declared) {
		return nil, nil
	}
	if received, refused := client.Received(err); refused {
		return received, nil
	}
	return nil, err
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
