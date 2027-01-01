package signals_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/signals"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/watch"
)

const patience = 20 * time.Second

// stage is an installation with an event transport.
type stage struct {
	*testing.T
	*servicetest.Installation
	carrier *eventstest.Transport
}

// run starts a unit in the place of a component.
func (s *stage) run(workload string, own *contract.Contract, use func(bus *events.Bus) error) {
	s.Helper()
	build := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, own)
		if err != nil {
			return err
		}
		return use(bus)
	}
	if _, err := unittest.Run(s.T, s.Installation, workload, s.carrier.Settings(), build); err != nil {
		s.Fatal(err)
	}
}

// publisher starts a unit in the place of a component and returns how it sends events.
func (s *stage) publisher(workload string, own *contract.Contract) func(kind string, data map[string]any) {
	s.Helper()
	var sender *events.Bus
	s.run(workload, own, func(bus *events.Bus) error {
		sender = bus
		return nil
	})
	return func(kind string, data map[string]any) {
		s.Helper()
		event, err := sender.New(wire.NewID(), kind, data)
		if err != nil {
			s.Fatal(err)
		}
		s.eventually(kind+" is sent", func() bool { return sender.Publish(s.Context(), event) == nil })
	}
}

// eventually returns as soon as a condition holds.
func (s *stage) eventually(what string, holds func() bool) {
	s.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			s.Fatalf("not seen in time: %s", what)
		}
	}
}

// K14 hears over a real transport what K13 says about itself and what K15 finds.
func TestEvents(t *testing.T) {
	installation := servicetest.New(t)
	s := &stage{t, installation, eventstest.Start(t, installation,
		transport.Unit{Workload: "k13", Publishes: signals.EvidenceEvents},
		transport.Unit{Workload: "k15", Publishes: signals.QualityEvents},
		transport.Unit{
			Workload: "k14",
			Watches:  []transport.Follow{{Provider: signals.EvidenceEvents, Subject: signals.Heartbeats}},
			Follows:  []transport.Follow{{Provider: signals.QualityEvents, Subject: signals.Findings}},
		})}
	node := haltstest.New()
	node.Release(t, node.Order(t, halts.Tool, "mail-gateway").ID, 15)
	never := func(context.Context) error { return errors.New("nobody asks here") }
	watcher := watch.New(watch.Evidence(30*time.Second, never), node, 15, slog.New(slog.DiscardHandler))
	s.run("k14", nil, func(bus *events.Bus) error {
		return errors.Join(signals.Hear(bus, watcher), signals.Follow(bus, node))
	})

	k13 := s.publisher("k13", signals.EvidenceEvents)
	for _, says := range []struct {
		kind   string
		data   map[string]any
		halted bool
	}{
		{"k13.heartbeat", map[string]any{"acceptor": "halted", "size": 3}, true},
		{"k13.heartbeat", map[string]any{"acceptor": "ready", "size": 3}, false},
		{"k13.halted", map[string]any{"reason": "consistency"}, true},
	} {
		s.eventually(says.kind+" is heard", func() bool {
			k13(says.kind, says.data)
			return errors.Is(watcher.Fault(), watch.ErrHalted) == says.halted
		})
	}

	k15 := s.publisher("k15", signals.QualityEvents)
	finding := func(tool string) map[string]any {
		return map[string]any{"dimension": "tool", "subject": tool, "metric": "rejections", "z": 5, "window": "5m"}
	}
	k15("k15.quality.regression", map[string]any{
		"run": wire.NewID(), "test_set": "handbook", "area": "sales", "metric": "correct_answers",
		"before": 90, "after": 80, "rights_violation": false,
	})
	k15("k15.anomaly", finding("crm-gateway"))
	k15("k15.anomaly", finding("mail-gateway"))
	s.eventually("the halt is back", func() bool { return node.Newest().State == halts.Active })
}

// K13 and K18 are asked by their contracts. That one of them is halted is another answer than none.
func TestAsk(t *testing.T) {
	kernel := trusttest.New(t)
	chain := signals.AskEvidence(kernel.Client("k14", evidence.Provider(kernel.Chain.Address), nil))
	vault := signals.AskKeys(kernel.Client("k14", keys.Provider(kernel.Vault.Address), nil))
	for name, ask := range map[string]watch.Ask{"k13": chain, "k18": vault} {
		if err := ask(t.Context()); err != nil {
			t.Errorf("%s works, but: %v", name, err)
		}
	}
	kernel.Chain.Fail("halted.provider")
	kernel.Vault.Fail("halted.provider")
	for name, ask := range map[string]watch.Ask{"k13": chain, "k18": vault} {
		if err := ask(t.Context()); !errors.Is(err, watch.ErrHalted) {
			t.Errorf("%s is halted, but: %v", name, err)
		}
	}
	nobody := signals.AskEvidence(kernel.Client("k14", evidence.Provider("https://127.0.0.1:1"), nil))
	if err := nobody(t.Context()); err == nil || errors.Is(err, watch.ErrHalted) {
		t.Errorf("nobody answers, but: %v", err)
	}
}
