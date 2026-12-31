// The bench of the tests: a worker between a source in memory and a stand-in for K09, in virtual time.

package syncs_test

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/connectortest"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/worker"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	interval = 15 * time.Minute
	week     = 7 * 24 * time.Hour
	// largest is how many bytes a content may have here.
	largest = 100
	// moment is long enough for everything that needs no pause.
	moment = time.Second
)

// bench is a running worker with what is on both sides of it.
type bench struct {
	*syncs.Worker

	cabinet *connectortest.Cabinet
	shelf   *connectortest.Shelf
	gate    *gate
	log     *servicetest.Log
	started time.Time
}

// gate is a halt state that a test sets.
type gate struct {
	mu     sync.Mutex
	halted bool
}

// Check implements syncs.Gate.
func (g *gate) Check(callctx.Call) *problem.Problem {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.halted {
		return worker.Catalogue.New("halted.halt")
	}
	return nil
}

// halt orders a halt or ends it.
func (g *gate) halt(ordered bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.halted = ordered
}

// try runs a worker for a source with this rights mode and lets a test act. The change is for tests that need
// other settings or a source with something in it.
func try(t *testing.T, mode string, change func(*bench, *syncs.Settings), act func(t *testing.T, on *bench)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		on := &bench{
			cabinet: connectortest.NewCabinet(), shelf: connectortest.NewShelf("files", mode), gate: &gate{},
			log: servicetest.NewLog(), started: time.Now(),
		}
		settings := syncs.Settings{
			Adapter: on.cabinet, Standard: "files", Keeper: on.shelf, Gate: on.gate, Problems: worker.Catalogue,
			Log: slog.New(on.log), Interval: interval, Complete: week, AtATime: 4, Largest: largest,
		}
		if change != nil {
			change(on, &settings)
		}
		on.Worker = syncs.New(settings)
		ctx, end := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- on.Run(ctx) }()
		act(t, on)
		end()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}

// with puts items into the cabinet before the worker begins.
func with(names ...string) func(*bench, *syncs.Settings) {
	return func(on *bench, _ *syncs.Settings) {
		for _, name := range names {
			on.put(name, "content of "+name)
		}
	}
}

// put makes an item in the cabinet or gives it another content.
func (b *bench) put(name, content string) {
	b.cabinet.Set(connector.Item{ID: name, MediaType: "text/plain", Title: name}, content)
}

// has checks that K09 has these items and nothing else.
func (b *bench) has(t *testing.T, names ...string) {
	t.Helper()
	kept := b.shelf.Has()
	for _, name := range names {
		if _, known := kept[name]; !known {
			t.Errorf("K09 does not have %s", name)
		}
	}
	if len(kept) != len(names) {
		t.Errorf("K09 has %d items, expected %v", len(kept), names)
	}
}

// calls returns what K09 was asked to do about items, in the order in which it was.
func (b *bench) calls() []string {
	var calls []string
	for _, call := range b.shelf.Calls(
		connectortest.Deliver, connectortest.Share, connectortest.Stale, connectortest.Delete,
	) {
		calls = append(calls, call.Operation+" "+call.Item)
	}
	return calls
}

// looks returns how often the cabinet was asked for everything, and how often for changes since a token.
func (b *bench) looks() (full, delta int) {
	for _, question := range b.cabinet.Asked() {
		switch {
		case question == connectortest.Changes:
			full++
		case strings.HasPrefix(question, connectortest.Changes):
			delta++
		}
	}
	return full, delta
}

// gaps returns the times between the calls for an operation.
func (b *bench) gaps(operation string) []time.Duration {
	calls := b.shelf.Calls(operation)
	var gaps []time.Duration
	for index := 1; index < len(calls); index++ {
		gaps = append(gaps, calls[index].At.Sub(calls[index-1].At))
	}
	return gaps
}

// failing returns a fault of K09 at one operation.
func failing(operation, reason string) func(connectortest.Call) string {
	return func(call connectortest.Call) string {
		if call.Operation == operation {
			return reason
		}
		return ""
	}
}

// nothing is a K09 without faults.
func nothing(connectortest.Call) string { return "" }

// same checks a list against what a test expects.
func same[T comparable](t *testing.T, what string, found []T, expected ...T) {
	t.Helper()
	if !slices.Equal(found, expected) {
		t.Errorf("%s: %v, expected %v", what, found, expected)
	}
}
