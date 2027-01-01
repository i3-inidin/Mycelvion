// Tests of delegations: people let agents act for them over K01, and end that again (K02 LLD part 5, 2).

package main

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// words are what a person says in confidence about a delegation.
const words = "my trip to Tartu"

// signedIn gives the token of a person the session it would come from. It returns the hash of the sign-in.
func (v *visitor) signedIn() wire.Hash {
	v.stage.t.Helper()
	id := string(wire.NewID())
	hash := wire.SHA256([]byte(id))
	execute(v.stage.t, v.stage.inside(), `INSERT INTO session (id, person, client, scope, signed_in, code_hash, ends,
  assertion_hash, class, methods)
VALUES ($1, $2, 's-k01', '{}', $3, $4, now() + interval '1 hour', $5, '1', '{pwd}')`,
		id, string(v.id), time.Unix(v.call.Token.AuthTime, 0), []byte(id), string(hash))
	return hash
}

// letting returns a request in which somebody lets an agent act for them.
func letting(agent agents.Definition) client.Input {
	return client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body: map[string]any{
			"agent": agent.ID, "scopes": []string{"read:space/contracts"},
			"reason": map[string]string{"code": "travel", "text": words}, "task_ref": "T-1",
			"mode": "interactive", "autonomy": "supervised", "expires": wire.At(time.Now().Add(24 * time.Hour)),
		},
	}
}

// lets lets an agent act for the person.
func (v *visitor) lets(agent agents.Definition) (made delegations.Delegation) {
	v.stage.t.Helper()
	if code := v.do("createDelegation", letting(agent), &made); code != "" {
		v.stage.t.Fatal(code)
	}
	return made
}

// theOne returns the parts of a request about a delegation.
func theOne(id wire.ID, query url.Values) client.Input {
	return client.Input{Path: map[string]string{"delegation": string(id)}, Query: query}
}

// reads returns the state of a delegation and the words that somebody sees, or the code of the refusal.
func (v *visitor) reads(id wire.ID) string {
	v.stage.t.Helper()
	var found delegations.Delegation
	if code := v.do("getDelegation", theOne(id, nil), &found); code != "" {
		return code
	}
	said := fmt.Sprint(found.State, " ", found.RevokedReason, " ", found.Reason.Text)
	return strings.Join(strings.Fields(said), " ")
}

// ends ends a delegation in a role.
func (v *visitor) ends(id wire.ID, role string) string {
	v.stage.t.Helper()
	return v.do("revokeDelegation", theOne(id, url.Values{"reason": {role}}), nil)
}

// delegated returns what the evidence chain says about delegations: who, what and why.
func (s *stage) delegated() (found []string) {
	s.t.Helper()
	for _, entry := range s.Chain.Entries("k02.delegation") {
		var fields map[string]any
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		if strings.Contains(string(entry.Fields), words) {
			s.t.Errorf("the evidence chain has what the person says in confidence: %s", entry.Fields)
		}
		found = append(found, fmt.Sprint(entry.Principal, " ", fields["change"], " ", fields["reason"]))
	}
	return found
}

func TestAPersonLetsAnAgentAct(t *testing.T) {
	stage := start(t)
	owner, person, other := stage.somebody("ada"), stage.somebody("mary"), stage.somebody("linus")
	agent := owner.atWork("travel-costs", owner.id)
	wanted := letting(agent)
	if code := person.do("createDelegation", wanted, nil); code != "k02.forbidden.sign_in_too_old" {
		t.Errorf("without a sign-in that K02 knows: %q", code)
	}
	hash := person.signedIn()
	var made delegations.Delegation
	code := person.do("createDelegation", wanted, &made)
	if code != "" || made.Delegator != person.id || made.State != delegations.Active || made.Reason.Text != "" ||
		made.SignIn.Assertion != hash || made.IDM != delegations.Silent || made.Evidence.Sequence == 0 {
		t.Errorf("created %+v, %s", made, code)
	}
	for by, expected := range map[*visitor]string{
		person: "active " + words, owner: "active", other: "k02.invalid.not_found",
	} {
		if found := by.reads(made.ID); found != expected {
			t.Errorf("somebody sees %q instead of %q", found, expected)
		}
	}
	if found := stage.delegated(); !slices.Equal(found, []string{string(person.id) + " created travel"}) {
		t.Errorf("the evidence chain has %v", found)
	}
	stage.wait("the event about the delegation", func() bool {
		return slices.Contains(stage.heard.kinds(), "k02.delegation.created")
	})
	if data := stage.heard.data(t, "k02.delegation.created"); data["delegator"] != string(person.id) ||
		data["agent"] != string(agent.ID) || data["evidence"] == nil {
		t.Errorf("event %v", data)
	}
}

