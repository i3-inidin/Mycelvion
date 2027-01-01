// Tests of what K02 hands over and erases when a person asks for it (K02 LLD 3.7).

package main

import (
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/personal"
)

// left says whether the database has anything about a person besides their pseudonym.
const left = `SELECT EXISTS (SELECT FROM person WHERE pseudonym = $1 AND (state <> 'erased' OR areas <> '{}' OR
    num_nonnulls(subject, names_key, names_wrapped, names, names_fingerprint, user_index, manager) > 0))
  OR EXISTS (SELECT FROM person WHERE manager = $1) OR EXISTS (SELECT FROM membership WHERE person = $1)
  OR EXISTS (SELECT FROM session WHERE person = $1) OR EXISTS (SELECT FROM once WHERE strpos(caller, $1) > 0)
  OR EXISTS (SELECT FROM delegation WHERE delegator = $1 AND
    (revoked_at IS NULL OR num_nonnulls(reason_text, task_ref) > 0))`

// has reports whether there is anything about a person in the database of the unit.
func has(t *testing.T, inside *store.Store, person wire.Pseudonym) (found bool) {
	t.Helper()
	err := inside.Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), left, string(person)).Scan(&found)
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// know lets the directory know somebody with a given pseudonym, who has a session, is a manager and lets an
// agent act for them. K02 itself never gives a pseudonym twice.
func (s *stage) know(inside *store.Store, person wire.Pseudonym) {
	s.t.Helper()
	ctx, id := servicetest.Run(s.t), string(wire.NewID())
	execute(s.t, inside, "DELETE FROM delegation WHERE delegator = $1", string(person))
	execute(s.t, inside, "DELETE FROM person WHERE pseudonym = $1 AND state = 'erased'", string(person))
	made := directory.Person{
		Pseudonym: person, Subject: directory.Subject{Issuer: issuer, ID: id}, State: directory.Active,
		Source: directory.SCIM, Areas: []wire.Area{"works"}, Groups: []string{"g-works"},
	}
	var err error
	if made.Names, err = s.names.Seal(ctx, &made, directory.Names{Display: "Ada Example", User: id}); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.people.Save(ctx, directory.Change{After: made, Source: directory.SCIM}); err != nil {
		s.t.Fatal(err)
	}
	execute(s.t, inside, `INSERT INTO session (id, person, client, scope, signed_in, code_hash, ends)
VALUES ($1, $2, 's-k01', '{}', now(), $3, now() + interval '1 hour')`, id, string(person), []byte(id))
	reports := s.observe(directory.Observation{
		Subject: directory.Subject{Issuer: issuer, ID: "reports to " + id}, Source: directory.SCIM, Active: true,
	})
	execute(s.t, inside, "UPDATE person SET manager = $2 WHERE pseudonym = $1",
		string(reports.Pseudonym), string(person))
	const helper = "a-01h2xcejqtf2nbrexx3vqjhp4z"
	execute(s.t, inside, `INSERT INTO agent_definition (pseudonym, area, name, owner, responsible,
  autonomy_ceiling, max_runtime, allowed_scopes, state, qualification_due, revision)
VALUES ($1, 'works', 'helper', $2, $2, 'assist', 60, '{read:knowledge}', 'draft', now(), 1)
ON CONFLICT (pseudonym) DO NOTHING`, helper, string(reports.Pseudonym))
	hash := string(wire.SHA256([]byte(id)))
	execute(s.t, inside, `INSERT INTO delegation (id, delegator, agent, area, scopes, reason_code, task_ref, mode,
  autonomy, expires, sign_in_hash, signed_in, class, methods, idm_class, evidence_sequence, evidence_hash)
VALUES ($1, $2, $3, 'works', '{read:knowledge}', 'travel', 'T-1', 'interactive', 'assist',
  now() + interval '1 day', $4, now(), '', '{}', 'B', 1, $4)`, id, string(person), helper, hash)
}

