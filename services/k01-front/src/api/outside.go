// What people and agents from outside the organisation find at the outer door (K01 LLD part 2). They have
// no account. Nothing that they show lets them in, and the token of an employee least of all.

package api

import (
	"fmt"
	"maps"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Feature is what the operator switches on to let anybody in here (ADR-0028).
	Feature = "front.agents"
	// purpose is that of everything somebody from outside asks for (K01 LLD part 2, 7).
	purpose = "customer-service"
)

// protection are the headers of every answer. The unit gives out data and never a page, and nothing of it
// may stay in a cache.
var protection = http.Header{
	"Cache-Control":             {"no-store"},
	"Content-Security-Policy":   {"default-src 'none'; frame-ancestors 'none'"},
	"Referrer-Policy":           {"no-referrer"},
	"Strict-Transport-Security": {"max-age=31536000"},
	"X-Content-Type-Options":    {"nosniff"},
}

// Offer says whether the operator has switched on in an area what a caller asks for.
type Offer interface {
	On(area wire.Area) bool
}

// entry lets callers from outside in to the front agents of one area.
type entry struct {
	offer Offer
	area  wire.Area
}

// Outside returns the contracts of the outer door for the area in which the front agents live.
func Outside(offer Offer, area wire.Area) []server.Provided {
	made := &entry{offer, area}
	var provided []server.Provided
	for _, each := range []*contract.Contract{External, Verification} {
		provided = append(provided, server.Provided{Contract: each, Outside: made.admit, Forms: door.Problems(each)})
	}
	return provided
}

// admit starts the run of a call. While nothing is offered nobody gets a run, so strangers cannot fill the
// evidence chain. A token gets nobody in: that of an employee is not for this door, and the proof of a
// partner cannot be checked yet. Without this refusal the caller could think that the token had counted.
func (e *entry) admit(request *http.Request) (callctx.Call, error) {
	if !e.offer.On(e.area) {
		return callctx.Call{}, Catalogue.New("unavailable.not_offered",
			problem.WithCause(fmt.Errorf("%s is off or unknown in the area %s", Feature, e.area)))
	}
	for _, name := range []string{"Authorization", "DPoP"} {
		if len(request.Header.Values(name)) > 0 {
			return callctx.Call{}, fmt.Errorf("a caller from outside shows a token in %s", name)
		}
	}
	return callctx.NewCall(purpose), nil
}

// Protected gives every answer the headers of the unit.
func Protected(rest http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), protection)
		rest.ServeHTTP(w, r)
	})
}