func TestAPersonDelegatesOnceAndOnlyWithTheProof(t *testing.T) {
	stage := start(t)
	person := stage.somebody("ada")
	wanted := letting(person.atWork("travel-costs", person.id))
	person.signedIn()
	stage.Chain.Fail("halted.provider")
	if code := person.do("createDelegation", wanted, nil); code != "k02.halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	stage.Chain.Fail("")
	var made, again delegations.Delegation
	if code := person.do("createDelegation", wanted, &made); code != "" {
		t.Fatal(code)
	}
	if code := person.do("createDelegation", wanted, &again); code != "" || !reflect.DeepEqual(made, again) {
		t.Errorf("the same request again: %+v, %s", again, code)
	}
	if found := stage.delegated(); len(found) != 1 {
		t.Errorf("the evidence chain has %v", found)
	}
}

// What people say in their own words is in the database only sealed.
func TestTheWordsOfAPersonAreSealed(t *testing.T) {
	stage := start(t)
	person := stage.somebody("ada")
	agent := person.atWork("travel-costs", person.id)
	person.signedIn()
	person.lets(agent)
	var stored string
	err := stage.inside().Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT d::text FROM delegation d").Scan(&stored)
	})
	if err != nil || !strings.Contains(stored, "wrapped") || strings.Contains(stored, words) {
		t.Errorf("stored %s, %v", stored, err)
	}
}

func TestWhoReadsADelegationWithoutAPerson(t *testing.T) {
	stage := start(t)
	person, other := stage.somebody("ada"), stage.somebody("mary")
	agent := person.atWork("travel-costs", person.id)
	person.signedIn()
	made := person.lets(agent)
	asks := func(component, purpose string) string {
		ctx, cancel := callctx.With(t.Context(), callctx.NewCall(purpose))
		defer cancel()
		var found delegations.Delegation
		if code := stage.call(ctx, component, "getDelegation", theOne(made.ID, nil), &found); code != "" {
			return code
		}
		return string(found.State) + found.Reason.Text
	}
	for _, test := range []struct{ component, purpose, expected string }{
		{"k06", "system.agent-sessions", "active"}, {"k07", "system.agent-sessions", "active"},
		{"k06", "system.messages", "k02.forbidden.denied"}, {"k01", "system.agent-sessions", "k02.forbidden.denied"},
	} {
		if found := asks(test.component, test.purpose); found != test.expected {
			t.Errorf("%s for %s gets %q instead of %q", test.component, test.purpose, found, test.expected)
		}
	}
	query := url.Values{"delegation": {string(made.ID)}}
	if found, code := stage.ask("k03", person.id, query); code != "" || found.Delegation == nil ||
		found.Delegation.ID != made.ID || found.Delegation.State != "active" {
		t.Errorf("K03 learns %+v, %s", found, code)
	}
	if found, code := stage.ask("k03", other.id, query); code != "" || found.Delegation != nil {
		t.Errorf("K03 takes the delegation of somebody else for theirs: %+v, %s", found, code)
	}
}

func TestADelegationEndsAtOnce(t *testing.T) {
	stage := start(t)
	owner, person, other := stage.somebody("ada"), stage.somebody("mary"), stage.somebody("linus")
	agent := owner.atWork("travel-costs", owner.id)
	person.signedIn()
	first, second, third := person.lets(agent), person.lets(agent), person.lets(agent)
	stage.Chain.Fail("halted.provider")
	if code := person.ends(first.ID, "delegator"); code != "k02.halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	stage.Chain.Fail("")
	if found := person.reads(first.ID); found != "active "+words {
		t.Errorf("without a proof it is %q", found)
	}
	if code := other.ends(first.ID, "admin"); code != "k02.invalid.not_found" {
		t.Errorf("somebody else: %q", code)
	}
	stage.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == other.id && asked.Action == "identity.manage"
	})
	for range 2 {
		if codes := person.ends(first.ID, "delegator") + owner.ends(second.ID, "responsible") +
			other.ends(third.ID, "admin"); codes != "" {
			t.Errorf("ended with %q", codes)
		}
	}
	if found := person.reads(second.ID); found != "revoked responsible "+words {
		t.Errorf("ended as %q", found)
	}
	stage.endedBy(person, owner, other)
	if cut, err := stage.revocations.RevokedBefore(t.Context(), "delegation", string(first.ID)); err != nil ||
		cut.IsZero() {
		t.Errorf("cut off before %s, %v", cut, err)
	}
	var left, all []delegations.Delegation
	if code := person.do("listDelegations", client.Input{}, &left); code != "" || len(left) != 0 {
		t.Errorf("still open: %+v, %s", left, code)
	}
	query := client.Input{Query: url.Values{"active": {"false"}, "agent": {string(agent.ID)}, "limit": {"2"}}}
	if code := owner.do("listDelegations", query, &all); code != "" || len(all) != 2 || all[0].Reason.Text != "" {
		t.Errorf("the owner of the agent sees %+v, %s", all, code)
	}
}

