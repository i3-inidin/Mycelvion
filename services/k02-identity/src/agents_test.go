// Tests of agents and those who answer for them: people work over K01, K03 and K04 are stand-ins (K02 LLD
// part 5, 4).

package main

import (
	"encoding/json/v2"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/registry/registrytest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

// draft returns what an owner says about a new agent.
func draft(name string, owner, responsible wire.Pseudonym) map[string]any {
	return map[string]any{
		"name": name, "owner": owner, "responsible": responsible, "area": "works",
		"autonomy_ceiling": "supervised", "max_runtime": "PT1H", "allowed_scopes": []string{"read:space/contracts"},
	}
}

// create creates a draft that has an entry in the registry.
func (v *visitor) create(name string, responsible wire.Pseudonym) agents.Definition {
	v.stage.t.Helper()
	wanted := draft(name, v.id, responsible)
	wanted["admission_ref"] = wire.NewID()
	input := request(agents.Definition{}, wanted)
	delete(input.Header, "If-Match")
	var made agents.Definition
	if code := v.do("createAgent", input, &made); code != "" {
		v.stage.t.Fatal(code)
	}
	return made
}

// change changes an agent and returns it with the code of the refusal.
func (v *visitor) change(agent agents.Definition, wanted map[string]any) (agents.Definition, string) {
	v.stage.t.Helper()
	var changed agents.Definition
	code := v.do("changeAgent", v.patch(agent, wanted), &changed)
	return changed, code
}

// review records a review of an agent.
func (v *visitor) review(agent agents.Definition, kind, result string) agents.Review {
	v.stage.t.Helper()
	input := request(agent, map[string]string{"kind": kind, "result": result})
	delete(input.Header, "If-Match")
	var made agents.Review
	if code := v.do("recordReview", input, &made); code != "" {
		v.stage.t.Fatal(code)
	}
	return made
}

// admit lets K04 admit an agent.
func (s *stage) admit(agent agents.Definition) {
	s.k04.Admit(registrytest.Agent{
		Entry: agent.Entry, Area: agent.Area, Manifest: registrytest.Manifest(),
		Limits: map[string]any{"autonomy_ceiling": "supervised", "max_runtime": "PT2H"},
	})
}

// atWork returns an agent that is active.
func (v *visitor) atWork(name string, responsible wire.Pseudonym) agents.Definition {
	v.stage.t.Helper()
	made := v.create(name, responsible)
	v.review(made, "qualification", "passed")
	v.stage.admit(made)
	made.Revision++
	active, code := v.change(made, map[string]any{"state": "active"})
	if code != "" || active.State != agents.Active {
		v.stage.t.Fatalf("%+v, %s", active, code)
	}
	return active
}

// hasAgent returns an active agent of the person, for which somebody else is responsible: nobody confirms their own
// qualification.
func (v *visitor) hasAgent() agents.Definition {
	v.stage.t.Helper()
	return v.atWork("travel-costs", v.stage.somebody("grace").id)
}

// learns returns what K03 learns about an agent.
func (s *stage) learns(agent wire.Pseudonym) string {
	s.t.Helper()
	var answer struct {
		Kind   string         `json:"kind"`
		State  string         `json:"state"`
		Areas  []string       `json:"areas"`
		Before wire.Timestamp `json:"revoked_before"`
		Agent  struct {
			Ceiling string   `json:"autonomy_ceiling"`
			Blocked []string `json:"blocked"`
			Entry   string   `json:"admission_ref"`
		} `json:"agent"`
	}
	code := s.call(servicetest.Run(s.t), "k03", "getFacts", client.Input{
		Path: map[string]string{"principal": string(agent)},
	}, &answer)
	if code != "" {
		return code
	}
	return fmt.Sprint(answer.Kind, " ", answer.State, answer.Areas, answer.Agent.Ceiling, answer.Agent.Blocked,
		" cut off: ", !answer.Before.IsZero(), ", registered: ", answer.Agent.Entry != "")
}

func TestAnAgentComesToWork(t *testing.T) {
	stage := start(t)
	owner, overseer := stage.somebody("ada"), stage.somebody("grace")
	made := owner.create("travel-costs", overseer.id)
	if made.State != agents.Draft || made.Owner != owner.id || made.Revision != 1 {
		t.Errorf("created %+v", made)
	}
	if found := stage.learns(made.ID); found !=
		"agent draft[works]supervised[review_overdue] cut off: false, registered: true" {
		t.Errorf("K03 learns %s", found)
	}
	begin := map[string]any{"state": "active"}
	if _, code := owner.change(made, begin); code != "k02.conflict.state" {
		t.Errorf("nobody has reviewed who oversees the agent: %q", code)
	}
	review := owner.review(made, "qualification", "passed")
	if review.Agent != made.ID || review.Reviewer != owner.id || time.Until(review.Due.Time) < 179*24*time.Hour {
		t.Errorf("review %+v", review)
	}
	made.Revision++
	if _, code := owner.change(made, begin); code != "k02.conflict.state" {
		t.Errorf("K04 does not admit the agent: %q", code)
	}
	stage.admit(made)
	active, code := owner.change(made, begin)
	if code != "" || active.State != agents.Active || active.Oversight.IsZero() || active.Revision != 3 {
		t.Errorf("at work %+v, %s", active, code)
	}
	if found := stage.learns(made.ID); found != "agent active[works]supervised[] cut off: false, registered: true" {
		t.Errorf("K03 learns %s", found)
	}
	stage.expect("k02.person.provisioned", "k02.person.provisioned",
		"k02.agent.changed", "k02.agent.changed", "k02.agent.changed")
	stage.recorded(owner.id, overseer.id, "created", "review", "activated")
}

// recorded checks what the evidence chain says about the only agent of a test: who has decided, and who
// answers for the agent.
func (s *stage) recorded(owner, responsible wire.Pseudonym, changes ...string) {
	s.t.Helper()
	var found []string
	for _, entry := range s.Chain.Entries("k02.agent") {
		var fields map[string]any
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		found = append(found, fmt.Sprint(fields["change"]))
		if entry.Principal != owner || len(entry.Persons) != 2 || entry.Persons[0].Pseudonym != owner ||
			entry.Persons[1].Pseudonym != responsible {
			s.t.Errorf("entry about %s by %s: %+v", fields["change"], entry.Principal, entry.Persons)
		}
	}
	if !slices.Equal(found, changes) {
		s.t.Errorf("recorded %v, expected %v", found, changes)
	}
}

func TestAStoppedAgentIsCutOff(t *testing.T) {
	stage := start(t)
	owner, overseer := stage.somebody("ada"), stage.somebody("grace")
	active := owner.atWork("travel-costs", overseer.id)
	stopped, code := overseer.change(active, map[string]any{"state": "suspended"})
	if code != "" || stopped.State != agents.Suspended || stopped.RevokedBefore.IsZero() {
		t.Fatalf("stopped %+v, %s", stopped, code)
	}
	if found := stage.learns(active.ID); found != "agent suspended[works]supervised[] cut off: true, registered: true" {
		t.Errorf("K03 learns %s", found)
	}
	var list struct {
		Entries []struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		} `json:"entries"`
	}
	since := url.Values{"since": {wire.At(time.Now().Add(-time.Minute)).String()}}
	if code := stage.call(servicetest.Run(t), "k09", "listRevocations", client.Input{Query: since}, &list); code != "" {
		t.Fatal(code)
	}
	if len(list.Entries) != 1 || list.Entries[0].Kind != "agent" || list.Entries[0].ID != string(active.ID) {
		t.Errorf("cut off %+v", list.Entries)
	}
	stage.wait("the event about the cut-off", func() bool {
		return slices.Contains(stage.heard.kinds(), "k02.revocation")
	})
	if _, code := overseer.change(stopped, map[string]any{"state": "retired"}); code != "k02.forbidden.denied" {
		t.Errorf("the responsible person ends the agent: %q", code)
	}
	if retired, code := owner.change(stopped, map[string]any{"state": "retired"}); code != "" ||
		retired.State != agents.Retired {
		t.Errorf("the owner ends the agent: %+v, %s", retired, code)
	}
}

