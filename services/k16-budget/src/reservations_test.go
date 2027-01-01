// Tests of reservations as K10 and K19 use them (K16 LLD 3.1, 3.4 and 5).

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// seen is what a caller gets about a reservation.
type seen struct {
	ID      wire.ID        `json:"id"`
	State   string         `json:"state"`
	Cents   float64        `json:"amount_cents"`
	Expires wire.Timestamp `json:"expires"`
}

// wants asks for room for an answer that is estimated to cost so many cents.
func wants(cents float64) client.Input {
	return client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body:   map[string]any{"amount_cents": cents, "task": "answer", "model": "small@1"},
	}
}

// reserves asks for room and returns the reservation.
func (s *stage) reserves(calls *client.Client, input client.Input) (made seen) {
	s.t.Helper()
	if code := s.call(calls, "reserve", input, &made); code != "" {
		s.t.Fatalf("no room: %s", code)
	}
	return made
}

// about names a reservation, and what the request says about it.
func about(id wire.ID, body map[string]any) client.Input {
	input := client.Input{Path: map[string]string{"reservation": string(id)}}
	if body != nil {
		input.Body = body
	}
	return input
}

// of is the token of a person.
func of(person wire.Pseudonym) callctx.Token { return callctx.Token{Subject: person} }

// budget adds a hard budget of the area default for a month.
func (s *stage) budget(scope, subject string, cents int64) wire.ID {
	s.t.Helper()
	id := wire.NewID()
	s.execute(`INSERT INTO budget (id, area, scope, subject, amount, period, hard, thresholds)
VALUES ($1, 'default', $2, $3, $4, 'month', true, '{80,100}')`, string(id), scope, subject, cents*10_000)
	return id
}

// K10 reserves what a call will probably cost and says later what it did; K19 can look in between.
func TestACallFromItsReservationToItsCost(t *testing.T) {
	s := start(t)
	gateway, issuer := s.client("k10", of(anna)), s.client("k19", of(anna))
	made := s.reserves(gateway, wants(1.5))
	var found, committed seen
	if made.State != "open" || made.Cents != 1.5 || !made.Expires.Equal(s.now().Add(5*time.Minute)) {
		t.Errorf("reservation %+v", made)
	}
	if code := s.call(issuer, "getReservation", about(made.ID, nil), &found); code != "" || found != made {
		t.Errorf("k19 sees %+v, %q", found, code)
	}
	cost := map[string]any{"amount_cents": 0.32711, "usage": map[string]any{"input_tokens": 900, "output_tokens": 80}}
	for range 2 {
		code := s.call(gateway, "commit", about(made.ID, cost), &committed)
		if code != "" || committed.State != "committed" || committed.Cents != 0.3272 {
			t.Errorf("after the call %+v, %q", committed, code)
		}
	}
	if used := s.count("SELECT sum(cost)::bigint FROM usage WHERE principal = $1", string(anna)); used != 3272 {
		t.Errorf("%d steps are recorded", used)
	}
}

// Nobody can touch or see the reservation of somebody else, and one that has ended stays as it is.
func TestWhatCannotBeDoneWithAReservation(t *testing.T) {
	s := start(t)
	gateway := s.client("k10", of(anna))
	request, other := wants(1), wants(2)
	made, open := s.reserves(gateway, request), s.reserves(gateway, other)
	other.Header = request.Header
	if code := s.call(gateway, "release", about(made.ID, nil), &made); code != "" || made.State != "released" {
		t.Errorf("release: %+v, %q", made, code)
	}
	broken := wants(1)
	broken.Body = map[string]any{"amount_cents": 1, "task": "answer", "lease_seconds": 30.5}
	const foreign = "forbidden.reservation"
	cost, elsewhere := map[string]any{"amount_cents": 1}, callctx.Token{Subject: anna, Area: "works"}
	for name, test := range map[string]struct {
		calls     *client.Client
		operation string
		input     client.Input
		code      string
	}{
		"seen by another person":     {s.client("k19", of(ben)), "getReservation", about(open.ID, nil), foreign},
		"seen from another area":     {s.client("k19", elsewhere), "getReservation", about(open.ID, nil), foreign},
		"commit by another one":      {s.client("k06", of(anna)), "commit", about(open.ID, cost), foreign},
		"commit of an unknown one":   {gateway, "commit", about(wire.NewID(), cost), foreign},
		"commit without its cost":    {gateway, "commit", about(open.ID, map[string]any{}), "invalid.request"},
		"commit after the release":   {gateway, "commit", about(made.ID, cost), "conflict.state"},
		"another request, same key":  {gateway, "reserve", other, "conflict.idempotency"},
		"a number that is not whole": {gateway, "reserve", broken, "invalid.request"},
	} {
		if code := s.call(test.calls, test.operation, test.input, nil); code != test.code {
			t.Errorf("%s: %q instead of %q", name, code, test.code)
		}
	}
}

