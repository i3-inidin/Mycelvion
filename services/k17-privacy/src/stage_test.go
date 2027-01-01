// The stage of the tests: the running unit with a real database, a real event transport and a consumer
// of its events. The trust kernel is a stand-in, and what K02 knows about people comes from the test.

package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/exports"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/api"
)

// The people of the tests. Lena and Lars set legal holds, Dora answers for data protection, Mia and Mats
// have only their own data. All of them belong to the area default, Olga does everything in another one.
const (
	mia  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	mats wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	lena wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
	lars wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp44"
	dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp45"
	olga wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp46"
)

const (
	other wire.Area = "other"
	// patience bounds how long something may take that happens beside a call.
	patience = 20 * time.Second
)

// rights has what K03 allows whom. The area is always that of the token. Nobody needs a right for their
// own requests.
var rights = map[wire.Pseudonym][]string{
	lena: {"legal-hold.read", "legal-hold.manage"},
	lars: {"legal-hold.read", "legal-hold.manage"},
	olga: {"legal-hold.read", "legal-hold.manage", "privacy.manage"},
	dora: {"legal-hold.read", "privacy.manage", "privacy.read", "pilot.manage"},
}

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	carrier   *eventstest.Transport
	unit      *trusttest.Unit
	directory *directory
	knowledge *knowledge
	shelves   *shelves
	models    *models
	notary    *notary
	heard     *heard
	database  *store.Store
	settings  map[string]string

	mu    sync.Mutex
	clock time.Time
}

// start runs the unit at noon in the middle of a month.
func start(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, heard: &heard{}}
	made.clock = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	made.Vault.Clock(made.now)
	made.Chain.Begin(made.clock)
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		for _, action := range rights[asked.Subject] {
			if asked.Action == action && asked.Resource.Type == "PrivacyScope" {
				return true
			}
		}
		return false
	})
	made.directory, made.knowledge = startDirectory(t, made.Kernel), newKnowledge(t)
	made.notary, made.models = startNotary(t, made.Kernel), startModels(t, made.Kernel)
	made.shelves = startShelves(t, made.Kernel, map[string]server.Handlers{"k09": made.knowledge.handlers()})
	made.carrier = eventstest.Start(t, made.Installation, transport.Unit{Workload: "k17", Publishes: api.Events},
		transport.Unit{Workload: "k01", Follows: followed}, transport.Unit{Workload: "k16", Follows: followed[:1]})
	settings := storetest.Settings(t, made.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if made.database, err = storetest.OpenWith(t, made.Installation, settings, steps); err != nil {
		t.Fatal(err)
	}
	settings["FACTS_ADDRESS"], settings["CONTACT"] = made.directory.address, contact
	settings["K13_CHECKPOINT_ADDRESS"], settings["K10_ADDRESS"] = made.notary.address, made.models.address
	for holder, address := range made.shelves.addresses {
		if holder != "k02" { // The address of K02 is that of the trust kernel, which has no data of people.
			settings[strings.ToUpper(holder)+"_ADDRESS"] = address
		}
	}
	settings["TELEMETRY_INTERVAL"] = "1s"
	maps.Copy(settings, made.carrier.Settings())
	made.settings = settings
	made.runs()
	if _, err := unittest.Run(t, made.Installation, "k01", made.carrier.Settings(), made.heard.follow); err != nil {
		t.Fatal(err)
	}
	made.compared()
	return made
}

// runs starts the unit. What it does after some time happens at once.
func (s *stage) runs() {
	s.t.Helper()
	own := component()
	own.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		connected, err := connect(ctx, base)
		if err != nil {
			return nil, err
		}
		connected.holds.Now, connected.requests.Now, connected.facts.Now = s.now, s.now, s.now
		connected.pilots.Now, connected.over.Now, connected.losses.Now = s.now, s.now, s.now
		connected.pause, connected.comparison = 100*time.Millisecond, 100*time.Millisecond
		connected.requests.Sources, err = exports.New(holders.All(), s.shelves.addresses, connected.kernel.Client)
		if err != nil {
			return nil, err
		}
		return serve(base, connected)
	}
	s.unit = s.Start(own, s.settings)
	s.unit.Address()
}

// compared waits until K17 has compared its database with the evidence chain. Holders get no answer before.
func (s *stage) compared() {
	s.t.Helper()
	s.wait("the comparison with the evidence chain", func() bool {
		return s.ask("k16", "checkLegalHolds", about(mia), nil) == ""
	})
}

// about is a question about a person.
func about(person wire.Pseudonym) client.Input {
	return client.Input{Query: url.Values{"pseudonym": {string(person)}}}
}

// now is the clock of the unit, and pass moves it.
func (s *stage) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

func (s *stage) pass(by time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(by)
}

// provider describes the unit for its callers.
func (s *stage) provider() client.Provider {
	return client.Provider{Workload: "k17", Address: s.unit.Address(), Contract: api.Privacy}
}

// person returns a client of the unit for somebody who is signed in at K01.
func (s *stage) person(person wire.Pseudonym) *client.Client {
	claims := callctx.Token{Subject: person}
	if person == olga {
		claims.Area = other
	}
	return s.Client("k01", s.provider(), s.Issuer.Session(claims))
}

// agentOf returns a client of the unit for an agent that acts for a person.
func (s *stage) agentOf(person wire.Pseudonym) *client.Client {
	return s.Client("k01", s.provider(), s.Issuer.Session(callctx.Token{
		Subject: person, Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"}, Delegation: wire.NewID(),
		Autonomy: "supervised", Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	}))
}

// call sends what a person wants and returns the code with which the unit refuses it, or an empty text.
func (s *stage) call(person wire.Pseudonym, operation string, input client.Input, answer any) string {
	s.t.Helper()
	return s.send(s.person(person), "audit", operation, input, answer)
}

// ask sends a call of a component on its own account.
func (s *stage) ask(component, operation string, input client.Input, answer any) string {
	s.t.Helper()
	return s.send(s.Client(component, s.provider(), nil), privacy.Purpose, operation, input, answer)
}

// send sends a request with a purpose.
func (s *stage) send(calls *client.Client, purpose, operation string, input client.Input, answer any) string {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall(purpose))
	defer cancel()
	_, err := calls.Call(ctx, operation, input, answer)
	return s.refused(err)
}

// refused returns the code with which the unit refuses a call, or an empty text if it does not.
func (s *stage) refused(err error) string {
	s.t.Helper()
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k17.")
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return ""
}

// sends is a request with a new key.
func sends(path map[string]string, body any) client.Input {
	return client.Input{Path: path, Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: body}
}

// count returns a number from the database.
func (s *stage) count(statement string, arguments ...any) (found int) {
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

// notice waits until the health report has a notice, or until it has it no more.
func (s *stage) notice(text string, there bool) {
	s.t.Helper()
	s.wait(fmt.Sprintf("notice %q: %t", text, there), func() bool {
		return strings.Contains(strings.Join(s.unit.Report().Notices, "\n"), text) == there
	})
}

// silent fails the test when a log line names a person.
func (s *stage) silent() {
	s.t.Helper()
	for _, line := range s.unit.Log.Messages() {
		if strings.Contains(line, "p-01h2xcejqtf2nbrexx3vqjhp") {
			s.t.Errorf("the log names a person: %s", line)
		}
	}
}
