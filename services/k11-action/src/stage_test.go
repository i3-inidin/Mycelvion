// The stage of the tests: the running unit with a real database and a real event transport, stand-ins for the
// trust kernel, for K04, K16 and K19 and for the adapter of the mail gateway, and K15, which hears the events of K11.

package main

import (
	"context"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/guardians"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// patience bounds how long something may take that happens beside a call.
const patience = 20 * time.Second

// ours are the events of K11 about declarations and executions.
var ours = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k11.approvals"},
	{Provider: api.Events, Subject: "mycelvion.k11.findings"},
	{Provider: api.Events, Subject: "mycelvion.k11.outcomes"},
}

// book has the rules of the product, and one of the area: somebody sees contracts first.
type book struct{ *rulebook.Book }

// InForce implements declaration.Books.
func (b book) InForce(context.Context, wire.Area) (*rulebook.Book, error) { return b.Book, nil }

// newBook returns the rules of these tests.
func newBook(t *testing.T) book {
	t.Helper()
	rules, err := rulebook.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	seen, err := rulebook.Compile(rulebook.Content{
		ID: "office.contracts", Area: neighbourstest.Area, Tier: rulebook.TierDefault, Type: rulebook.Referral,
		Title: "Somebody sees contracts first", ReasonCode: "contract", Owner: "s-office",
		ActionTypes: []string{"mail.send"},
		Rego:        "package rule\n\nrefer if input.parameters.subject == \"Contract\"\n",
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	made, err := rulebook.NewBook(append(rules, seen))
	if err != nil {
		t.Fatal(err)
	}
	return book{made}
}

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	unit     *trusttest.Unit
	address  string
	registry *neighbourstest.Registry
	budget   *neighbourstest.Budget
	tokens   *neighbourstest.Tokens
	// mail is the adapter of the mail gateway. Nobody answers for the other tool.
	mail     *neighbourstest.Adapter
	heard    *heard
	database *store.Store
	settings map[string]string
}

// start runs the unit in an installation where everybody says yes to a mail.
func start(t *testing.T) *stage {
	t.Helper()
	made := prepare(t)
	made.run()
	made.address = made.unit.Address()
	return made
}

// run starts the unit.
func (s *stage) run() {
	s.t.Helper()
	s.unit = s.Start(under(newBook(s.t)), s.settings)
}

// prepare returns the installation before the unit runs.
func prepare(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, heard: &heard{}}
	made.registry = neighbourstest.NewRegistry(t, made.Kernel)
	made.registry.Admit(neighbourstest.MailGateway(neighbourstest.Area))
	made.budget = neighbourstest.NewBudget(t, made.Kernel)
	made.tokens = neighbourstest.NewTokens(t, made.Kernel)
	made.mail = neighbourstest.NewAdapter(t, made.Kernel, "k11-adapter-smtp")
	made.agree()
	carrier := eventstest.Start(t, made.Installation,
		transport.Unit{Workload: "k11", Publishes: api.Events, Watches: []transport.Follow{
			{Provider: registry.Events, Subject: "mycelvion.k04.admissions"},
			{Provider: registry.Events, Subject: "mycelvion.k04.entries"},
		}, Follows: []transport.Follow{{Provider: guardians.Events, Subject: guardians.Verdicts}}},
		transport.Unit{Workload: "k15", Follows: ours},
		transport.Unit{Workload: "k20", Publishes: guardians.Events})
	if _, err := unittest.Run(t, made.Installation, "k15", carrier.Settings(), made.heard.follow); err != nil {
		t.Fatal(err)
	}
	settings := storetest.Settings(t, made.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if made.database, err = storetest.OpenWith(t, made.Installation, settings, steps); err != nil {
		t.Fatal(err)
	}
	maps.Copy(settings, carrier.Settings())
	maps.Copy(settings, map[string]string{
		"CONFIGURATION_FILE": configuration, "K04_ADDRESS": made.registry.Address,
		"K16_ADDRESS": made.budget.Address, "K19_ADDRESS": made.tokens.Address,
		"K11_ADAPTER_SMTP_ADDRESS": made.mail.Address, "K11_ADAPTER_REST_ADDRESS": "https://127.0.0.1:1",
	})
	made.settings = settings
	return made
}

// under returns the unit with the rules of a test in force.
func under(rules book) unit.Component {
	own := component()
	own.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		kernel, err := trust.Connect(base)
		if err != nil {
			return nil, err
		}
		made, err := open(ctx, base, kernel)
		if err != nil {
			return nil, err
		}
		made.desk.Books, made.executor.Books = rules, rules
		return serve(base, kernel, made)
	}
	return own
}

// agree ends everything that a test has let go wrong.
func (s *stage) agree() {
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Caller == "k11" && asked.Acting == neighbourstest.Clerk && asked.Action == "mail.send"
	})
	for _, whole := range []interface{ Fail(reason string) }{s.Rules, s.Issuer, s.Chain, s.Vault} {
		whole.Fail("")
	}
	s.budget.Exhaust()
	s.mail.Say(map[string]any{"state": "done"})
	for operation, each := range map[string]interface {
		Fail(operation, reason string)
		Delay(operation string, by time.Duration)
	}{"checkAdmission": s.registry, "checkLimits": s.budget, "issue": s.tokens, "revoke": s.tokens, "consume": s.tokens,
		"checkTool": s.mail, "performAction": s.mail} {
		each.Fail(operation, "")
		each.Delay(operation, 0)
	}
}

// change changes the database beside the unit.
func (s *stage) change(statement string, arguments ...any) {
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

// heard keeps the events that K15 gets.
type heard struct {
	mu     sync.Mutex
	events []events.Event
}

// follow connects K15.
func (h *heard) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	for _, each := range ours {
		if err := bus.Follow(each.Provider, each.Subject, h.add); err != nil {
			return err
		}
	}
	return nil
}

// add keeps an event.
func (h *heard) add(_ context.Context, event events.Event) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, event)
	return nil
}

// of returns the data of the events of a type.
func (h *heard) of(t *testing.T, kind string) []map[string]any {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	var found []map[string]any
	for _, each := range h.events {
		if each.Type != kind {
			continue
		}
		var data map[string]any
		if err := each.Decode(&data); err != nil {
			t.Fatal(err)
		}
		found = append(found, data)
	}
	return found
}
