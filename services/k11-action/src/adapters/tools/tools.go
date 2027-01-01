// Package tools hands actions to the adapters, the only units that reach tools (K11 LLD 4.1; contract
// k11.tool.v1). Whether the tool may have seen anything of an action decides what an error means: before that
// nothing has happened, and after it nobody knows.
package tools

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

const (
	// purpose is that of every call to an adapter. For what the agent acts stays with K11.
	purpose = "system.tool-call"
	// patience bounds one call. The time of an execution ends a little later (execution.go), so an adapter that
	// hangs still leaves K11 the time to store that nobody knows the outcome.
	patience = 100 * time.Second
	// asking bounds the question whether a tool is there. Nothing happens before it is answered.
	asking = 10 * time.Second
)

var (
	//go:embed generated/k11.tool.v1.json
	contractText []byte

	// Contract is the interface of every adapter.
	Contract = contract.MustLoad(contractText)
)

// Provider describes an adapter for a client, by the name in its certificate.
func Provider(adapter, address string) client.Provider {
	return client.Provider{
		Workload: adapter, Address: address, Contract: Contract, Failure: "unavailable.target", Timeout: patience,
	}
}

// Adapters are the adapters of an installation. It implements execution.Adapters.
type Adapters struct {
	calls     map[string]*client.Client
	catalogue *problem.Catalogue
	log       *slog.Logger
}

// New returns the adapters with these names. Each client is one for Provider.
func New(calls map[string]*client.Client, catalogue *problem.Catalogue, log *slog.Logger) *Adapters {
	return &Adapters{calls: calls, catalogue: catalogue, log: log}
}

// Check implements declaration.Adapters.
func (a *Adapters) Check(ctx context.Context, planned declaration.Planned) error {
	ctx, cancel := context.WithTimeout(ctx, asking)
	defer cancel()
	return a.call(ctx, planned.Way.Adapter, "checkTool", question{
		Connection: to(planned.Way), Action: planned.Action, Target: planned.Target, Resource: planned.Resource,
		Parameters: planned.Parameters,
	}, nil)
}

// Perform implements execution.Adapters. As long as there is no connection to the adapter, nothing has left K11.
func (a *Adapters) Perform(ctx context.Context, sent execution.Shipment) (execution.Outcome, error) {
	content, err := contentOf(sent)
	if err != nil {
		return execution.Outcome{}, err
	}
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	var said outcome
	err = a.call(ctx, sent.Way.Adapter, "performAction", content, &said)
	switch {
	case err == nil:
		return execution.Outcome{
			State: execution.State(said.State), Reference: said.Reference, Status: said.Status,
		}, nil
	case !connected.Load() || refused(err):
		return execution.Outcome{}, err
	}
	a.log.WarnContext(ctx, "an adapter has not said what became of an action", "tool", sent.Way.Tool, "error", err)
	return execution.Outcome{State: execution.Unresolved}, nil
}

// refused reports whether an adapter has said that it has sent nothing. When it says that it has failed itself,
// it does not know.
func refused(err error) bool {
	received, answered := client.Received(err)
	return answered && received.Class != problem.Internal
}

// call asks an adapter, on K11's own account.
func (a *Adapters) call(ctx context.Context, adapter, operation string, body, answer any) error {
	calls, known := a.calls[adapter]
	if !known {
		return a.catalogue.New("internal.unexpected", problem.WithCause(fmt.Errorf("no way to %s", adapter)))
	}
	call, _ := callctx.From(ctx)
	call.Purpose, call.Token = purpose, nil
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	if _, err := calls.Call(ctx, operation, client.Input{Body: body}, answer); err != nil {
		return a.failure(adapter, operation, err)
	}
	return nil
}

// failure returns why a call failed in the words of the adapter, which has the same codes as K11. A refusal that
// is neither about the tool nor about the parameters is a defect between the two units, and none of the caller.
func (a *Adapters) failure(adapter, operation string, err error) error {
	received, answered := client.Received(err)
	if !answered {
		return err
	}
	reason := strings.TrimPrefix(received.Code, a.catalogue.Component()+".")
	ours := received.Class == problem.Invalid || received.Class == problem.Forbidden
	if ours && reason != "forbidden.tool_host" && reason != "invalid.parameters" {
		reason = "internal.unexpected"
	}
	return a.catalogue.New(reason, problem.Via(adapter, operation, received),
		problem.WithRetryAfter(received.RetryAfter))
}
