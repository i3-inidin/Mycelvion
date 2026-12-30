// The stage of the tests: the running unit with a real database, a real event transport and a consumer
// of its events. K13 and K17 are stand-ins, and what K02 knows about people comes from the test.

package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	ben  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	cleo wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
	// patience bounds how long something may take that happens beside a call.
	patience = 20 * time.Second
)

// ours are the events of K16.
var ours = transport.Follow{Provider: api.Events, Subject: "mycelvion.k16.budgets"}

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	unit      *trusttest.Unit
	directory *directory
	privacy   *privacytest.K17
	heard     *heard
	database  *store.Store

	mu    sync.Mutex
	clock time.Time
}

// start runs the unit at noon in the middle of a month. Anna and Ben belong to the field staff, Cleo
// to nothing. What the unit only does after some time happens at once, unless a change prevents it.
func start(t *testing.T, changes ...func(made *parts)) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, heard: &heard{}}
	made.clock = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	made.directory = &directory{
		catalogue: servicetest.Catalogue(t, "k02"),
		groups:    map[wire.Pseudonym][]string{anna: {"g-field"}, ben: {"g-field"}, cleo: {}},
	}
	carrier := eventstest.Start(t, made.Installation, privacytest.Publisher, transport.Unit{
		Workload: "k16", Publishes: api.Events,
		Follows: []transport.Follow{{Provider: privacy.Events, Subject: privacy.Subject}},
	}, transport.Unit{Workload: "k15", Follows: []transport.Follow{ours}})
	made.privacy = privacytest.Start(t, made.Installation, carrier, "k16")
	settings := storetest.Settings(t, made.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if made.database, err = storetest.OpenWith(t, made.Installation, settings, steps, privacy.Tables()); err != nil {
		t.Fatal(err)
	}
	settings["FACTS_ADDRESS"] = made.Serve("k02", server.Settings{
		Catalogue: made.directory.catalogue, Verifier: made.Issuer.Verifier("k02"),
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"getFacts": made.directory.getFacts},
		}},
	})
	maps.Copy(settings, carrier.Settings())
	maps.Copy(settings, made.privacy.Settings())
	settings["TELEMETRY_INTERVAL"] = "1s"
	own := component()
	own.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		connected, err := connect(ctx, base)
		if err != nil {
			return nil, err
		}
		connected.ledger.Now = made.now
		connected.erasedAgain, connected.tidied = 0, 100*time.Millisecond
		for _, change := range changes {
			change(connected)
		}
		return serve(base, connected)
	}
	made.unit = made.Start(own, settings)
	made.unit.Address()
	if _, err := unittest.Run(t, made.Installation, "k15", carrier.Settings(), made.heard.follow); err != nil {
		t.Fatal(err)
	}
	return made
}

// now is the clock of the unit, and set changes it.
func (s *stage) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

func (s *stage) set(moment time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = moment
}

// client returns a client of the unit for a component that has a token with the given claims.
func (s *stage) client(caller string, claims callctx.Token) *client.Client {
	provider := client.Provider{Workload: "k16", Address: s.unit.Address(), Contract: api.Budget}
	return s.Client(caller, provider, s.Issuer.Session(claims))
}

// call sends a request and returns the code with which the unit refuses it, or an empty text.
func (s *stage) call(calls *client.Client, operation string, input client.Input, answer any) string {
	s.t.Helper()
	_, err := calls.Call(servicetest.Run(s.t), operation, input, answer)
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k16.")
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return ""
}

// execute changes the database beside the unit.
func (s *stage) execute(statement string, arguments ...any) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement, arguments...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// count returns a number from the database.
func (s *stage) count(statement string, arguments ...any) (found int64) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// wait returns as soon as a condition holds.
func (s *stage) wait(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not seen in time: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// directory is what K02 knows about people.
type directory struct {
	catalogue *problem.Catalogue

	mu      sync.Mutex
	groups  map[wire.Pseudonym][]string
	failure string
	asked   int
}

// getFacts answers the operation of the same name.
func (d *directory) getFacts(_ context.Context, request *server.Request) (*server.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked++
	if d.failure != "" {
		return nil, d.catalogue.New(d.failure)
	}
	person := wire.Pseudonym(request.Path["principal"])
	groups, known := d.groups[person]
	if !known {
		return nil, d.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, map[string]any{
		"principal": person, "kind": "person", "state": "active", "areas": []string{"default"}, "groups": groups,
		"as_of": wire.Now(),
	}).WithHeader("Cache-Control", "max-age=10"), nil
}

// know adds a person who belongs to the field staff.
func (d *directory) know(person wire.Pseudonym) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.groups[person] = []string{"g-field"}
}

// fail lets every question fail with a reason; an empty one ends that.
func (d *directory) fail(reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failure = reason
}

// questions returns how often K02 was asked.
func (d *directory) questions() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked
}

// heard keeps the events a consumer got.
type heard struct {
	mu     sync.Mutex
	events []string
}

// follow connects the consumer.
func (h *heard) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	return bus.Follow(ours.Provider, ours.Subject, h.add)
}

// add keeps an event as its type and its data, in the order of the names.
func (h *heard) add(_ context.Context, event events.Event) error {
	var data map[string]any
	if err := event.Decode(&data); err != nil {
		return err
	}
	text, err := json.Marshal(data, json.Deterministic(true))
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, fmt.Sprintf("%s %s", event.Type, text))
	return nil
}

// expect waits until exactly these events have come.
func (s *stage) expect(wanted ...string) {
	s.t.Helper()
	var got []string
	s.wait(fmt.Sprintf("the events %q", wanted), func() bool {
		s.heard.mu.Lock()
		defer s.heard.mu.Unlock()
		got = slices.Clone(s.heard.events)
		return len(got) >= len(wanted)
	})
	if !slices.Equal(got, wanted) {
		s.t.Errorf("events %q instead of %q", got, wanted)
	}
}
