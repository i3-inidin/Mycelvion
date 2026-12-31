// Tests that everything K03 tells the rules fits the entity model.

package policy

import (
	"testing"

	"github.com/cedar-policy/cedar-go"
)

func TestEntitiesFitTheModel(t *testing.T) {
	schema := shipped(t).Schema
	for _, entity := range []cedar.Entity{
		Person{ID: anna, State: "active"}.Entity(),
		Person{
			ID: anna, State: "active", Areas: []string{"sales", "desk"}, Groups: []string{"g-1"}, Manager: anna,
		}.Entity(),
		Service{ID: "s-k09", Component: "k09", Areas: []string{"sales"}}.Entity(),
		ServiceAccount{
			ID: "sa-1", State: "active", Areas: []string{"sales"}, Owner: anna, Deputy: anna, Users: "sa-1-users",
			External: true,
		}.Entity(),
		ServiceAccount{ID: "sa-2", State: "active", Owner: anna, Users: "sa-2-users"}.Entity(),
		Agent{
			ID: "a-1", Area: "sales", State: "active", Ceiling: "assist", RiskClass: "limited", Person: anna,
		}.Entity(),
		Agent{ID: "a-2", Area: "sales", State: "active", Ceiling: "assist", RiskClass: "limited"}.Entity(),
		ExternalParty{ID: "x-1", Level: "E1", Channel: "mail", Reference: "4711", Domain: "example.com"}.Entity(),
		ExternalParty{ID: "x-2", Level: "E0", Channel: "voice"}.Entity(),
		Purpose{ID: "audit", DataClasses: []string{"internal"}, Paths: []string{"f"}}.Entity(),
	} {
		if err := schema.validator.Entity(entity); err != nil {
			t.Errorf("%s: %v", entity.UID, err)
		}
	}
}

func TestCircumstancesFitTheModel(t *testing.T) {
	schema := shipped(t).Schema
	amount, second := int64(100), true
	question := cedar.Request{
		Principal: Entity("Person", anna), Action: Action("mail.send"), Resource: Entity("Target", "m-1"),
	}
	few := Circumstances{Area: "sales", Purpose: "act-on-behalf", Path: "h", Autonomy: "person"}
	all := few
	all.Channel, all.DataClass, all.ActionType = "web", "internal", "hr.leave-request"
	all.AmountCents, all.SecondPerson, all.Session = &amount, &second, &Session{UntrustedInput: true}
	all.Agent, all.Intermediary, all.InstructedBy, all.Requester = "a-1", "s-k05", anna, "x-1"
	all.Delegation = &Delegation{ID: "d-1", Mode: "standing", Autonomy: "assist"}
	for name, circumstances := range map[string]Circumstances{"few": few, "all": all} {
		question.Context = circumstances.Context()
		if err := schema.validator.Request(question); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if known := few.Context().Len(); known != 4 {
		t.Errorf("%d values, though only four are known", known)
	}
}
