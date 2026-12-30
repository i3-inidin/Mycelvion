// Package access asks K03 which models a call may use (K10 LLD 3.1; contract k03.decision.v1).
package access

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// Models asks about models with one decision for all, so that one version of the policies holds for
// all of them (I-04).
type Models struct{ Decisions *decision.Client }

// MayUse implements routing.Rights. K03 learns only the data classes that catalogue and admission leave
// a model, and forbids every other one itself.
func (m Models) MayUse(ctx context.Context, call routing.Call, offers []routing.Offer) ([]bool, error) {
	question := decision.BatchQuestion{
		Action: "model.use", DataClass: call.DataClass, Session: (*decision.Session)(call.Session),
		Items: make([]decision.Resource, len(offers)),
	}
	for index, offer := range offers {
		question.Items[index] = decision.Resource{Type: "Model", ID: offer.Model.ID, Attributes: map[string]any{
			"data_classes": offer.DataClasses, "location": offer.Provider.Location,
		}}
	}
	decided, err := m.Decisions.DecideBatch(ctx, question)
	return decided.Results, err
}
