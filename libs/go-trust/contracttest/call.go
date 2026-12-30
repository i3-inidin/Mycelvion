// Calls with sample messages, and what is always wrong with an answer.

package contracttest

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// streamWait bounds how long a stream may take to its first event.
const streamWait = 10 * time.Second

// errSeen ends a stream after its first event.
var errSeen = errors.New("event seen")

// call sends a sample to an operation and returns the reason with which the unit refuses it, e.g.
// forbidden.edge; empty means that the unit answered as the contract says.
func (c *checks) call(operation *contract.Operation, caller string) string {
	c.t.Helper()
	request, err := sample.NewRequest(operation)
	if err != nil {
		c.t.Fatal(err)
	}
	err = c.send(operation, caller, client.Input{
		Path: request.Path, Query: request.Query, Header: request.Header,
		Raw: request.Body, MediaType: request.MediaType,
	})
	received, refused := client.Received(err)
	var declared *client.Declared
	switch {
	case err == nil || errors.As(err, &declared):
		return ""
	case !refused:
		c.fault("%s as %s: %v", operation.ID, caller, err)
		return ""
	}
	return c.reason(operation, received)
}

// reason checks an error of the unit and returns its code without the number of the component.
func (c *checks) reason(operation *contract.Operation, received *problem.Problem) string {
	own := c.Component.Number() + "."
	entry, known := c.Component.Catalogue.Entry(received.Code)
	if !known || !strings.HasPrefix(received.Code, own) {
		c.fault("%s answers with %s, which is not in the catalogue of the component", operation.ID, received.Code)
	}
	if entry.Evidence && received.Evidence == nil {
		c.fault("%s answers with %s, but the reason is not in the evidence chain", operation.ID, received.Code)
	}
	return strings.TrimPrefix(received.Code, own)
}

// send calls an operation; of a stream it takes the first event.
func (c *checks) send(operation *contract.Operation, caller string, input client.Input) error {
	c.t.Helper()
	calls := c.client(operation.Contract(), caller)
	ctx, cancel := context.WithCancel(servicetest.Run(c.t))
	defer cancel()
	if len(operation.Events) == 0 {
		_, err := calls.Call(ctx, operation.ID, input, nil)
		return err
	}
	err := calls.Watch(ctx, operation.ID, input, streamWait, func(string, []byte) error { return errSeen })
	if errors.Is(err, errSeen) {
		return nil
	}
	return err
}

// client returns the client of a caller for a contract; its identity is made once.
func (c *checks) client(provided *contract.Contract, caller string) *client.Client {
	c.t.Helper()
	key := caller + " " + provided.Name
	if c.clients[key] == nil {
		c.clients[key] = c.kernel.Client(caller, client.Provider{
			Workload: c.Component.Workload, Address: c.address, Contract: provided,
		}, c.session)
	}
	return c.clients[key]
}
