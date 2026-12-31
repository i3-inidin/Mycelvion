// Package runtime has K06 run the tests of agents (K08 LLD 4.1; contract k06.runtime.v1).
package runtime

import (
	"context"
	_ "embed"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

const (
	// timeout bounds one question. The beginning of a run waits for the answer.
	timeout = 10 * time.Second
	// purpose is the only one with which K06 takes a test.
	purpose = "system.agent-test"
	// ended is the state of a test that has a transcript.
	ended = "ended"
)

//go:embed generated/k06.runtime.v1.json
var contractText []byte

// Contract is the interface of K06.
var Contract = contract.MustLoad(contractText)

// Provider describes K06 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k06", Address: address, Contract: Contract, Timeout: timeout}
}

// K06 implements runs.Runtime.
type K06 struct {
	calls *client.Client
}

// New returns the runtime of the installation. The client is one for Provider.
func New(calls *client.Client) *K06 {
	return &K06{calls: calls}
}

// Start implements runs.Runtime.
func (k *K06) Start(ctx context.Context, key wire.ID, order runs.Order) (wire.ID, error) {
	var made struct {
		ID wire.ID `json:"id"`
	}
	input := client.Input{Header: http.Header{"Idempotency-Key": {string(key)}}, Body: order}
	err := k.ask(ctx, "startTest", input, &made)
	if received, answered := client.Received(err); answered && received.HasReason("unavailable.overloaded") {
		return "", runs.ErrFull
	}
	return made.ID, err
}

// Look implements runs.Runtime.
func (k *K06) Look(ctx context.Context, session wire.ID) (*grading.Ended, error) {
	var found struct {
		State string `json:"state"`
		grading.Ended
	}
	if err := k.about(ctx, "getTest", session, &found); err != nil || found.State != ended {
		return nil, err
	}
	return &found.Ended, nil
}

// Stop implements runs.Runtime.
func (k *K06) Stop(ctx context.Context, session wire.ID) error {
	return k.about(ctx, "stopTest", session, nil)
}

// about asks something about a test that K06 may have lost.
func (k *K06) about(ctx context.Context, operation string, session wire.ID, into any) error {
	err := k.ask(ctx, operation, client.Input{Path: map[string]string{"test": string(session)}}, into)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return runs.ErrLost
	}
	return err
}

// ask calls K06 on the account of K08: no person is behind a test, also when one has begun the run.
func (k *K06) ask(ctx context.Context, operation string, input client.Input, into any) error {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, purpose
	ctx, end := callctx.With(ctx, call)
	defer end()
	_, err := k.calls.Call(ctx, operation, input, into)
	return err
}
