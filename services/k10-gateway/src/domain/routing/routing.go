// Package routing finds the models that may take a call and brings them into an order (K10 LLD 3.1 and
// 3.2). It asks other components through ports and does no I/O itself. A model is a candidate only if
// the catalogue, the rules of the area, the registry (K04) and the access decision (K03) all agree;
// without an answer of one of them there is no candidate at all.
package routing

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// Reasons why a model may not take a call, as the evidence names them (K10 LLD 3.6).
const (
	byCapability = "capability"
	byContext    = "context"
	byRule       = "rule"
	byAdmission  = "admission"
	byDataClass  = "data_class"
	byDecision   = "denied"
	byScore      = "unmeasured"
	byFloor      = "floor"
	byHealth     = "health"
	byName       = "unknown"
)

// The data classes from which on a model may get personal data without a mask (K10 LLD 4).
const (
	restricted      = "restricted"
	personalSpecial = "personal-special"
)

// Call is what the choice of a model depends on.
type Call struct {
	// Task is the task type; empty means a question about models for any task.
	Task      string
	DataClass string
	Area      wire.Area
	Person    wire.Pseudonym
	// Session holds the marks of an agent session, or nothing.
	Session *Session
	// Features are the capabilities that the call needs besides the one of its task type.
	Features []string
	// Input is the estimated number of tokens that go in, Output that of the longest answer.
	Input, Output int
	// Longest is the estimate for the longest of several texts that the model takes one by one. It is
	// zero when everything goes in together.
	Longest int
	// Hint is the mode that the caller wants, or nothing.
	Hint string
}

// Session says what an agent session has touched so far (I-07).
type Session struct{ UntrustedInput, SensitiveData, ExternalEffect bool }

// Offer is a model that may take a call.
type Offer struct {
	Model    catalogue.Model
	Provider catalogue.Provider
	// DataClasses are those that the catalogue and the admission leave the model.
	DataClasses []string
}

// Unmasked reports whether the model may get personal data as it is (K10 LLD 4).
func (o Offer) Unmasked() bool {
	return slices.Contains(o.DataClasses, restricted) || slices.Contains(o.DataClasses, personalSpecial)
}

// LeftOut is a model that may not take a call, with the first reason that was found.
type LeftOut struct{ Model, Reason string }

// Admission is what K04 says about a model in an area.
type Admission struct {
	Admitted bool
	// DataClasses are all that the model may receive there.
	DataClasses []string
}

// Admissions asks K04. The answers have the order of the models.
type Admissions interface {
	Of(ctx context.Context, area wire.Area, models []string) ([]Admission, error)
}

// Rights asks K03 which of the models the person or agent behind a call may use for its data class.
// The answers have the order of the offers.
type Rights interface {
	MayUse(ctx context.Context, call Call, offers []Offer) ([]bool, error)
}

// People asks K02 for the groups of a person.
type People interface {
	Groups(ctx context.Context, person wire.Pseudonym) ([]string, error)
}

// Router chooses models.
type Router struct {
	Admissions Admissions
	Rights     Rights
	People     People
	Health     Health
}

// Usable returns the models that may take a call, in the order of the catalogue, and those that may
// not. What costs nothing is checked first; K04 and K03 are asked only about the models that are left.
func (r *Router) Usable(ctx context.Context, view *catalogue.View, call Call) ([]Offer, []LeftOut, error) {
	guide, err := r.guide(ctx, view.Rules, call)
	if err != nil {
		return nil, nil, err
	}
	chosen := &selection{offers: standing(view)}
	chosen.keep(func(_ int, offer Offer) string { return unfit(offer.Model, call, guide) })
	if err := r.permit(ctx, chosen, call); err != nil {
		return nil, nil, err
	}
	return chosen.offers, chosen.left, nil
}

// permit leaves the models that K04 has admitted and K03 allows.
func (r *Router) permit(ctx context.Context, chosen *selection, call Call) error {
	if err := r.admit(ctx, chosen, call); err != nil {
		return err
	}
	return r.decide(ctx, chosen, call)
}

// admit leaves the models that K04 has admitted in the area for the data class of the call. An
// admission can only take data classes away.
func (r *Router) admit(ctx context.Context, chosen *selection, call Call) error {
	if len(chosen.offers) == 0 {
		return nil
	}
	admissions, err := r.Admissions.Of(ctx, call.Area, chosen.models())
	if err != nil {
		return err
	}
	for index, admission := range admissions {
		offer := &chosen.offers[index]
		offer.DataClasses = common(offer.Model.DataClasses, admission.DataClasses)
	}
	chosen.keep(func(index int, offer Offer) string {
		switch {
		case !admissions[index].Admitted:
			return byAdmission
		case !slices.Contains(offer.DataClasses, call.DataClass):
			return byDataClass
		}
		return ""
	})
	return nil
}

// decide leaves the models that K03 allows (I-19).
func (r *Router) decide(ctx context.Context, chosen *selection, call Call) error {
	if len(chosen.offers) == 0 {
		return nil
	}
	allowed, err := r.Rights.MayUse(ctx, call, chosen.offers)
	if err != nil {
		return err
	}
	chosen.keep(func(index int, _ Offer) string {
		if !allowed[index] {
			return byDecision
		}
		return ""
	})
	return nil
}

// unfit says why a model cannot take a call by what the catalogue has about it, or nothing.
func unfit(model catalogue.Model, call Call, guide guidance) string {
	for _, capability := range call.capabilities() {
		if !slices.Contains(model.Capabilities, capability) {
			return byCapability
		}
	}
	tooLong := model.MaxOutputTokens > 0 && call.Output > model.MaxOutputTokens
	if tooLong || call.window() > model.ContextWindow {
		return byContext
	}
	if !guide.allows(model) {
		return byRule
	}
	return ""
}

// standing returns the models that nobody has withdrawn, neither themselves nor their provider. It leaves out
// those of a provider that is called a part of the installation and is none, because they would get texts that
// must not leave.
func standing(view *catalogue.View) []Offer {
	providers := make(map[string]catalogue.Provider, len(view.Providers))
	for _, provider := range view.Providers {
		providers[provider.ID] = provider
	}
	var offers []Offer
	for _, model := range view.Models {
		provider, known := providers[model.Provider]
		if known && provider.State != catalogue.Withdrawn && model.State != catalogue.Withdrawn &&
			!provider.Misplaced() {
			offers = append(offers, Offer{Model: model, Provider: provider, DataClasses: model.DataClasses})
		}
	}
	return offers
}

// common returns what is in both lists, in the order of the first.
func common(first, second []string) []string {
	return slices.DeleteFunc(slices.Clone(first), func(each string) bool { return !slices.Contains(second, each) })
}

// selection are the models that are still possible, and those that are not any more.
type selection struct {
	offers []Offer
	left   []LeftOut
}

// keep leaves the offers without a reason against them.
func (s *selection) keep(against func(index int, offer Offer) string) {
	remaining := make([]Offer, 0, len(s.offers))
	for index, offer := range s.offers {
		if reason := against(index, offer); reason != "" {
			s.left = append(s.left, LeftOut{offer.Model.ID, reason})
			continue
		}
		remaining = append(remaining, offer)
	}
	s.offers = remaining
}

// models returns the identifiers of the offers.
func (s *selection) models() []string {
	identifiers := make([]string, len(s.offers))
	for index, offer := range s.offers {
		identifiers[index] = offer.Model.ID
	}
	return identifiers
}
