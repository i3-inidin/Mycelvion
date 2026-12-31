// Package incidents asks K21 what an incident was about (K08 LLD 6; contract k21.incidents.v1).
package incidents

import (
	"context"
	_ "embed"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
)

const (
	// timeout bounds one question.
	timeout = 5 * time.Second
	// purpose is the one with which K21 answers K08 without a person.
	purpose = "system.incidents"
)

//go:embed generated/k21.incidents.v1.json
var contractText []byte

// Contract is the interface of K21.
var Contract = contract.MustLoad(contractText)

// Provider describes K21 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k21", Address: address, Contract: Contract, Timeout: timeout}
}

// K21 implements revalidations.Incidents.
type K21 struct {
	calls *client.Client
}

// New returns the incidents of the installation. The client is one for Provider.
func New(calls *client.Client) *K21 {
	return &K21{calls: calls}
}

// Signals implements revalidations.Incidents. Not everybody who reads the agent may read incidents, so K08 asks on
// its own account and hands on only what follows for the tests.
func (k *K21) Signals(ctx context.Context, incident wire.ID) ([]revalidations.Signal, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, purpose
	ctx, end := callctx.With(ctx, call)
	defer end()
	var found struct {
		Signals []revalidations.Signal `json:"signals"`
	}
	path := map[string]string{"incident": string(incident)}
	_, err := k.calls.Call(ctx, "getIncident", client.Input{Path: path}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil, nil
	}
	return found.Signals, err
}
