// Tests of agents that act for a service account and not for a person (ADR-0025, ADR-0027).

package decision

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

const (
	// visitor is somebody outside who talks to an agent.
	visitor = "x-01h2xcejqtf2nbrexx3vqjhp47"
	// accountReads is a rule of the area that lets the service account read.
	accountReads = `permit (principal == Mycelvion::ServiceAccount::"sa-01h2xcejqtf2nbrexx3vqjhp45",
	action == Mycelvion::Action::"read", resource is Mycelvion::Document);`
)

// organisational turns the call into one of an agent that acts for a service account.
func (w *world) organisational(call callctx.Call, account facts.Account) callctx.Call {
	call.Token.Subject, call.Token.AuthTime = front, 0
	w.people[front] = &facts.Principal{ID: front, State: "active", Areas: []string{"sales"}, Account: account}
	w.acting.Agent.Account = front
	return call
}

func TestServiceAccountActsForItsUsers(t *testing.T) {
	account := facts.Account{Owner: clara, Users: "g-team"}
	for instructor, expected := range map[wire.Pseudonym][]string{
		anna: {"sales.one"}, bob: {"baseline.service-account.instructor"},
	} {
		world := newWorld(t, oneRule(t, accountReads))
		call := world.organisational(world.byAgent("read", "read:knowledge"), account)
		call.Token.Instructor = instructor
		finding := world.decide(call, reading(document("doc-1"))).Findings[0]
		if finding.Allowed != (instructor == anna) || !slices.Equal(finding.Rules, expected) {
			t.Errorf("instructed by %s: %+v", instructor, finding)
		}
	}
}

func TestRequesterFromOutsideTalksToAFrontAgentOnly(t *testing.T) {
	account := facts.Account{Owner: clara, Users: "g-team", External: true}
	party := &facts.Requester{ID: visitor, Level: "E0", Channel: "web-chat"}
	for _, test := range []struct {
		name   string
		class  string
		change func(world *world)
		reason Reason
	}{
		{"public content", "public", func(*world) {}, ""},
		{"internal content", "internal", func(*world) {}, RuleForbids},
		{"nobody K02 knows", "public", func(world *world) { world.acting.Requester = nil }, RequesterUnknown},
		{"another account", "public", func(world *world) {
			world.people[front].Account.External = false
		}, RequesterNotFront},
	} {
		world := newWorld(t, oneRule(t, accountReads))
		call := world.organisational(world.byAgent("read", "read:knowledge"), account)
		call.Purpose, call.Token.Instructor, call.Token.Requester = "customer-service", bob, visitor
		world.acting.Requester = party
		test.change(world)
		page := document("doc-1")
		page.Attributes["data_class"] = test.class
		finding := world.decide(call, reading(page)).Findings[0]
		if finding.Allowed != (test.reason == "") || finding.Reason != test.reason {
			t.Errorf("%s: %+v", test.name, finding)
		}
	}
}
