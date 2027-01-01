// Tests of legal holds as K01 and the holders use them (K17 LLD 3.1).

package main

import (
	"encoding/json/v2"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// hold is what K01 gets about a legal hold.
type hold struct {
	ID        wire.ID          `json:"id"`
	State     string           `json:"state"`
	Case      string           `json:"case_reference"`
	Persons   []wire.Pseudonym `json:"persons"`
	ReviewDue wire.Timestamp   `json:"review_due"`
	Steps     []struct {
		Change        string         `json:"change"`
		By            wire.Pseudonym `json:"by"`
		Justification string         `json:"justification"`
	} `json:"steps"`
}

// matter is the case of the tests, and grounds is a justification. Both stay in K17.
const (
	matter  = "Case 2026/17 Smith"
	grounds = "Smith has filed a suit"
)

// stranger is a pseudonym that K02 does not know, e.g. one with a typing error.
const stranger wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp49"

// proposal is a hold on data of K12 and K16 about some people.
func proposal(persons ...wire.Pseudonym) map[string]any {
	return map[string]any{"case_reference": matter, "persons": persons, "holders": []string{"k16", "k12"}}
}

// propose lets Lena propose a hold.
func (s *stage) propose(persons ...wire.Pseudonym) (made hold) {
	s.t.Helper()
	if code := s.call(lena, "proposeLegalHold", sends(nil, proposal(persons...)), &made); code != "" {
		s.t.Fatalf("propose: %q", code)
	}
	return made
}

// decides sends the decision of a person about a hold.
func (s *stage) decides(person wire.Pseudonym, id wire.ID, decision string, answer any) string {
	s.t.Helper()
	body := map[string]any{"decision": decision, "justification": grounds}
	return s.call(person, "decideLegalHold", sends(map[string]string{"hold": string(id)}, body), answer)
}

// decided does the same and expects that it works.
func (s *stage) decided(person wire.Pseudonym, id wire.ID, decision, state string) (after hold) {
	s.t.Helper()
	if code := s.decides(person, id, decision, &after); code != "" || after.State != state {
		s.t.Fatalf("%s: %q, %q instead of %q", decision, code, after.State, state)
	}
	return after
}

// kept says what a component learns when it asks for legal holds of a person.
func (s *stage) kept(component string, person wire.Pseudonym) string {
	s.t.Helper()
	var found []map[string]any
	if code := s.ask(component, "checkLegalHolds", about(person), &found); code != "" {
		s.t.Fatalf("legal holds of %s: %q", person, code)
	}
	lines := make([]string, len(found))
	for index, each := range found {
		delete(each, "id")
		text, err := json.Marshal(each, json.Deterministic(true))
		if err != nil {
			s.t.Fatal(err)
		}
		lines[index] = string(text)
	}
	return strings.Join(lines, " ")
}

// changes returns the changes of holds in the evidence chain.
func (s *stage) changes() []string {
	s.t.Helper()
	var found []string
	for _, entry := range s.Chain.Entries("k17.legal-hold") {
		var fields struct {
			Change  string    `json:"change"`
			Persons int       `json:"persons_count"`
			Reason  wire.Hash `json:"reason_hash"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		given := fields.Reason == wire.SHA256([]byte(grounds))
		found = append(found, fmt.Sprintf("%s %d %t", fields.Change, fields.Persons, given))
		if strings.Contains(string(entry.Fields), "Smith") || len(entry.Persons) > 0 {
			s.t.Errorf("the entry says too much: %s", entry.Fields)
		}
	}
	return found
}

// keeping is what a component learns about a hold in force: nothing about the case or the people.
const keeping = `{"holders":["k12","k16"],"since":"2026-01-14T12:00:00.000Z"}`

// It takes two people to keep data. Holders and K18 learn nothing about the case.
func TestTwoPeopleSetALegalHold(t *testing.T) {
	s := start(t)
	made := s.propose(mats, mia)
	if made.State != "proposed" || made.Case != matter || !slices.Equal(made.Persons, []wire.Pseudonym{mia, mats}) {
		t.Errorf("proposed: %+v", made)
	}
	if found := s.kept("k16", mia); found != "" {
		t.Errorf("a proposal keeps data: %s", found)
	}
	if code := s.decides(lena, made.ID, "confirm", nil); code != "forbidden.second_person" {
		t.Errorf("Lena confirms her own proposal: %q", code)
	}
	s.Chain.Only(t, "system.refused")
	s.decided(lars, made.ID, "confirm", "active")
	for _, component := range []string{"k16", "k18"} {
		if found := s.kept(component, mia); found != keeping {
			t.Errorf("%s learns %s", component, found)
		}
	}
	// No hold can name an external party. Their rings in the evidence chain end like those of people, so K13 and
	// K18 ask for them, too.
	for _, other := range []wire.Pseudonym{lena, "x-01h2xcejqtf2nbrexx3vqjhp41"} {
		if found := s.kept("k18", other); found != "" {
			t.Errorf("the data of %s are kept: %s", other, found)
		}
	}
	if found := s.changes(); !slices.Equal(found, []string{"proposed 2 false", "confirmed 2 true"}) {
		t.Errorf("evidence %q", found)
	}
	s.silent()
}

// It takes two people to let data go, too. A refused release changes nothing.
func TestTwoPeopleReleaseALegalHold(t *testing.T) {
	s := start(t)
	made := s.propose(mats, mia)
	s.decided(lars, made.ID, "confirm", "active")
	s.decided(lars, made.ID, "propose_release", "release_proposed")
	s.decided(lena, made.ID, "reject", "active")
	s.decided(lena, made.ID, "propose_release", "release_proposed")
	if found := s.kept("k16", mats); found != keeping {
		t.Errorf("before the release is confirmed: %s", found)
	}
	after := s.decided(lars, made.ID, "confirm_release", "released")
	if found := s.kept("k16", mia); found != "" {
		t.Errorf("a released hold keeps data: %s", found)
	}
	last := after.Steps[len(after.Steps)-1]
	if len(after.Steps) != 6 || last.By != lars || last.Justification != grounds {
		t.Errorf("history: %+v", after.Steps)
	}
	if code := s.decides(lena, made.ID, "propose_release", nil); code != "conflict.state" {
		t.Errorf("a second release: %q", code)
	}
	wanted := []string{
		"proposed 2 false", "confirmed 2 true", "release_proposed 2 true", "release_rejected 2 true",
		"release_proposed 2 true", "released 2 true",
	}
	if found := s.changes(); !slices.Equal(found, wanted) {
		t.Errorf("evidence %q", found)
	}
	s.silent()
}

func TestARepeatedProposalIsOne(t *testing.T) {
	s := start(t)
	wanted := sends(nil, proposal(mia))
	var first, second hold
	if code := s.call(lena, "proposeLegalHold", wanted, &first); code != "" {
		t.Fatal(code)
	}
	s.decided(lars, first.ID, "confirm", "active")
	if code := s.call(lena, "proposeLegalHold", wanted, &second); code != "" {
		t.Fatal(code)
	}
	if second.ID != first.ID || second.State != "active" || second.Case != matter {
		t.Errorf("the repeated request gets %+v", second)
	}
	if found := s.changes(); len(found) != 2 {
		t.Errorf("evidence %q", found)
	}
}

// The register belongs to an area. Only those with the right see it, and somebody of another area learns
// not even that a hold exists.
func TestWhoSeesTheRegister(t *testing.T) {
	s := start(t)
	old := s.propose(mia)
	s.pass(time.Hour)
	young := s.propose(mats)
	var register []hold
	if code := s.call(dora, "listLegalHolds", client.Input{}, &register); code != "" || len(register) != 2 {
		t.Fatalf("Dora sees %+v, %q", register, code)
	}
	if register[0].ID != young.ID || register[1].ID != old.ID || register[1].Case != matter {
		t.Errorf("the register is %+v", register)
	}
	one := client.Input{Path: map[string]string{"hold": string(old.ID)}}
	var found hold
	if code := s.call(dora, "getLegalHold", one, &found); code != "" || found.Case != matter {
		t.Errorf("Dora sees %+v, %q", found, code)
	}
	if code := s.decides(dora, old.ID, "confirm", nil); code != "forbidden.denied" {
		t.Errorf("Dora confirms: %q", code)
	}
	for operation, input := range map[string]client.Input{"listLegalHolds": {}, "getLegalHold": one} {
		if code := s.call(mia, operation, input, nil); code != "forbidden.denied" {
			t.Errorf("Mia calls %s: %q", operation, code)
		}
	}
	if code := s.call(olga, "listLegalHolds", client.Input{}, &register); code != "" || len(register) != 0 {
		t.Errorf("Olga sees %+v, %q", register, code)
	}
	if code := s.call(olga, "getLegalHold", one, nil); code != "invalid.not_found" {
		t.Errorf("Olga reads the hold: %q", code)
	}
	if code := s.decides(olga, old.ID, "confirm", nil); code != "invalid.not_found" {
		t.Errorf("Olga confirms: %q", code)
	}
}

// Somebody who has left has no area at K02 any more. Their data can be kept all the same.
func TestWhoCanBeNamed(t *testing.T) {
	s := start(t)
	s.directory.know(mats, "erased")
	over := proposal(mia)
	over["review_due"] = wire.At(s.now())
	elsewhere := proposal(mia)
	elsewhere["holders"] = []string{"k12", "k07"}
	for name, each := range map[string]struct {
		body map[string]any
		code string
	}{
		"a stranger":                {proposal(mia, stranger), "invalid.person"},
		"somebody of another area":  {proposal(olga), "invalid.person"},
		"somebody who is erased":    {proposal(mats, mia), "invalid.person"},
		"a component without data":  {elsewhere, "invalid.holder"},
		"a review that is over":     {over, "invalid.request"},
		"an agent instead of a man": {proposal("a-01h2xcejqtf2nbrexx3vqjhp49"), "invalid.request"},
	} {
		if code := s.call(lena, "proposeLegalHold", sends(nil, each.body), nil); code != each.code {
			t.Errorf("%s: %q instead of %q", name, code, each.code)
		}
	}
	if found := s.count("SELECT count(*) FROM legal_hold"); found != 0 {
		t.Errorf("%d holds are there", found)
	}
	s.directory.know(mia, "deprovisioned")
	s.propose(mia)
	s.silent()
}

func TestHoldersAskForTheRequestsOfPeopleOnly(t *testing.T) {
	s := start(t)
	query := client.Input{Query: url.Values{"pseudonym": {string(mia)}}}
	calls := s.Client("k16", s.provider(), nil)
	if code := s.send(calls, "operations", "checkLegalHolds", query, nil); code != "forbidden.denied" {
		t.Errorf("another purpose: %q", code)
	}
}