// The caller learns only that it is refused. Which budget is exhausted is in the evidence chain, and
// the other components hear of it once.
func TestARefusalIsProvenAndAnnounced(t *testing.T) {
	s := start(t)
	budget := s.budget("area", "default", 10)
	gateway, ctx := s.client("k10", of(anna)), servicetest.Run(t)
	_, err := gateway.Call(ctx, "reserve", wants(11), nil)
	received, answered := client.Received(err)
	if !answered || received.Code != "k16.forbidden.budget" || strings.Contains(received.Detail, string(budget)) {
		t.Fatalf("the caller gets %v", err)
	}
	if code := s.call(gateway, "reserve", wants(11), nil); code != "forbidden.budget" {
		t.Errorf("the second refusal is %q", code)
	}
	if refused := s.Chain.Entries("system.refused"); len(refused) != 2 || refused[0].Principal != anna {
		t.Errorf("refusals in the evidence: %+v", refused)
	}
	s.expect(fmt.Sprintf(`k16.budget.exhausted {"budget":%q,"period_start":"2026-01-01T00:00:00.000Z",`+
		`"scope":"area","subject":"default"}`, budget))
	s.wait("the entry", func() bool { return len(s.Chain.Entries("k16.budget")) > 0 })
	entry := s.Chain.Only(t, "k16.budget")
	if wanted := fmt.Sprintf(`{"amount_cents":10,"budget":%q,"change":"exhausted","kind":"hard",`+
		`"period":"month","scope":"area"}`, budget); string(entry.Fields) != wanted {
		t.Errorf("fields %s", entry.Fields)
	}
	if call, _ := callctx.From(ctx); entry.Run != call.Run || entry.Purpose != call.Purpose || entry.Principal != "" {
		t.Errorf("entry %+v", entry)
	}
}

// What a person used is that person's business: K13 gets the entry, nobody gets an event. How much an
// area used is told when it reaches a threshold.
func TestNobodyHearsAboutThePeople(t *testing.T) {
	s := start(t)
	person := s.budget("user", "group:g-field", 80)
	area := s.budget("area", "default", 100)
	gateway := s.client("k10", of(anna))
	made := s.reserves(gateway, wants(80))
	if code := s.call(gateway, "commit", about(made.ID, map[string]any{"amount_cents": 80}), nil); code != "" {
		t.Fatal(code)
	}
	s.expect(fmt.Sprintf(`k16.budget.threshold {"budget":%q,"percent":80,"period_start":"2026-01-01T00:00:00.000Z",`+
		`"scope":"area","subject":"default"}`, area))
	s.wait("the entry", func() bool { return len(s.Chain.Entries("k16.budget")) > 0 })
	if entry := s.Chain.Only(t, "k16.budget"); !strings.Contains(string(entry.Fields), string(person)) ||
		strings.Contains(string(entry.Fields), string(anna)) {
		t.Errorf("entry %s", entry.Fields)
	}
}

