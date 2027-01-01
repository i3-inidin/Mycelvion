// The stage of the tests: the running unit with a real database. The trust kernel around it consists of
// stand-ins.

package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/knowledge"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/retention"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/api"
)

const (
	anna   wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	ben    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	helper wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp51"
)

// nowhere is an address at which nobody answers.
const nowhere = "127.0.0.1:1"

// place is an entry of somebody else in the evidence chain.
var place = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))}

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	unit     *trusttest.Unit
	database *store.Store

	mu    sync.Mutex
	clock time.Time
}

// alone lets nobody answer for the components around the trust kernel and for the event transport.
func alone(settings map[string]string) {
	settings["EVENTS_ADDRESS"] = nowhere
	settings["K09_ADDRESS"], settings["K17_ADDRESS"] = "https://"+nowhere, "https://"+nowhere
}

// start runs the unit at noon in the middle of a month. It is alone unless something prepares the stage
// for others.
func start(t *testing.T, prepare ...func(s *stage, settings map[string]string)) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, clock: time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)}
	made.Rules.Allow(func(trusttest.Asked) bool { return true })
	settings := storetest.Settings(t, made.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	made.database, err = storetest.OpenWith(t, made.Installation, settings, steps, privacy.Tables())
	if err != nil {
		t.Fatal(err)
	}
	alone(settings)
	for _, each := range prepare {
		each(made, settings)
	}
	own := component()
	own.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		connected, err := connect(ctx, base)
		if err != nil {
			return nil, err
		}
		connected.now, connected.pause = made.now, 50*time.Millisecond
		return serve(base, connected)
	}
	made.unit = made.Start(own, settings)
	made.unit.Address()
	return made
}

// carry connects the unit with a real event transport, on which K02, K09 and K17 can speak.
func (s *stage) carry(settings map[string]string) *eventstest.Transport {
	s.t.Helper()
	carrier := eventstest.Start(s.t, s.Installation,
		transport.Unit{Workload: "k12", Publishes: api.Events, Follows: []transport.Follow{
			{Provider: retention.Events, Subject: retention.Persons},
			{Provider: knowledge.Events, Subject: knowledge.Originals},
			{Provider: knowledge.Events, Subject: knowledge.Derivatives},
			{Provider: privacy.Events, Subject: privacy.Subject},
		}},
		transport.Unit{Workload: "k02", Publishes: retention.Events},
		transport.Unit{Workload: "k09-ingest", Publishes: knowledge.Events}, privacytest.Publisher)
	maps.Copy(settings, carrier.Settings())
	return carrier
}

// joins connects another component with the event transport.
func (s *stage) joins(
	carrier *eventstest.Transport, workload string, own *contract.Contract,
) (bus *events.Bus) {
	s.t.Helper()
	connect := func(_ context.Context, base *unit.Base) (err error) {
		bus, err = events.Connect(base, own)
		return err
	}
	if _, err := unittest.Run(s.t, s.Installation, workload, carrier.Settings(), connect); err != nil {
		s.t.Fatal(err)
	}
	return bus
}

// publish sends an event of another component.
func publish(t *testing.T, bus *events.Bus, kind string, data map[string]any) {
	t.Helper()
	publishAt(t, bus, time.Now(), kind, data)
}

// publishAt sends an event about something that became true at a time.
func publishAt(t *testing.T, bus *events.Bus, moment time.Time, kind string, data map[string]any) {
	t.Helper()
	data["evidence"] = place
	event, err := bus.New(wire.NewID(), kind, data)
	event.Time = wire.At(moment)
	if err == nil {
		err = bus.Publish(t.Context(), event)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// noticed reports whether the health report of the unit has a notice.
func (s *stage) noticed(name string) bool {
	return strings.Contains(fmt.Sprint(s.unit.Report().Notices), name)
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

// session has the claims of a person in the area sales, or of an agent that acts for the person. A service
// account has its task from Ben.
func session(person wire.Pseudonym, agents ...wire.Pseudonym) callctx.Token {
	claims := callctx.Token{Subject: person, Area: "sales"}
	if person.IsServiceAccount() {
		claims.Instructor = ben
	}
	for _, agent := range agents {
		claims.Actor, claims.Delegation = &callctx.Actor{Subject: agent, Runtime: wire.NewID()}, wire.NewID()
		claims.Step, claims.Autonomy = &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1}, "supervised"
	}
	return claims
}

// client returns a client of the unit for a component that calls for a person or their agent.
func (s *stage) client(caller string, person wire.Pseudonym, agents ...wire.Pseudonym) *client.Client {
	provider := client.Provider{Workload: "k12", Address: s.unit.Address(), Contract: api.Experience}
	return s.Client(caller, provider, s.Issuer.Session(session(person, agents...)))
}

// call sends a request in a run of its own and returns the code with which the unit refuses it, or an
// empty text.
func (s *stage) call(calls *client.Client, operation string, input client.Input, answer any) string {
	s.t.Helper()
	return s.callIn(servicetest.Run(s.t), calls, operation, input, answer)
}

// callIn sends a request in a given run.
func (s *stage) callIn(
	ctx context.Context, calls *client.Client, operation string, input client.Input, answer any,
) string {
	s.t.Helper()
	_, err := calls.Call(ctx, operation, input, answer)
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k12.")
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return ""
}

// wait waits until something is as expected.
func (s *stage) wait(what string, reached func() bool) {
	s.t.Helper()
	for end := time.Now().Add(30 * time.Second); !reached(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatal("still waiting: " + what)
		}
	}
}

// keyed returns the header of a request with an Idempotency-Key.
func keyed(key string) http.Header { return http.Header{"Idempotency-Key": {key}} }

// text reads one value from the database as a text.
func (s *stage) text(statement string, arguments ...any) (found string) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// execute changes the database behind the back of the unit.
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

// breaks lets every change of what a table has fail until mend is called.
func (s *stage) breaks(table string) (mend func()) {
	s.t.Helper()
	s.execute(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'the database fails'; END $$`)
	s.execute("CREATE TRIGGER refuse BEFORE UPDATE OR DELETE ON " + table +
		" FOR EACH STATEMENT EXECUTE FUNCTION refuse()")
	return func() { s.execute("DROP TRIGGER refuse ON " + table) }
}

// everything returns the whole database as a text, to look for what must not be in it.
func (s *stage) everything() string {
	s.t.Helper()
	return s.text("SELECT database_to_xml(true, false, '')::text")
}
