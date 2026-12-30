// Tests of what the unit does with the data of people, when they ask for it and when it is too old
// (K16 LLD 4.3 and 5).

package main

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
)

// uses lets a person make a call that costs so many cents.
func (s *stage) uses(person wire.Pseudonym, cents float64) {
	s.t.Helper()
	gateway := s.client("k10", of(person))
	made := s.reserves(gateway, wants(cents))
	if code := s.call(gateway, "commit", about(made.ID, map[string]any{"amount_cents": cents}), nil); code != "" {
		s.t.Fatal(code)
	}
}

// kept counts the rows about a person.
func (s *stage) kept(person wire.Pseudonym) int64 {
	s.t.Helper()
	return s.count(`SELECT (SELECT count(*) FROM usage WHERE principal = $1)
  + (SELECT count(*) FROM reservation WHERE principal = $1)
  + (SELECT count(*) FROM counter WHERE person = $1 OR $1 = ANY (people))
  + (SELECT count(*) FROM budget WHERE subject = $1)`, string(person))
}

// K16 passes what every component with data of people has to. Everybody has a counter of their own and
// is one of those behind the counter of the group.
func TestRequestsOfPeople(t *testing.T) {
	s := start(t)
	s.budget("group", "g-field", 1000)
	s.budget("user", "group:g-field", 1000)
	privacytest.Check(t, s.Installation, s.Collector, s.privacy, privacytest.Component{
		Workload: "k16", Address: s.unit.Address(), Contract: api.Budget, Report: s.unit.Report,
		Give: func(_ *testing.T, person wire.Pseudonym) {
			s.directory.know(person)
			s.uses(person, 1)
		},
		Has: func(_ *testing.T, person wire.Pseudonym) bool { return s.kept(person) > 0 },
	})
}

// A person gets everything that is kept about each of their calls.
func TestWhatAPersonGets(t *testing.T) {
	s := start(t)
	s.budget("group", "g-field", 100)
	s.uses(anna, 1.5)
	s.uses(ben, 1)
	request := s.privacy.Open(t, privacy.Access, anna)
	s.privacy.Confirmed(t, request, 1)
	handler := s.Client("k17", client.Provider{
		Workload: "k16", Address: s.unit.Address(), Contract: api.Budget,
	}, nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	var page struct {
		Records []map[string]any `json:"records"`
	}
	input := client.Input{Path: map[string]string{"request": string(request)}}
	if _, err := handler.Call(ctx, "exportUsage", input, &page); err != nil {
		t.Fatal(err)
	}
	for _, each := range page.Records {
		delete(each, "id")
		delete(each, "run")
	}
	found, err := json.Marshal(page.Records, json.Deterministic(true))
	wanted := `[{"area":"default","cost_cents":1.5,"groups":["g-field"],"input_tokens":0,"model":"small@1",` +
		`"output_tokens":0,"task":"answer","time":"2026-01-14T12:00:00.000Z"}]`
	if err != nil || string(found) != wanted {
		t.Errorf("K17 gets\n%s\ninstead of\n%s: %v", found, wanted, err)
	}
}

// Somebody who still works when K16 erases them leaves something behind. K16 looks again an hour later,
// and is done when there is nothing new. What it all cost stays with the area.
func TestAnErasureLooksAgain(t *testing.T) {
	s := start(t, func(made *parts) { made.erasedAgain = time.Hour })
	gone := func() bool { return s.kept(anna) == 0 }
	anHourLater := func() { s.execute("UPDATE privacy_request SET next = now()") }
	s.uses(anna, 1)
	request := s.privacy.Open(t, privacy.Erasure, anna)
	s.wait("the erasure", gone)
	s.uses(anna, 2)
	anHourLater()
	s.wait("the second erasure", gone)
	anHourLater()
	if said := s.privacy.Confirmed(t, request, 1); said.Result != "done" {
		t.Errorf("confirmed %q", said.Result)
	}
	if left := s.count("SELECT sum(cost)::bigint FROM usage WHERE principal = ''"); left != 30_000 {
		t.Errorf("the area has used %d steps of a cent", left)
	}
}

// What is too old goes by itself when K17 knows of no legal hold. As long as nobody can say that, it
// stays, and the unit says so.
func TestOldRecordsGoByThemselves(t *testing.T) {
	s := start(t)
	s.uses(anna, 1)
	s.uses(ben, 1)
	s.privacy.Hold(ben)
	s.privacy.Fail(true)
	s.set(s.now().AddDate(1, 2, 0))
	waits := func() bool {
		return strings.Contains(strings.Join(s.unit.Report().Notices, "\n"), "end of retention: ")
	}
	s.wait("the notice that old records wait", waits)
	if s.kept(anna) == 0 || s.kept(ben) == 0 {
		t.Error("records of people go without an answer of K17")
	}
	s.privacy.Fail(false)
	s.wait("the end of the notice", func() bool { return !waits() })
	if s.kept(anna) > 0 || s.kept(ben) == 0 {
		t.Errorf("%d rows of Anna and %d of Ben are left", s.kept(anna), s.kept(ben))
	}
}