// K16 was updated while the entry waited, and the type has another version now.
func TestAnEntryThatHasWaitedKeepsItsVersion(t *testing.T) {
	s := start(t)
	s.budget("user", "group:g-field", 80)
	gateway := s.client("k10", of(anna))
	made := s.reserves(gateway, wants(80))
	s.Chain.Fail("halted.provider")
	if code := s.call(gateway, "commit", about(made.ID, map[string]any{"amount_cents": 80}), nil); code != "" {
		t.Fatal(code)
	}
	s.wait("the waiting entry", func() bool { return s.count("SELECT count(*) FROM outbox WHERE kind = 'entry'") == 1 })
	s.execute(trusttest.Aged)
	s.Chain.Accept("k16.budget", 1)
	s.Chain.Fail("")
	s.wait("the entry", func() bool { return len(s.Chain.Entries("k16.budget")) > 0 })
	if entry := s.Chain.Only(t, "k16.budget"); entry.Version != 1 {
		t.Errorf("the entry was sent with version %d", entry.Version)
	}
}

// K02 is asked once in the time for which its answer is good. Without an answer the call halts where
// groups matter, and somebody whom K02 does not know gets nothing.
func TestGroupsAreTheOnesOfK02(t *testing.T) {
	s := start(t)
	calls := map[wire.Pseudonym]*client.Client{}
	for _, person := range []wire.Pseudonym{anna, ben, "p-01h2xcejqtf2nbrexx3vqjhp49"} {
		calls[person] = s.client("k10", of(person))
	}
	s.directory.fail("halted.provider")
	if code := s.call(calls[anna], "reserve", wants(1), nil); code != "" {
		t.Errorf("without a budget for a group: %q", code)
	}
	s.budget("group", "g-field", 100)
	if code := s.call(calls[anna], "reserve", wants(1), nil); code != "halted.provider" {
		t.Errorf("without K02: %q", code)
	}
	s.directory.fail("")
	before := s.directory.questions()
	for range 3 {
		if code := s.call(calls[anna], "reserve", wants(1), nil); code != "" {
			t.Errorf("with K02: %q", code)
		}
	}
	if asked := s.directory.questions() - before; asked != 1 {
		t.Errorf("K02 is asked %d times for the same person", asked)
	}
	s.directory.fail("halted.provider")
	if code := s.call(calls[anna], "reserve", wants(98), nil); code != "forbidden.budget" {
		t.Errorf("with the last answer of K02: %q", code)
	}
	if code := s.call(calls[ben], "reserve", wants(1), nil); code != "halted.provider" {
		t.Errorf("for somebody else: %q", code)
	}
	s.directory.fail("")
	if code := s.call(calls["p-01h2xcejqtf2nbrexx3vqjhp49"], "reserve", wants(1), nil); code != "forbidden.denied" {
		t.Errorf("for somebody whom K02 does not know: %q", code)
	}
}

// Without K13 calls that fit go on, because K10 proves them itself. A refusal that cannot be proven
// becomes a halt, and what is to be proven later waits.
func TestWithoutK13(t *testing.T) {
	s := start(t)
	s.budget("area", "default", 10)
	gateway := s.client("k10", of(anna))
	s.Chain.Fail("halted.provider")
	if code := s.call(gateway, "reserve", wants(9), nil); code != "" {
		t.Errorf("a call that fits: %q", code)
	}
	if code := s.call(gateway, "reserve", wants(9), nil); code != "halted.evidence" {
		t.Errorf("a call that does not fit: %q", code)
	}
	s.wait("a notice in the health report", func() bool {
		return strings.Contains(fmt.Sprint(s.unit.Report()), "evidence of budgets")
	})
	s.Chain.Fail("")
	s.wait("the entry", func() bool { return len(s.Chain.Entries("k16.budget")) == 1 })
}

// What no request does happens all the same: a forgotten reservation gives back its room, and
// everybody hears that a day has begun.
func TestTimePasses(t *testing.T) {
	s := start(t)
	s.budget("area", "default", 10)
	gateway := s.client("k10", of(cleo))
	s.reserves(gateway, wants(10))
	s.wait("the periods", func() bool { return s.count("SELECT count(*) FROM period") == 3 })
	s.set(time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
	s.expect(`k16.period.reset {"period":"day","period_start":"2026-01-15T00:00:00.000Z"}`)
	s.wait("the room", func() bool { return s.count("SELECT sum(reserved)::bigint FROM counter") == 0 })
	if code := s.call(gateway, "reserve", wants(10), nil); code != "" {
		t.Errorf("after the lease: %q", code)
	}
}
