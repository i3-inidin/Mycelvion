// Package testruns asks K08 how the tests of an agent ended (K04 LLD 3, step 2; contract
// k08.builder.v1).
package testruns

import (
	"context"
	_ "embed"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// timeout bounds one question to K08, because a change of the registry waits for the answer.
const timeout = 5 * time.Second

//go:embed generated/k08.builder.v1.json
var contractText []byte

// Contract is the contract of K08.
var Contract = contract.MustLoad(contractText)

// Provider describes K08 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k08", Address: address, Contract: Contract, Timeout: timeout}
}

// K08 implements registry.Tests.
type K08 struct {
	calls *client.Client
}

// New returns the tests of K08. The client is one for Provider.
func New(calls *client.Client) *K08 {
	return &K08{calls: calls}
}

// Run implements registry.Tests.
func (k *K08) Run(ctx context.Context, id wire.ID) (registry.TestRun, error) {
	var found struct {
		State string    `json:"state"`
		Hash  wire.Hash `json:"manifest_hash"`
	}
	path := map[string]string{"testrun": string(id)}
	_, err := k.calls.Call(ctx, "getTestRun", client.Input{Path: path}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return registry.TestRun{}, nil
	}
	return registry.TestRun{State: found.State, Hash: found.Hash}, err
}