func TestK02KeepsTheRulesOfHolders(t *testing.T) {
	stage := start(t)
	inside := stage.inside()
	privacytest.Check(t, stage.Installation, stage.Collector, stage.k17, privacytest.Component{
		Workload: "k02", Address: stage.unit.Address(), Contract: api.Identity, Report: stage.unit.Report,
		Give: func(_ *testing.T, person wire.Pseudonym) { stage.know(inside, person) },
		Has:  func(t *testing.T, person wire.Pseudonym) bool { return has(t, inside, person) },
	})
}

// exported returns the pages that K17 gets for a person who asks for their data.
func (s *stage) exported(person wire.Pseudonym) (pages []personal.Page) {
	s.t.Helper()
	asked := s.k17.Open(s.t, privacy.Access, person)
	if said := s.k17.Confirmed(s.t, asked, 1); said.Result != "done" {
		s.t.Fatalf("confirmed %q", said.Result)
	}
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	input := client.Input{Path: map[string]string{"request": string(asked)}}
	for {
		var page personal.Page
		calls := s.Client("k17", tokens.Provider(s.unit.Address()), nil)
		if _, err := calls.Call(ctx, "exportPerson", input, &page); err != nil {
			s.t.Fatal(err)
		}
		pages = append(pages, page)
		if page.Next == "" {
			return pages
		}
		input.Query = url.Values{"after": {string(page.Next)}}
	}
}

// about returns agents as a text: how the person stands to each, and what they have found out.
func about(listed []personal.Agent) (texts []string) {
	for _, agent := range listed {
		text := fmt.Sprint(agent.Name, " ", agent.Area, " ", agent.State, " ", agent.Owner, " ", agent.Responsible)
		for _, review := range agent.Reviews {
			text += fmt.Sprint(" ", review.Kind, " ", review.Result, " ", !review.Time.IsZero())
		}
		texts = append(texts, text)
	}
	return texts
}

// People get their entry with the names that only K02 has, and which agents they have to do with.
func TestWhatAPersonGets(t *testing.T) {
	stage := start(t)
	owner, overseer, other := stage.somebody("ada"), stage.somebody("grace"), stage.somebody("mary")
	owner.review(owner.create("travel-costs", overseer.id), "qualification", "passed")
	pages := stage.exported(owner.id)
	if len(pages) != 1 || pages[0].Person == nil {
		t.Fatalf("pages %+v", pages)
	}
	entry := *pages[0].Person
	if entry.Created.IsZero() || entry.Updated.IsZero() {
		t.Errorf("times %s, %s", entry.Created, entry.Updated)
	}
	entry.Created, entry.Updated = wire.Timestamp{}, wire.Timestamp{}
	wanted := personal.Person{
		Pseudonym: owner.id, State: directory.Active, Source: directory.SCIM, Issuer: issuer, Subject: "ada",
		Names: directory.Names{Display: "ada Example", User: "ada"},
		Areas: []wire.Area{"works"}, Groups: []string{"g-works"},
	}
	if fmt.Sprint(entry) != fmt.Sprint(wanted) {
		t.Errorf("the entry %+v instead of %+v", entry, wanted)
	}
	for person, expected := range map[*visitor]string{
		owner:    "[travel-costs works draft true false qualification passed true]",
		overseer: "[travel-costs works draft false true]", other: "[]",
	} {
		if found := fmt.Sprint(about(stage.exported(person.id)[0].Agents)); found != expected {
			t.Errorf("agents %s instead of %s", found, expected)
		}
	}
}

