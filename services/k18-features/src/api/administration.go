// The operations with which people see and switch features (K18 LLD part 2, 4.1, 4.2 and 4.4).

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// manage is the right to see and switch a feature in an area.
const manage = "feature.manage"

// Rights asks K03.
type Rights interface {
	// Require returns an error when the answer is no.
	Require(ctx context.Context, question decision.Question) error
	DecideAll(ctx context.Context, action string, resources []decision.Resource) (decision.Batch, error)
}

// administration answers people.
type administration struct {
	catalogue *switches.Catalogue
	switches  *switches.Administration
	rights    Rights
	current   func() error
}

// Administration returns the handlers for people. Current returns an error as long as the stored state
// may differ from the evidence chain; nobody gets to see it then.
func Administration(
	catalogue *switches.Catalogue, changes *switches.Administration, rights Rights, current func() error,
) server.Handlers {
	made := &administration{catalogue, changes, rights, current}
	return server.Handlers{
		"listFeatures": made.list, "getFeature": made.get, "deactivateFeature": made.deactivate,
		"prepareActivation": made.prepare, "confirmActivation": made.confirm,
		"confirmActivationSecondPerson": made.confirmSecond,
	}
}

// Feature is a feature with its state in the area of the token.
type Feature struct {
	switches.Feature

	States []switches.Record `json:"states"`
}

// list returns the features that the person may switch in the area of the token, and what nobody can
// switch.
func (a *administration) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if _, err := person(request); err != nil {
		return nil, err
	}
	area := request.Call.Token.Area
	allowed, err := a.allowed(ctx, area)
	if err != nil {
		return nil, err
	}
	if err := a.known(); err != nil {
		return nil, err
	}
	names := make([]string, len(allowed))
	for index, feature := range allowed {
		names[index] = feature.ID
	}
	states, err := a.switches.States(ctx, names, area)
	if err != nil {
		return nil, err
	}
	for _, state := range states {
		for index := range allowed {
			if allowed[index].ID == state.Feature {
				allowed[index].States = append(allowed[index].States, state)
			}
		}
	}
	return server.JSON(http.StatusOK, struct {
		CatalogueVersion string               `json:"catalogue_version"`
		Features         []Feature            `json:"features"`
		HardLimits       []switches.HardLimit `json:"hard_limits"`
	}{a.catalogue.Version, allowed, a.catalogue.HardLimits}), nil
}

// allowed returns the features that the person may switch in an area. Without any the person is no
// administrator of features, and K03 has the proof of that.
func (a *administration) allowed(ctx context.Context, area wire.Area) ([]Feature, error) {
	resources := make([]decision.Resource, len(a.catalogue.Features))
	for index, feature := range a.catalogue.Features {
		resources[index] = switchOf(feature.ID, area)
	}
	decided, err := a.rights.DecideAll(ctx, manage, resources)
	if err != nil {
		return nil, err
	}
	var allowed []Feature
	for index, may := range decided.Results {
		if may {
			allowed = append(allowed, Feature{Feature: a.catalogue.Features[index]})
		}
	}
	if len(allowed) == 0 {
		return nil, Catalogue.New("forbidden.denied", problem.WithEvidence(decided.Evidence),
			problem.WithCause(errors.New("k03 allows no feature of the area")))
	}
	return allowed, nil
}

// get returns a feature with everything that has happened to it in the area of the token, and what waits
// there for a second person.
func (a *administration) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	feature, _, err := a.about(request)
	if err != nil {
		return nil, err
	}
	if err := a.require(ctx, feature, []wire.Area{area}, false); err != nil {
		return nil, err
	}
	if err := a.known(); err != nil {
		return nil, err
	}
	history, err := a.switches.History(ctx, feature.ID, area)
	if err != nil {
		return nil, err
	}
	waiting, err := a.switches.Waiting(ctx, feature.ID, area)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, struct {
		Feature

		History []switches.Record     `json:"history"`
		Waiting []*switches.Challenge `json:"waiting"`
	}{Feature{feature, history[:min(1, len(history))]}, history, waiting}), nil
}

// deactivate switches a feature off.
func (a *administration) deactivate(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Areas  []wire.Area `json:"areas"`
		Reason string      `json:"reason"`
	}
	if err := request.Decode(&body); err != nil {
		return nil, err
	}
	feature, by, err := a.about(request)
	if err != nil {
		return nil, err
	}
	if err := a.require(ctx, feature, body.Areas, false); err != nil {
		return nil, err
	}
	made, err := a.switches.Deactivate(ctx, switches.Order{
		Feature: feature.ID, Areas: body.Areas, Person: by, Reason: body.Reason,
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, made), nil
}

// about returns the feature of the path and the person behind the call.
func (a *administration) about(request *server.Request) (switches.Feature, wire.Pseudonym, error) {
	by, err := person(request)
	if err != nil {
		return switches.Feature{}, "", err
	}
	feature, exists := a.catalogue.Feature(request.Path["feature"])
	if !exists {
		return feature, "", Catalogue.New("invalid.not_found", problem.WithDetail("feature"))
	}
	return feature, by, nil
}

// require returns nil only when the person may switch the feature in all of the areas. K03 refuses any
// other area than that of the token. Second says that they confirm what somebody else has prepared.
func (a *administration) require(
	ctx context.Context, feature switches.Feature, areas []wire.Area, second bool,
) error {
	for _, area := range areas {
		question := decision.Question{Action: manage, Resource: switchOf(feature.ID, area), SecondPerson: second}
		if err := a.rights.Require(ctx, question); err != nil {
			return err
		}
	}
	return nil
}

// known returns an error as long as K18 cannot say what the state is.
func (a *administration) known() error {
	if err := a.current(); err != nil {
		return Catalogue.New("halted.provider", problem.WithCause(err))
	}
	return nil
}

// person returns who is behind a call. Only people decide about features, so a token that names an
// agent is refused whatever K03 says.
func person(request *server.Request) (wire.Pseudonym, error) {
	token := request.Call.Token
	if _, found := token.Agent(); found || !token.Subject.IsPerson() {
		return "", Catalogue.New("forbidden.denied", problem.WithCause(errors.New("no person acts by themself")))
	}
	return token.Subject, nil
}

// switchOf is what the switch of a feature in an area is for K03 (K03 LLD 4.1).
func switchOf(feature string, area wire.Area) decision.Resource {
	return decision.Resource{
		Type: "Feature", ID: feature + "@" + string(area), Attributes: map[string]any{"area": area},
	}
}
