// What somebody finds at an outer door who shows nothing.

package checks

import (
	"bytes"
	"context"
	"fmt"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// fromOutside reports whether the callers of an operation come from outside: anybody, or somebody who
// proves themselves in a way that only the unit knows.
func fromOutside(operation *contract.Operation) bool {
	return operation.Callers() == contract.Anonymous || operation.Callers() == contract.External
}

// door calls at the outer door of a unit every operation that is meant for callers from outside.
func (r *round) door(ctx context.Context, unit installation.Unit) {
	for _, name := range unit.Provides {
		for _, operation := range r.units.Contract(name).Operations() {
			if fromOutside(operation) {
				r.done(unit, operation.ID+" from outside", r.atDoor(ctx, unit, operation))
			}
		}
	}
}

// atDoor calls an operation at the outer door of its unit.
func (r *round) atDoor(ctx context.Context, unit installation.Unit, operation *contract.Operation) error {
	way, err := r.stand.Way()
	if err != nil {
		return err
	}
	defer way.CloseIdleConnections()
	return stranger(ctx, way, outside.Doors[unit.Door], operation)
}

// stranger calls an operation without any proof. A stranger may learn how to go on, for example by a
// redirect to where people sign in, but they get nothing that the contract does not give to everybody,
// and nothing they send makes the unit fail.
func stranger(ctx context.Context, way http.RoundTripper, host string, operation *contract.Operation) error {
	given, err := sample.NewRequest(operation)
	if err != nil {
		return err
	}
	target, err := operation.URL(given.Path, given.Query)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(
		ctx, operation.Method, "https://"+host+target, bytes.NewReader(given.Body))
	if err != nil {
		return err
	}
	request.Header = given.Header
	if given.MediaType != "" {
		request.Header.Set("Content-Type", given.MediaType)
	}
	response, err := way.RoundTrip(request)
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	switch status := response.StatusCode; {
	case status < http.StatusMultipleChoices && !operation.Public:
		return fmt.Errorf("a stranger gets in with status %d", status)
	case status == http.StatusInternalServerError || status == http.StatusBadGateway:
		return fmt.Errorf("a stranger makes the unit fail with status %d", status)
	}
	return nil
}
