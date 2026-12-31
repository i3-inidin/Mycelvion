// Tests of what a scope and a step of a plan cover (K03 LLD 3.2).

package decision

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

// target returns a target of a kind that belongs to somebody, or to nobody.
func target(kind string, owner wire.Pseudonym) Resource {
	attributes := map[string]any{"area": "sales", "data_class": "internal", "kind": kind}
	if owner != "" {
		attributes["owner"] = string(owner)
	}
	return Resource{Type: "Target", ID: "graph:" + kind, Attributes: attributes}
}

// Clara leads anna, and nobody leads bob.
func TestScopeCoversModeAndResource(t *testing.T) {
	world := newWorld(t)
	inSpace := document("doc-1")
	inSpace.Attributes["space"] = "contracts"
	space := Resource{Type: "KnowledgeSpace", ID: "contracts"}
	store := Resource{Type: "PersonalStore", ID: string(clara), Attributes: map[string]any{"owner": string(clara)}}
	model := models("internal", "large-3").Resources[0]
	other := Resource{Type: "Agent", ID: string(agent)}
	for _, test := range []struct {
		scope, action string
		resource      Resource
		covered       bool
	}{
		{"read:knowledge", "read", inSpace, true},
		{"read:knowledge", "read", space, true},
		{"read:knowledge", "read", target("calendar", clara), false},
		{"read:knowledge", "write", space, false},
		{"read:space/contracts", "read", inSpace, true},
		{"read:space/contracts", "read", space, true},
		{"read:space/offers", "read", inSpace, false},
		{"read:space/contracts", "read", document("doc-2"), false},
		{"write:space/contracts", "write", space, true},
		{"read:model", "model.use", model, true},
		{"read:knowledge", "model.use", model, false},
		{"read:personal/self", "personal.read", store, true},
		{"read:personal/self", "personal.write", store, false},
		{"write:personal/self", "personal.write", store, true},
		{"read:mailbox/self", "read", target("mailbox", clara), true},
		{"read:mailbox/self", "read", target("mailbox", anna), false},
		{"read:mailbox/self", "read", target("mailbox", ""), false},
		{"read:mailbox/self", "read", target("files", clara), false},
		{"read:target/mailbox", "read", target("mailbox", anna), true},
		{"write:mailbox/self", "mail.send", target("mailbox", clara), true},
		{"change:mailbox/self", "mail.send", target("mailbox", clara), false},
		{"change:calendar/self", "package.change", target("calendar", clara), true},
		{"disclose:calendar/free-busy", "disclose", target("calendar.free-busy", anna), true},
		{"read:calendar/free-busy", "disclose", target("calendar.free-busy", anna), false},
		{"write:ticket/self", "ticket.create", target("ticket", ""), true},
		{"read:absence/team", "read", target("absence", anna), true},
		{"read:absence/team", "read", target("absence", bob), false},
		{"read:absence/team", "read", target("absence", ""), false},
		{"read:hr.leave-request/self", "read", target("hr.leave-request", clara), true},
		{"read:hr.leave-request/team", "read", target("hr.leave-request", anna), true},
		{"disclose:hr.leave-request/requester", "disclose", target("hr.leave-request", anna), true},
		{"read:hr.leave-request/requester", "read", target("hr.leave-request", anna), false},
		{"disclose:calendar/free-busy", "agent.request", other, true},
		{"read:calendar/free-busy", "agent.request", other, false},
		{"read:everything", "read", inSpace, false},
		{"write:knowledge", "halt.release", Resource{Type: "HaltScope", ID: "installation"}, false},
	} {
		asked := newTrial(callOf(clara), Question{Action: test.action, Resources: []Resource{test.resource}}, nil)
		covers := world.engine.covers(world.engine.Schema.Mode(test.action), []string{test.scope})
		if err := asked.learnOwners(t.Context(), world, covers); err != nil {
			t.Fatal(err)
		}
		if covered := asked.isCovered(0, covers); covered != test.covered {
			t.Errorf("%s, %s on %s: covered %t", test.scope, test.action, test.resource.ID, covered)
		}
	}
}

func TestStepIsAboutActionsOfItsKind(t *testing.T) {
	const own = "erp:company-01"
	for _, test := range []struct {
		kind, action, actionType string
		fits                     bool
	}{
		{"read", "read", "", true},
		{"read", "personal.read", "", true},
		{"read", "model.use", "", false},
		{"read", "mail.send", "", false},
		{"deliver", "read", "", true},
		{"deliver", "disclose", "", false},
		{"model_call", "model.use", "", true},
		{"model_call", "read", "", false},
		{"ask", "read", "", true},
		{"ask", "model.use", "", true},
		{"ask", "mail.send", "", false},
		{"disclose", "disclose", "", true},
		{"disclose", "agent.request", "", true},
		{"disclose", "read", "", false},
		{"write", "package.write", "erp.order", true},
		{"write", "package.write", "erp.invoice", false},
		{"write", "package.write", "", false},
		{"write", "read", "", false},
		{"something new", "read", "", false},
	} {
		asked := newTrial(callOf(anna), Question{Action: test.action, ActionType: test.actionType}, nil)
		step := &facts.Step{Kind: test.kind, Action: "erp.order", Target: own}
		if fits := asked.fits(step, own); fits != test.fits {
			t.Errorf("%s for %s %s: %t", test.kind, test.action, test.actionType, fits)
		}
		if asked.fits(step, "erp:company-02") && test.kind == "write" {
			t.Errorf("%s fits another target", test.action)
		}
	}
}
