// Package budget reserves and commits the cost of calls in K16 (K10 LLD 3.3; contract k16.budget.v1).
package budget

import (
	"context"
	_ "embed"
	"log/slog"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// timeout bounds one question. Without a reservation no model is called.
const timeout = 2 * time.Second

var (
	//go:embed generated/k16.budget.v1.json
	contractText []byte

	// Contract is the interface of K16.
	Contract = contract.MustLoad(contractText)
)

// Provider describes K16 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k16", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Budgets implements calls.Budgets.
type Budgets struct {
	calls       *client.Client
	log         *slog.Logger
	uncommitted telemetry.Counter
}

// New returns the budgets of K16. The client is one for Provider.
func New(calls *client.Client, base *unit.Base) *Budgets {
	return &Budgets{
		calls: calls, log: base.Log,
		uncommitted: base.Telemetry.Counter("costs.uncommitted", "{call}", telemetry.Model, telemetry.Code),
	}
}

// Reserve implements calls.Budgets. K16 knows the person, the agent and the area from the token.
func (b *Budgets) Reserve(ctx context.Context, estimate calls.Estimate) (wire.ID, bool, error) {
	var made struct {
		ID wire.ID `json:"id"`
	}
	_, err := b.calls.Call(ctx, "reserve", client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body: struct {
			Cents float64 `json:"amount_cents"`
			Task  string  `json:"task"`
			Model string  `json:"model"`
			Lease int     `json:"lease_seconds"`
		}{estimate.Cents, estimate.Task, estimate.Model, int(estimate.Lease.Seconds())},
	}, &made)
	if received, answered := client.Received(err); answered && received.HasReason("forbidden.budget") {
		return "", false, nil
	}
	return made.ID, err == nil, err
}

// Commit implements calls.Budgets. What K16 does not take is missing in its budgets and reports; the
// entry f.model of the run has the amount.
func (b *Budgets) Commit(ctx context.Context, id wire.ID, bill calls.Bill) {
	type usage struct {
		Input  int `json:"input_tokens"`
		Output int `json:"output_tokens"`
	}
	err := b.end(ctx, "commit", id, struct {
		Cents float64 `json:"amount_cents"`
		Model string  `json:"model"`
		Usage usage   `json:"usage"`
	}{bill.Cents, bill.Model, usage(bill.Tokens)})
	if err != nil {
		b.uncommitted.Add(1, bill.Model, codeOf(err))
		b.report(ctx, slog.LevelError, "cost of a call not committed", err, "model", bill.Model)
	}
}

// Release implements calls.Budgets. A reservation that nobody releases ends by itself.
func (b *Budgets) Release(ctx context.Context, id wire.ID) {
	if err := b.end(ctx, "release", id, nil); err != nil {
		b.report(ctx, slog.LevelWarn, "reservation not released", err)
	}
}

// end ends a reservation on K10's own account: the token of the person may be over by then (K16 LLD
// 3.1).
func (b *Budgets) end(ctx context.Context, operation string, id wire.ID, body any) error {
	ctx, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	path := map[string]string{"reservation": string(id)}
	_, err := b.calls.Call(ctx, operation, client.Input{Path: path, Body: body}, nil)
	return err
}

// report writes what went wrong into the log.
func (b *Budgets) report(ctx context.Context, level slog.Level, message string, err error, more ...any) {
	call, _ := callctx.From(ctx)
	attributes := append([]any{"run", call.Run, "code", codeOf(err), "error", err}, more...)
	b.log.Log(ctx, level, message, attributes...)
}

// codeOf returns the code of a failure as K16 gave it, or that of the client if K16 did not answer.
func codeOf(err error) string {
	if received, answered := client.Received(err); answered {
		return received.Code
	}
	if failure, known := problem.As(err); known {
		return failure.Code
	}
	return "unknown"
}
