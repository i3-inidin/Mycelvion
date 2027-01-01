// The stage of the tests: the running unit with a real database, a real event transport and a verifier
// that follows its events. The trust kernel is a stand-in.

package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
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
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/api"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	// patience bounds how long something may take that happens beside a call.
	patience = 20 * time.Second
)

// ours are the events of K19.
var ours = transport.Follow{Provider: api.Events, Subject: "mycelvion.k19.tokens"}

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	settings map[string]string
	unit     *trusttest.Unit
	budget   *reservations
	carrier  *eventstest.Transport
	heard    *heard
	database *store.Store
	// ledger is that of the unit.
	ledger *postgres.Ledger
}

// prepare returns everything around the unit.
func prepare(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, budget: &reservations{}, heard: &heard{}}
	made.carrier = eventstest.Start(t, made.Installation,
		transport.Unit{Workload: "k19", Publishes: api.Events, Follows: announcements.Followed},
		transport.Unit{Workload: "k20", Follows: []transport.Follow{ours}},
		transport.Unit{Workload: "k02", Publishes: announcements.Identity},
		transport.Unit{Workload: "k18", Publishes: announcements.Operations})
	made.settings = storetest.Settings(t, made.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if made.database, err = storetest.OpenWith(t, made.Installation, made.settings, steps); err != nil {
		t.Fatal(err)
	}
	maps.Copy(made.settings, made.carrier.Settings())
	made.settings["K16_ADDRESS"] = made.budget.serve(made)
	if _, err := unittest.Run(t, made.Installation, "k20", made.carrier.Settings(), made.heard.follow); err != nil {
		t.Fatal(err)
	}
	return made
}

// run starts the unit. It answers from now on, but it may not be ready.
func (s *stage) run() {
	s.t.Helper()
	own := component()
	own.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		connected, err := connect(ctx, base)
		if err != nil {
			return nil, err
		}
		s.ledger = connected.ledger
		return serve(base, connected)
	}
	s.unit = s.Start(own, s.settings)
	s.address()
}

// address returns where the unit answers.
func (s *stage) address() string {
	s.t.Helper()
	return "https://" + s.unit.Log.Attribute(s.t, "ready", "address")
}

// start runs the unit with a new ledger, and waits for its first epoch.
func start(t *testing.T) *stage {
	t.Helper()
	made := prepare(t)
	made.run()
	made.unit.Address()
	made.wait("the first epoch", func() bool { return len(made.heard.all()) == 1 })
	made.heard.forget()
	return made
}

// acting is the purpose under which Anna's agent pays.
const acting = "act-on-behalf"

// call sends a request of a component and returns the code with which the unit refuses it, or an empty
// text.
func (s *stage) call(caller, operation string, input client.Input, answer any) string {
	s.t.Helper()
	return s.callAs(callctx.Token{Subject: anna}, caller, operation, input, answer)
}

// callAs is call with the claims of the access token.
func (s *stage) callAs(
	token callctx.Token, caller, operation string, input client.Input, answer any,
) string {
	s.t.Helper()
	provider := client.Provider{Workload: "k19", Address: s.address(), Contract: api.ActionToken}
	calls := s.Client(caller, provider, s.Issuer.Session(token))
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall(acting))
	defer end()
	_, err := calls.Call(ctx, operation, input, answer)
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k19.")
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return ""
}

// issued returns a token in an area that has left K19, as if somebody had asked for it. It shares only the
// person, the agent, the tool and the action with others.
func (s *stage) issued(area wire.Area) ledger.Token {
	s.t.Helper()
	at, err := s.ledger.Position(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	now, run := time.Now(), wire.NewID()
	claims := tokens.Claims{
		ID: wire.NewID(), Subject: anna, Area: area, Action: "payment.create", Tool: "erp-payments@3.2.0",
		Actor: &callctx.Actor{Subject: helper, Runtime: wire.NewID()}, Delegation: wire.NewID(),
		Step:       callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
		Parameters: payment, Epoch: at.Epoch, IssuedAt: now.Unix(), Expires: now.Unix() + 120,
		Decisions: tokens.Decisions{Access: wire.NewID(), Reservation: wire.NewID(), Gateway: wire.NewID()},
	}
	made, err := s.ledger.Reserve(servicetest.Run(s.t), ledger.Token{
		Basis:  revocations.Basis{Seen: at.Number, Authorized: now, SignedIn: now},
		Claims: claims, Run: run, Reaches: claims.Reaches(run, ""), State: ledger.Reserved,
		Request: wire.SHA256([]byte(claims.ID)), Content: wire.SHA256([]byte("a request")),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	gone, err := s.ledger.Leave(s.t.Context(), made.Claims.ID, tokens.Purpose+"/"+string(claims.ID)+"@1")
	if err != nil {
		s.t.Fatal(err)
	}
	return gone
}

// query reads one value from the database beside the unit.
func (s *stage) query(statement string, into any) error {
	return s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement).Scan(into)
	})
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

// wait returns as soon as a condition holds.
func (s *stage) wait(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not seen in time: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// entries waits for the entries of a type and returns their fields.
func (s *stage) entries(kind string, count int) []string {
	s.t.Helper()
	s.wait(fmt.Sprintf("%d entries %s", count, kind), func() bool { return len(s.Chain.Entries(kind)) >= count })
	var fields []string
	for _, entry := range s.Chain.Entries(kind) {
		fields = append(fields, string(entry.Fields))
	}
	return fields
}

// heard keeps the events a verifier got.
type heard struct {
	mu     sync.Mutex
	events []string
}

// follow connects the verifier.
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
	h.events = append(h.events, event.Type+" "+string(text))
	return nil
}

// all returns the events so far.
func (h *heard) all() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.events)
}

// forget lets a test begin with no event.
func (h *heard) forget() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = nil
}

// expect waits until exactly these events have come.
func (s *stage) expect(wanted ...string) {
	s.t.Helper()
	var got []string
	s.wait(fmt.Sprintf("the events %q", wanted), func() bool {
		got = s.heard.all()
		return len(got) >= len(wanted)
	})
	if !slices.Equal(got, wanted) {
		s.t.Errorf("events %q instead of %q", got, wanted)
	}
}
