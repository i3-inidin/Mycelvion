// Calls with sample messages, and what is always wrong with an answer.

package contracttest

import (
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
)

// call sends a sample to an operation and returns the reason with which the unit refuses it, e.g.
// forbidden.edge; empty means that the unit answered as the contract says.
func (c *checks) call(operation *contract.Operation, caller string) string {
	c.t.Helper()
	received, err := trial.Call(servicetest.Run(c.t), c.client(operation.Contract(), caller), operation)
	switch {
	case err != nil:
		c.fault("%s as %s: %v", operation.ID, caller, err)
		return ""
	case received == nil:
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
