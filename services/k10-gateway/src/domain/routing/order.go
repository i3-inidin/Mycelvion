// The order in which K10 tries the models for a call (K10 LLD 3.2).

package routing

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// Health knows how the providers are, as this instance has seen them.
type Health interface {
	// Down reports whether nobody may call a provider at the moment.
	Down(provider string) bool
	// Latency returns how long a model takes to begin its answer, or zero if nobody knows.
	Latency(model string) time.Duration
}

// Candidate is a model that K10 may try for a call.
type Candidate struct {
	Offer
	// Score is the quality for the task type; zero for a model that was named and never measured.
	Score float64
	// Cost is what the call costs at most by the estimate, in cents of a euro with fractions.
	Cost float64
}

// Route says which models K10 tries for a call, in their order, and why it does not try the others.
type Route struct {
	Candidates []Candidate
	LeftOut    []LeftOut
	// Rules names the area with the revision of its rules, e.g. sales@12.
	Rules string
}

// Refusal returns the reason to refuse a call without a candidate. If only the health of a provider was
// in the way of a model, a later call can succeed.
func (r Route) Refusal() string {
	if slices.ContainsFunc(r.LeftOut, func(left LeftOut) bool { return left.Reason == byHealth }) {
		return "unavailable.providers"
	}
	return "forbidden.no_model"
}

// Route chooses the models for a call. The hint of the caller counts before the mode of the rules, and
// that before the one of the task type. A model that the mode names is the only one that K10 looks at.
func (r *Router) Route(ctx context.Context, view *catalogue.View, call Call) (Route, error) {
	guide, err := r.guide(ctx, view.Rules, call)
	if err != nil {
		return Route{}, err
	}
	mode := cmp.Or(call.Hint, guide.mode, kinds[call.Task].mode)
	name, named := strings.CutPrefix(mode, catalogue.Fixed)
	chosen := &selection{offers: standing(view)}
	if named {
		chosen.only(name)
	}
	chosen.keep(func(_ int, offer Offer) string { return unfit(offer.Model, call, guide) })
	if !named {
		chosen.keep(func(_ int, offer Offer) string { return guide.unproven(offer.Model, call.Task) })
	}
	if err := r.permit(ctx, chosen, call); err != nil {
		return Route{}, err
	}
	chosen.keep(func(_ int, offer Offer) string {
		if r.Health.Down(offer.Provider.ID) {
			return byHealth
		}
		return ""
	})
	return Route{
		Candidates: r.order(chosen.offers, call, mode), LeftOut: chosen.left,
		Rules: fmt.Sprintf("%s@%d", call.Area, view.Rules.Revision),
	}, nil
}

// order puts the best or the cheapest model first. What is equal is decided by cost, then by the time
// that the models take, and last by the name, so that the order never depends on chance.
func (r *Router) order(offers []Offer, call Call, mode string) []Candidate {
	candidates := make([]Candidate, len(offers))
	latency := make(map[string]time.Duration, len(offers))
	for index, offer := range offers {
		candidates[index] = Candidate{
			Offer: offer, Score: offer.Model.Quality[call.Task], Cost: offer.Model.Prices.Cost(call.Input, call.Output),
		}
		latency[offer.Model.ID] = r.Health.Latency(offer.Model.ID)
	}
	slices.SortFunc(candidates, func(a, b Candidate) int {
		if quality := cmp.Compare(b.Score, a.Score); mode != cheapest && quality != 0 {
			return quality
		}
		return cmp.Or(cmp.Compare(a.Cost, b.Cost), cmp.Compare(latency[a.Model.ID], latency[b.Model.ID]),
			strings.Compare(a.Model.ID, b.Model.ID))
	})
	return candidates
}

// only leaves the model with a name.
func (s *selection) only(name string) {
	s.offers = slices.DeleteFunc(s.offers, func(offer Offer) bool { return offer.Model.ID != name })
	if len(s.offers) == 0 {
		s.left = append(s.left, LeftOut{name, byName})
	}
}
