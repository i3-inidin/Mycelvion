// Tests of data requests as K01 and the holders use them (K17 LLD 3).

package main

import (
	"encoding/json/v2"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// others are the holders that K17 asks after K02 in an erasure.
var others = allBut("k02")

// proven is the number of entries about a request that erases no keys: that it was opened, and what every
// holder has confirmed.
var proven = len(others) + 2

// allBut returns the holders of the registry without some of them.
func allBut(components ...string) []string {
	var found []string
	for _, each := range holders.All() {
		if !slices.Contains(components, each.Component) {
			found = append(found, each.Component)
		}
	}
	return found
}

// words is what a person says about a request. It stays in K17.
const words = "Mia Sample does not want to be here any more"

// dataRequest is what K01 gets about a request.
type dataRequest struct {
	ID        wire.ID          `json:"id"`
	Kind      string           `json:"kind"`
	Subject   wire.Pseudonym   `json:"subject"`
	OnBehalf  bool             `json:"on_behalf"`
	Note      string           `json:"note"`
	State     string           `json:"state"`
	Due       string           `json:"due"`
	Delayed   bool             `json:"delayed"`
	Until     string           `json:"export_until"`
	Evidence  wire.EvidenceRef `json:"evidence"`
	Decisions []struct {
		Decision      string `json:"decision"`
		Holder        string `json:"holder"`
		Justification string `json:"justification"`
	} `json:"decisions"`
	Keys []struct {
		Purpose        string         `json:"purpose"`
		Retention      string         `json:"retention"`
		State          string         `json:"state"`
		Certificate    wire.ID        `json:"certificate"`
		Executed       wire.Timestamp `json:"executed"`
		BackupFreeFrom wire.Timestamp `json:"backup_free_from"`
	} `json:"keys"`
	Holders []struct {
		Component   string    `json:"component"`
		State       string    `json:"state"`
		Export      bool      `json:"export"`
		ObjectsOpen int       `json:"objects_open"`
		Objects     []wire.ID `json:"objects"`
		Note        string    `json:"note"`
	} `json:"holders"`
}

// part returns the state of a holder.
func (r dataRequest) part(component string) string {
	for _, each := range r.Holders {
		if each.Component == component {
			return each.State
		}
	}
	return "missing"
}

// asked is the event with which K17 asks holders in a round.
func (r dataRequest) asked(round int, holders ...string) string {
	kind := "opened"
	if round > 1 {
		kind = "resumed"
	}
	return fmt.Sprintf(`k17.request.%s {"due":%q,"holders":["%s"],"kind":%q,"request":%q,"round":%d,"subject":%q}`,
		kind, r.Due, strings.Join(holders, `","`), r.Kind, r.ID, round, r.Subject)
}

// opens lets a person open a request about themselves.
func (s *stage) opens(person wire.Pseudonym, kind string) (made dataRequest) {
	s.t.Helper()
	body := map[string]any{"kind": kind, "note": words}
	if code := s.call(person, "openRequest", sends(nil, body), &made); code != "" {
		s.t.Fatalf("open: %q", code)
	}
	return made
}

// at is the path of a request.
func at(id wire.ID) client.Input { return client.Input{Path: map[string]string{"request": string(id)}} }

// sees returns a request as a person sees it.
func (s *stage) sees(person wire.Pseudonym, id wire.ID) (found dataRequest) {
	s.t.Helper()
	if code := s.call(person, "getRequest", at(id), &found); code != "" {
		s.t.Fatalf("get the request: %q", code)
	}
	return found
}

// confirms sends what a holder has done and returns the code with which K17 refuses it.
func (s *stage) confirms(component string, id wire.ID, said map[string]any) string {
	s.t.Helper()
	input := at(id)
	input.Body = said
	return s.ask(component, "confirm", input, nil)
}

// done lets holders confirm a result that K17 has to take.
func (s *stage) done(id wire.ID, round int, result string, components ...string) {
	s.t.Helper()
	for _, each := range components {
		if code := s.confirms(each, id, map[string]any{"result": result, "round": round}); code != "" {
			s.t.Fatalf("%s confirms %s: %q", each, result, code)
		}
	}
}

// proofs returns the steps of requests in the evidence chain, e.g. "confirmed k02 done".
func (s *stage) proofs() []string {
	s.t.Helper()
	var found []string
	for _, entry := range s.Chain.Entries("k17.request") {
		var fields struct {
			Change  string   `json:"change"`
			Holder  string   `json:"holder"`
			Result  string   `json:"result"`
			Missing []string `json:"missing"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		line := strings.Join(append([]string{fields.Change, fields.Holder, fields.Result}, fields.Missing...), " ")
		found = append(found, strings.Join(strings.Fields(line), " "))
		if strings.Contains(string(entry.Fields), "p-01") {
			s.t.Errorf("the entry names a person in the open: %s", entry.Fields)
		}
	}
	return found
}

// An erasure begins in K02, and nothing but the confirmation of every holder closes it.
func TestAnErasureUntilEverybodyHasConfirmed(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "erasure")
	s.expect(made.asked(1, "k02"))
	if made.Due != "2026-02-14T12:00:00.000Z" || made.Note != words || made.OnBehalf {
		t.Errorf("opened: %+v", made)
	}
	if code := s.confirms("k12", made.ID, map[string]any{"result": "done"}); code != "forbidden.holder" {
		t.Errorf("K12 confirms before it was asked: %q", code)
	}
	s.done(made.ID, 1, "done", "k02")
	if found := s.sees(mia, made.ID); found.State != "waiting_for_holders" || found.part("k02") != "done" {
		t.Errorf("after K02: %+v", found)
	}
	s.pass(time.Hour)
	s.expect(made.asked(1, "k02"), made.asked(1, others...))
	s.done(made.ID, 1, "done", others[1:]...)
	if found := s.sees(mia, made.ID); found.State != "waiting_for_holders" || found.part("k01") != "waiting" {
		t.Errorf("without K01: %+v", found)
	}
	s.done(made.ID, 1, "nothing_held", "k01")
	if found := s.sees(mia, made.ID); found.State != "closing" {
		t.Errorf("after everybody: %+v", found)
	}
	wanted := []string{"opened", "confirmed k02 done"}
	for _, each := range others[1:] {
		wanted = append(wanted, "confirmed "+each+" done")
	}
	if found := s.proofs(); !slices.Equal(found, append(wanted, "confirmed k01 nothing_held")) {
		t.Errorf("evidence %q", found)
	}
	s.silent()
}

// Everybody sees their own requests, and the data protection officer those of the area. For everybody
// else there is no such request.
func TestWhoCanOpenAndSeeRequests(t *testing.T) {
	s := start(t)
	open := func(person, subject wire.Pseudonym, answer any) string {
		return s.call(person, "openRequest", sends(nil, map[string]any{"kind": "access", "subject": subject}), answer)
	}
	var made dataRequest
	if code := open(dora, mats, &made); code != "" || !made.OnBehalf || made.Subject != mats {
		t.Fatalf("Dora opens a request for Mats: %q, %+v", code, made)
	}
	entry := s.Chain.Only(t, "k17.request")
	if len(entry.Persons) != 1 || entry.Persons[0].Pseudonym != mats || entry.Principal != dora {
		t.Errorf("the entry of the opening: %+v", entry)
	}
	for _, each := range []struct{ what, code, wanted string }{
		{"Mia for Mats", open(mia, mats, nil), "forbidden.denied"},
		{"Dora for somebody of another area", open(dora, olga, nil), "invalid.person"},
		{"Mats a second time", open(mats, mats, nil), "conflict.open"},
	} {
		if each.code != each.wanted {
			t.Errorf("%s: %q instead of %q", each.what, each.code, each.wanted)
		}
	}
	for person, wanted := range map[wire.Pseudonym]string{
		mats: "", dora: "", mia: "invalid.not_found", olga: "invalid.not_found",
	} {
		if code := s.call(person, "getRequest", at(made.ID), nil); code != wanted {
			t.Errorf("%s sees it: %q instead of %q", person, code, wanted)
		}
	}
	if code := s.call(mia, "getRequest", at(wire.NewID()), nil); code != "invalid.not_found" {
		t.Errorf("a request that is not there: %q", code)
	}
}

// An agent has no part in this, whoever it acts for, and neither has any other purpose.
func TestAgentsStayOutside(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "access")
	agent := s.Client("k01", s.provider(), s.Issuer.Session(callctx.Token{
		Subject: mia, Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"}, Delegation: wire.NewID(),
		Autonomy: "supervised", Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	}))
	erasure := map[string]any{"kind": "erasure"}
	for operation, input := range map[string]client.Input{
		"openRequest": sends(nil, erasure), "getRequest": at(made.ID), "listRequests": {},
	} {
		if code := s.send(agent, "audit", operation, input, nil); code != "forbidden.denied" {
			t.Errorf("%s by an agent: %q", operation, code)
		}
	}
	code := s.send(s.person(mia), "chat.answer", "openRequest", sends(nil, erasure), nil)
	if code != "forbidden.denied" {
		t.Errorf("an erasure with another purpose: %q", code)
	}
}

// list returns the requests that a person sees on a page, and where the next one starts.
func (s *stage) list(person wire.Pseudonym, query url.Values) ([]wire.ID, string) {
	s.t.Helper()
	var found struct {
		Requests []dataRequest `json:"requests"`
		Next     string        `json:"next"`
	}
	if code := s.call(person, "listRequests", client.Input{Query: query}, &found); code != "" {
		s.t.Fatalf("list: %q", code)
	}
	ids := make([]wire.ID, len(found.Requests))
	for index, each := range found.Requests {
		ids[index] = each.ID
	}
	return ids, found.Next
}

func TestTheListOfRequests(t *testing.T) {
	s := start(t)
	first, second := s.opens(mia, "access"), s.opens(mia, "objection")
	other := s.opens(mats, "access")
	if found, next := s.list(mia, nil); !slices.Equal(found, []wire.ID{second.ID, first.ID}) || next != "" {
		t.Errorf("Mia sees %q, next %q", found, next)
	}
	all := url.Values{"all": {"true"}}
	if found, _ := s.list(dora, all); !slices.Equal(found, []wire.ID{other.ID, second.ID, first.ID}) {
		t.Errorf("Dora sees %q", found)
	}
	if found, _ := s.list(olga, all); len(found) != 0 {
		t.Errorf("Olga sees %q", found)
	}
	if code := s.call(mia, "listRequests", client.Input{Query: all}, nil); code != "forbidden.denied" {
		t.Errorf("Mia asks for all: %q", code)
	}
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO data_request
			SELECT ('01900000-0000-7000-8000-' || lpad(number::text, 12, '0'))::uuid, kind, subject, opener, area,
				NULL, opened, due, evidence, NULL, true, NULL, opened, true
			FROM data_request, generate_series(1, 150) AS number WHERE id = $1`, string(first.ID))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	found, next := s.list(mia, nil)
	rest, end := s.list(mia, url.Values{"after": {next}})
	if len(found) != 100 || len(rest) != 52 || end != "" || slices.Contains(rest, found[99]) {
		t.Errorf("%d and %d requests, next %q and %q", len(found), len(rest), next, end)
	}
}
