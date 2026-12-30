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