// endedBy checks that three delegations of a person have ended, each once: by themselves, by the owner of the
// agent, and by an administrator.
func (s *stage) endedBy(person, owner, administrator *visitor) {
	s.t.Helper()
	created := string(person.id) + " created travel"
	expected := []string{
		created, created, created, string(person.id) + " revoked delegator",
		string(owner.id) + " revoked responsible", string(administrator.id) + " revoked admin",
	}
	if found := s.delegated(); !slices.Equal(found, expected) {
		s.t.Errorf("the evidence chain has %v", found)
	}
	s.wait("the events about the ends", func() bool {
		kinds := strings.Join(s.heard.kinds(), " ")
		return strings.Count(kinds, "k02.delegation.revoked") == 3 && strings.Count(kinds, "k02.revocation") == 3
	})
}

// causes are what makes K02 end a delegation by itself: something happens to mary or to the agent of ada.
var causes = map[delegations.End]func(stage *stage, owner, person *visitor, agent agents.Definition){
	delegations.Deprovisioned: func(stage *stage, _, _ *visitor, _ agents.Definition) {
		subject := directory.Subject{Issuer: issuer, ID: "mary"}
		if _, err := stage.directory.Remove(servicetest.Run(stage.t), subject, directory.SCIM); err != nil {
			stage.t.Fatal(err)
		}
	},
	delegations.AreaChange: func(stage *stage, _, _ *visitor, _ agents.Definition) {
		stage.observe(employee("mary", true, "g-trade"))
	},
	delegations.AgentRetired: func(stage *stage, owner, _ *visitor, agent agents.Definition) {
		if _, code := owner.change(agent, map[string]any{"state": "retired"}); code != "" {
			stage.t.Fatal(code)
		}
	},
	delegations.Erasure: func(stage *stage, _, person *visitor, _ agents.Definition) {
		stage.k17.Confirmed(stage.t, stage.k17.Open(stage.t, privacy.Erasure, person.id), 1)
	},
}

// K02 ends by itself what somebody must not have any more, and says why.
func TestDelegationsEndWithWhatTheyRestOn(t *testing.T) {
	for reason, happens := range causes {
		t.Run(string(reason), func(t *testing.T) {
			stage := start(t)
			owner, person := stage.somebody("ada"), stage.somebody("mary")
			agent := owner.atWork("travel-costs", owner.id)
			person.signedIn()
			made := person.lets(agent)
			happens(stage, owner, person, agent)
			if found := owner.reads(made.ID); found != "revoked "+string(reason) {
				t.Errorf("it is %q", found)
			}
			expected := []string{
				string(person.id) + " created travel", string(person.id) + " revoked " + string(reason),
			}
			stage.wait("the entry about the end", func() bool { return slices.Equal(stage.delegated(), expected) })
			stage.wait("the event about the end", func() bool {
				return slices.Contains(stage.heard.kinds(), "k02.delegation.revoked")
			})
			if data := stage.heard.data(t, "k02.delegation.revoked"); data["reason"] != string(reason) {
				t.Errorf("event %v", data)
			}
		})
	}
}

// Somebody who is suspended comes back to what they have delegated: K03 allows nothing meanwhile.
func TestADelegationOutlastsASuspension(t *testing.T) {
	stage := start(t)
	owner, person := stage.somebody("ada"), stage.somebody("mary")
	agent := owner.atWork("travel-costs", owner.id)
	person.signedIn()
	made := person.lets(agent)
	stage.observe(employee("mary", false, "g-works"))
	stage.observe(employee("mary", true, "g-works"))
	if found := owner.reads(made.ID); found != "active" {
		t.Errorf("it is %q", found)
	}
}

// A person gets what they have delegated, with their own words.
func TestAPersonGetsTheirDelegations(t *testing.T) {
	stage := start(t)
	owner, person := stage.somebody("ada"), stage.somebody("mary")
	agent := owner.atWork("travel-costs", owner.id)
	person.signedIn()
	made := person.lets(agent)
	listed := stage.exported(person.id)[0].Agents
	if len(listed) != 1 || listed[0].ID != agent.ID || listed[0].Owner || len(listed[0].Delegations) != 1 ||
		listed[0].Delegations[0].ID != made.ID || listed[0].Delegations[0].Reason.Text != words {
		t.Errorf("exported %+v", listed)
	}
	if listed := stage.exported(owner.id)[0].Agents; len(listed) != 1 || len(listed[0].Delegations) != 0 {
		t.Errorf("the owner of the agent gets %+v", listed)
	}
}
