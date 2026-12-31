// What the unit does with the data of people when K17 asks (K01 LLD 5.2).

package main

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/notices"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

// other is somebody else than the person.
const other = "p-01h2xcejqtf2nbrexx3vqjhp42"

// hearing is an entrance whose unit hears of the requests that K17 sends, with a way into its database.
type hearing struct {
	*entrance

	carrier  *eventstest.Transport
	privacy  *privacytest.K17
	database *store.Store
}

// hear runs the unit with an event transport and with a K17 that sends requests.
func hear(t *testing.T) *hearing {
	t.Helper()
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation, privacytest.Publisher,
		transport.Unit{Workload: "k02", Publishes: notices.Persons},
		transport.Unit{Workload: "k21", Publishes: notices.Incidents},
		transport.Unit{Workload: "k01", Follows: []transport.Follow{
			{Provider: privacy.Events, Subject: privacy.Subject},
			{Provider: notices.Persons, Subject: notices.PersonSubject},
			{Provider: notices.Incidents, Subject: notices.IncidentSubject},
		}},
	)
	made := &hearing{privacy: privacytest.Start(t, kernel.Installation, carrier, "k01"), carrier: carrier}
	settings := storetest.Settings(t, kernel.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	made.database, err = storetest.OpenWith(t, kernel.Installation, settings, steps, privacy.Tables())
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(settings, carrier.Settings())
	maps.Copy(settings, made.privacy.Settings())
	settings["TELEMETRY_INTERVAL"] = "1s"
	made.entrance = enterAt(t, kernel, settings)
	return made
}

// has reports whether the unit keeps something about somebody.
func (h *hearing) has(who wire.Pseudonym) (found bool) {
	h.t.Helper()
	err := h.database.Read(h.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(h.t.Context(), `SELECT EXISTS (SELECT FROM session WHERE person = $1)
  OR EXISTS (SELECT FROM recipient WHERE person = $1)`, string(who)).Scan(&found)
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return found
}

// K01 passes what every component with data of people has to.
func TestRequestsOfPeople(t *testing.T) {
	hearing := hear(t)
	privacytest.Check(t, hearing.kernel.Installation, hearing.kernel.Collector, hearing.privacy, privacytest.Component{
		Workload: "k01", Address: hearing.unit.Address(), Contract: api.Internal, Report: hearing.unit.Report,
		Give: func(_ *testing.T, who wire.Pseudonym) {
			hearing.anotherBrowser()
			hearing.signInAs(who)
			hearing.sends(told(who), string(wire.NewID()))
		},
		Has: func(_ *testing.T, who wire.Pseudonym) bool { return hearing.has(who) },
	})
}

// A person gets when and where they are signed in, and what they were told. Nothing could open the session.
func TestWhatAPersonGets(t *testing.T) {
	hearing := hear(t)
	hearing.signIn("default", "works")
	hearing.anotherBrowser()
	hearing.signInAs(other)
	hearing.sends(told(person), "one")
	hearing.sends(told(other), "two")
	request := hearing.privacy.Open(t, privacy.Access, person)
	hearing.privacy.Confirmed(t, request, 1)
	officer := hearing.kernel.Client("k17", client.Provider{
		Workload: "k01", Address: hearing.unit.Address(), Contract: api.Internal,
	}, nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	var page struct {
		Records []map[string]any `json:"records"`
	}
	input := client.Input{Path: map[string]string{"request": string(request)}}
	if _, err := officer.Call(ctx, "exportRecords", input, &page); err != nil {
		t.Fatal(err)
	}
	members := [][]string{
		{"area", "areas", "id", "record", "time", "until", "used"},
		{"area", "id", "kind", "language", "record", "texts", "time", "until", "workflow"},
	}
	if len(page.Records) != len(members) {
		t.Fatalf("K17 gets %d records: %v", len(page.Records), page.Records)
	}
	for index, each := range page.Records {
		if names := slices.Sorted(maps.Keys(each)); !slices.Equal(names, members[index]) {
			t.Errorf("K17 gets %q", names)
		}
		for _, member := range []string{"id", "time", "until", "used", "texts"} {
			delete(each, member)
		}
	}
	found, err := json.Marshal(page.Records, json.Deterministic(true))
	if err != nil || string(found) != `[{"area":"default","areas":["default","works"],"record":"session"},`+
		`{"area":"default","kind":"message","language":"en","record":"message","workflow":"onboarding"}]` {
		t.Errorf("K17 gets %s, %v", found, err)
	}
}

// Whoever is erased is signed in nowhere any more, and the evidence chain and K02 hear about it.
func TestAnErasureEndsAllSessions(t *testing.T) {
	hearing := hear(t)
	hearing.signIn()
	hearing.anotherBrowser()
	hearing.signIn()
	request := hearing.privacy.Open(t, privacy.Erasure, person)
	if said := hearing.privacy.Confirmed(t, request, 1); said.Result != "done" {
		t.Errorf("confirmed %q", said.Result)
	}
	if status, over := hearing.ask("GET", "/web/v1/session", ""); over.Code != "k01.forbidden.signed_out" {
		t.Errorf("the browser still has a session: status %d, %+v", status, over)
	}
	ended := 0
	for _, each := range hearing.changes(4) {
		if string(each.Fields) == `{"channel":"web","change":"ended","client":"s-k01"}` {
			ended++
		}
	}
	if ended != 2 {
		t.Errorf("the evidence chain has the end of %d sessions, expected 2", ended)
	}
	if !awaited(func() bool { return hearing.kernel.Issuer.Sessions(person) == 0 }) {
		t.Error("K02 does not know that the sessions have ended")
	}
}
