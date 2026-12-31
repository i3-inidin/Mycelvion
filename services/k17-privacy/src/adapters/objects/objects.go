// Package objects has K09 erase what the controller has chosen (contract k09.retrieval.v1).
package objects

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// timeout bounds an erasure: K09 excludes the objects at once, keys and derivatives follow.
const timeout = 10 * time.Second

//go:embed generated/k09.retrieval.v1.json
var text []byte

// Contract is k09.retrieval.v1.
var Contract = contract.MustLoad(text)

// Provider describes K09.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k09", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Objects are those of K09.
type Objects struct {
	calls     *client.Client
	catalogue *problem.Catalogue
}

// New returns the objects. The client is one for Provider.
func New(calls *client.Client, catalogue *problem.Catalogue) *Objects {
	return &Objects{calls, catalogue}
}

// Erase erases objects on behalf of the person behind the call. The key makes a repeat harmless. One that
// K09 does not have any more is as good as erased.
func (o *Objects) Erase(ctx context.Context, key string, request wire.ID, objects []wire.ID) error {
	body := struct {
		Request wire.ID   `json:"request"`
		Objects []wire.ID `json:"objects"`
	}{request, objects}
	var answer struct {
		Erased []struct {
			Object wire.ID `json:"object"`
		} `json:"erased"`
		Unknown []wire.ID `json:"unknown"`
	}
	input := client.Input{Header: http.Header{"Idempotency-Key": {key}}, Body: body}
	if _, err := o.calls.Call(ctx, "erase", input, &answer); err != nil {
		return err
	}
	gone := map[wire.ID]bool{}
	for _, each := range answer.Erased {
		gone[each.Object] = true
	}
	for _, each := range answer.Unknown {
		gone[each] = true
	}
	for _, each := range objects {
		if !gone[each] {
			return o.catalogue.New("internal.bad_response",
				problem.WithCause(fmt.Errorf("k09 says nothing about the object %s", each)))
		}
	}
	return nil
}