func TestADecisionTakesEffectOnceAndOnlyWithItsProof(t *testing.T) {
	stage := start(t)
	owner := stage.somebody("ada")
	made := owner.create("travel-costs", owner.id)
	input := owner.patch(made, map[string]any{"name": "travel"})
	stage.Chain.Fail("halted.provider")
	if code := owner.do("changeAgent", input, nil); code != "k02.halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	stage.Chain.Fail("")
	var first, again agents.Definition
	if code := owner.do("changeAgent", input, &first); code != "" || first.Name != "travel" || first.Revision != 2 {
		t.Errorf("changed %+v, %s", first, code)
	}
	if code := owner.do("changeAgent", input, &again); code != "" || !reflect.DeepEqual(again, first) {
		t.Errorf("the same request again: %+v, %s", again, code)
	}
	if entries := stage.Chain.Entries("k02.agent"); len(entries) != 2 {
		t.Errorf("%d entries about one agent that was created and changed", len(entries))
	}
	other := owner.patch(made, map[string]any{"name": "costs"})
	other.Header = input.Header
	if code := owner.do("changeAgent", other, nil); code != "k02.conflict.idempotency" {
		t.Errorf("another request with the same key: %q", code)
	}
	if _, code := owner.change(made, map[string]any{"name": "costs"}); code != "k02.conflict.changed_meanwhile" {
		t.Errorf("a change of an older revision: %q", code)
	}
	twin := request(agents.Definition{}, draft("travel", owner.id, owner.id))
	delete(twin.Header, "If-Match")
	if code := owner.do("createAgent", twin, nil); code != "k02.conflict.known_already" {
		t.Errorf("two agents with one name: %q", code)
	}
}

func TestK03DecidesAboutAdministrators(t *testing.T) {
	stage := start(t)
	owner, administrator := stage.somebody("ada"), stage.somebody("linus")
	made := owner.create("travel-costs", owner.id)
	rename := map[string]any{"name": "travel"}
	if _, code := administrator.change(made, rename); code != "k02.invalid.not_found" {
		t.Errorf("a draft of somebody else is known: %q", code)
	}
	stage.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == administrator.id && asked.Caller == "k02" && asked.Action == "identity.manage" &&
			asked.Resource.Type == "IdentityScope" && asked.Resource.ID == "works" &&
			asked.Resource.Attributes["area"] == "works"
	})
	if changed, code := administrator.change(made, rename); code != "" || changed.Name != "travel" {
		t.Errorf("an administrator: %+v, %s", changed, code)
	}
	stage.Rules.Fail("halted.provider")
	made.Revision++
	if _, code := administrator.change(made, map[string]any{"name": "costs"}); code != "k02.halted.provider" {
		t.Errorf("without K03: %q", code)
	}
	if _, code := owner.change(made, map[string]any{"name": "costs"}); code != "" {
		t.Errorf("the owner needs no decision of K03: %q", code)
	}
	if found := stage.exchanges(); !slices.Contains(found, string(administrator.id)+" token_exchange k03 issued") {
		t.Errorf("K03 was asked without a token of the person: %v", found)
	}
}
