// Package objects has K09 erase what the controller has chosen, and asks before whose data that takes
// (contract k09.retrieval.v1).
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

// Concerned returns for each object that is there the people to whom something belongs that goes with it.
func (o *Objects) Concerned(ctx context.Context, objects []wire.ID) (map[wire.ID][]wire.Pseudonym, error) {
	var answer struct {
		Affected []struct {
			Object  wire.ID          `json:"object"`
			Persons []wire.Pseudonym `json:"persons"`
		} `json:"affected"`
		Gone []wire.ID `json:"gone"`
	}
	input := client.Input{Body: map[string]any{"objects": objects}}
	if _, err := o.calls.Call(ctx, "listAffected", input, &answer); err != nil {
		return nil, err
	}
	found, said := map[wire.ID][]wire.Pseudonym{}, map[wire.ID]bool{}
	for _, each := range answer.Affected {
		found[each.Object], said[each.Object] = each.Persons, true
	}
	for _, each := range answer.Gone {
		said[each] = true
	}
	return found, o.complete(objects, said)
}

// Erase erases objects for a request on behalf of the person behind the call. The entry about the decision
// is the key of the order, so a repeat is harmless. An object that K09 does not have any more is as good as
// erased.
func (o *Objects) Erase(
	ctx context.Context, request wire.ID, decision wire.EvidenceRef, objects []wire.ID,
) error {
	body := struct {
		Request  wire.ID          `json:"request"`
		Decision wire.EvidenceRef `json:"decision"`
		Objects  []wire.ID        `json:"objects"`
	}{request, decision, objects}
	var answer struct {
		Erased []struct {
			Object wire.ID `json:"object"`
		} `json:"erased"`
		Unknown []wire.ID `json:"unknown"`
	}
	input := client.Input{Header: http.Header{"Idempotency-Key": {string(decision.Hash)}}, Body: body}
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
	return o.complete(objects, gone)
}

// complete returns an error unless K09 has said something about every object.
func (o *Objects) complete(objects []wire.ID, said map[wire.ID]bool) error {
	for _, each := range objects {
		if !said[each] {
			return o.catalogue.New("internal.bad_response",
				problem.WithCause(fmt.Errorf("k09 says nothing about the object %s", each)))
		}
	}
	return nil
}