// Whoever answers for many agents gets them page by page, and their own entry once.
func TestManyAgentsComeInPages(t *testing.T) {
	stage := start(t)
	person := stage.observe(ada(true, "g-works")).Pseudonym
	execute(t, stage.inside(), `INSERT INTO agent_definition (pseudonym, area, name, owner, responsible,
  autonomy_ceiling, max_runtime, allowed_scopes, state, qualification_due, revision)
SELECT 'a-' || lpad(number::text, 26, '0'), 'works', 'agent ' || number, $1, $1, 'assist', 60, '{}', 'draft', now(), 1
FROM generate_series(1, 201) AS number`, string(person))
	pages := stage.exported(person)
	if len(pages) != 2 || len(pages[0].Agents) != 200 || len(pages[1].Agents) != 1 ||
		pages[1].Agents[0].Name != "agent 201" {
		t.Fatalf("%d pages, %+v", len(pages), pages[len(pages)-1])
	}
	if pages[0].Person == nil || pages[1].Person != nil || pages[1].Sessions != nil {
		t.Error("the entry belongs into the first page only")
	}
}

// gone checks what the other components learn about somebody who has come and was erased.
func (s *stage) gone(person wire.Pseudonym) {
	s.t.Helper()
	cut, err := s.revocations.RevokedBefore(s.t.Context(), "principal", string(person))
	if err != nil || cut.IsZero() {
		s.t.Errorf("cut off before %s, %v", cut, err)
	}
	found, code := s.ask("k17", person, nil)
	if code != "" || found.State != "erased" || len(found.Areas) != 0 {
		s.t.Errorf("facts %+v, %s", found, code)
	}
	s.expect("k02.person.provisioned", "k02.person.deprovisioned", "k02.revocation")
	if data := s.heard.data(s.t, "k02.person.deprovisioned"); data["person"] != string(person) ||
		data["erased"] != true || data["evidence"] == nil || data["revoked_before"] != wire.At(cut).String() {
		s.t.Errorf("event %v", data)
	}
}

// Whoever was erased cannot go on in any session. When the IDM still knows them, they are somebody new.
func TestWhoeverIsErasedIsSomebodyNewAfterwards(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	_, first := door.session(ctx)
	person := door.found().Pseudonym
	if sessions := door.exported(person)[0].Sessions; len(sessions) != 1 || sessions[0].Client != "s-k01" ||
		!sessions[0].Ends.After(time.Now()) {
		t.Errorf("sessions %+v", sessions)
	}
	said := door.k17.Confirmed(t, door.k17.Open(t, privacy.Erasure, person), 1)
	if said.Result != "done" || len(said.Evidence) != 1 {
		t.Errorf("confirmed %+v", said)
	}
	if _, failure := door.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of somebody who was erased: %q", failure)
	}
	door.gone(person)
	if door.found() != nil {
		t.Error("the directory still finds the person by what the IDM calls them")
	}
	door.session(ctx)
	if again := door.found(); again == nil || again.Pseudonym == person {
		t.Errorf("signed in again as %+v", again)
	}
}

// Without the evidence chain nobody is erased, and afterwards the entry of the erasure is the last one
// about the person.
func TestAnErasureWaitsForItsProof(t *testing.T) {
	stage := start(t)
	stage.Chain.Fail("halted.provider")
	person := stage.observe(ada(true, "g-works")).Pseudonym
	request := stage.k17.Open(t, privacy.Erasure, person)
	privacytest.AwaitNotice(t, stage.unit.Report, true)
	if !has(t, stage.inside(), person) {
		t.Error("the person is erased without a proof")
	}
	stage.Chain.Fail("")
	stage.k17.Confirmed(t, request, 1)
	var changes []string
	for _, entry := range stage.Chain.Entries("k02.person") {
		var fields map[string]string
		if err := json.Unmarshal(entry.Fields, &fields); err != nil || entry.Principal != person {
			t.Errorf("entry %+v, %v", entry, err)
		}
		changes = append(changes, fields["change"]+" by "+fields["source"])
	}
	if found := strings.Join(changes, ", "); found != "provisioned by scim, erased by k17" {
		t.Errorf("the evidence chain has %q", found)
	}
}

// K17 needs the tokens of K02 before it is ready, so K02 must not wait for it (I-23).
func TestTheUnitIsReadyWithoutK17(t *testing.T) {
	stage := start(t)
	stage.settings["K17_ADDRESS"] = "https://127.0.0.1:1"
	stage.another(tokenUnit).Address()
}
