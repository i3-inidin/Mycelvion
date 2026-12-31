// Tests of publishing and following with a real NATS server and the event contract of K13.

package events_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed testdata/generated/k13.events.v1.json
var k13Events []byte

//go:embed testdata/generated/k14.events.v1.json
var k14Events []byte

var (
	chain    = contract.MustLoad(k13Events)
	switches = contract.MustLoad(k14Events)
	// acceptor publishes, halt follows the checkpoints and watches for signs of life.
	acceptor = transport.Unit{Workload: "k13-acceptor", Publishes: chain}
	halt     = transport.Unit{
		Workload: "k14-halt", Publishes: switches,
		Follows: []transport.Follow{{Provider: chain, Subject: checkpoints}},
		Watches: []transport.Follow{{Provider: chain, Subject: state}},
	}
)

const (
	checkpoints = "mycelvion.k13.checkpoints"
	state       = "mycelvion.k13.state"
	root        = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	patience    = 20 * time.Second
)

// size is the content of a test's events: checkpoints that differ in their size.
type size struct {
	Epoch int    `json:"epoch"`
	Size  int    `json:"size"`
	Root  string `json:"root"`
}

// record keeps what a follower handled and fails as long as it is told to.
type record struct {
	mu      sync.Mutex
	sizes   []int
	failure error
	calls   int
}

func (r *record) handle(_ context.Context, event events.Event) error {
	var got size
	if err := event.Decode(&got); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.failure != nil {
		return r.failure
	}
	r.sizes = append(r.sizes, got.Size)
	return nil
}

func (r *record) fail(reason error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// seen returns the handled sizes and the number of attempts.
func (r *record) seen() ([]int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sizes), r.calls
}

// expect waits until exactly the given sizes were handled.
func (r *record) expect(t *testing.T, sizes ...int) {
	t.Helper()
	wait(t, fmt.Sprintf("the events %v", sizes), func() bool {
		found, _ := r.seen()
		return slices.Equal(found, sizes)
	})
}

// wait returns as soon as a condition holds.
func wait(t *testing.T, what string, holds func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not seen in time: %s", what)
		}
	}
}

// stage is an installation with an event transport.
type stage struct {
	*eventstest.Transport

	t            *testing.T
	installation *servicetest.Installation
	collector    *servicetest.Collector
	settings     map[string]string
}

func start(t *testing.T) *stage {
	t.Helper()
	installation := servicetest.New(t)
	made := &stage{Transport: eventstest.Start(t, installation, acceptor, halt), t: t, installation: installation}
	made.collector, made.settings = installation.StartCollector()
	maps.Copy(made.settings, made.Settings())
	return made
}

// run starts a unit with a connection to the transport.
func (s *stage) run(
	workload string, own *contract.Contract, use func(bus *events.Bus) error,
) (bus *events.Bus, stop func()) {
	s.t.Helper()
	build := func(_ context.Context, base *unit.Base) error {
		made, err := events.Connect(base, own)
		if err != nil {
			return err
		}
		bus = made
		return use(made)
	}
	stop, err := unittest.Run(s.t, s.installation, workload, s.settings, build)
	if err != nil {
		s.t.Fatal(err)
	}
	return bus, stop
}

// source starts a unit that publishes and waits for its connection.
func (s *stage) source() *events.Bus {
	s.t.Helper()
	bus, _ := s.run("k13-acceptor", chain, func(*events.Bus) error { return nil })
	wait(s.t, "a connection", func() bool { return bus.Fault() == nil })
	return bus
}

// follow starts the unit that follows the checkpoints.
func (s *stage) follow(with *record) (bus *events.Bus, stop func()) {
	s.t.Helper()
	return s.run("k14-halt", switches, func(bus *events.Bus) error {
		return bus.Follow(chain, checkpoints, with.handle)
	})
}

// publish sends one checkpoint and fails the test if the transport does not store it.
func publish(t *testing.T, bus *events.Bus, count int) {
	t.Helper()
	if err := bus.Publish(t.Context(), checkpoint(t, bus, count)); err != nil {
		t.Fatal(err)
	}
}

func checkpoint(t *testing.T, bus *events.Bus, count int) events.Event {
	t.Helper()
	event, err := bus.New(wire.NewID(), "k13.checkpoint.created", size{Epoch: 1, Size: count, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func TestEveryEventArrivesInOrderAlsoAfterAnAbsence(t *testing.T) {
	server := start(t)
	source := server.source()
	publish(t, source, 1)
	publish(t, source, 2)
	first, second := &record{}, &record{}
	_, stop := server.follow(first)
	first.expect(t, 1, 2)
	stop()
	publish(t, source, 3)
	server.follow(second)
	publish(t, source, 4)
	second.expect(t, 3, 4)
}

func TestAnEventThatFailsComesAgainBeforeTheNext(t *testing.T) {
	server := start(t)
	source := server.source()
	got := &record{failure: errors.New("the database is away")}
	follower, _ := server.follow(got)
	publish(t, source, 1)
	publish(t, source, 2)
	wait(t, "a second attempt", func() bool { _, calls := got.seen(); return calls >= 2 })
	if fault := follower.Fault(); fault == nil || !strings.Contains(fault.Error(), "the database is away") {
		t.Errorf("the health report says %v", fault)
	}
	got.fail(nil)
	got.expect(t, 1, 2)
	wait(t, "a healthy follower", func() bool { return follower.Fault() == nil })
}

func TestEventsOutsideTheContractAreRefusedAndRepeatsRecognised(t *testing.T) {
	server := start(t)
	source := server.source()
	got := &record{}
	follower, _ := server.follow(got)
	defect := server.Connect(t, "k13-acceptor")
	repeated := checkpoint(t, source, 1)
	for _, text := range []string{"no JSON", `{"specversion":"1.0"}`, marshal(t, repeated), marshal(t, repeated)} {
		if _, err := defect.Publish(t.Context(), checkpoints, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, source, 2)
	got.expect(t, 1, 2)
	if fault := follower.Fault(); fault == nil || !strings.Contains(fault.Error(), "refused on "+checkpoints) {
		t.Errorf("the health report says %v", fault)
	}
	if _, err := source.New(wire.NewID(), "k13.checkpoint.created", map[string]any{"size": "many"}); err == nil {
		t.Error("a unit can make an event outside its contract")
	}
	if _, err := source.New(wire.NewID(), "k14.halted", size{}); err == nil {
		t.Error("a unit can make an event of another component")
	}
	server.collector.Await(t, "k13-acceptor", "mycelvion.k13.events.published")
	server.collector.Await(t, "k14-halt", "mycelvion.k14.events.handled", "mycelvion.k14.events.delay",
		`"refused"`, `"repeated"`, `"done"`)
}

func TestSignsOfLifeAreOnlyThoseOfTheMoment(t *testing.T) {
	server := start(t)
	source := server.source()
	beat := func(count int) {
		event, err := source.New(wire.NewID(), "k13.heartbeat", map[string]any{"acceptor": "ready", "size": count})
		if err == nil {
			err = source.Publish(t.Context(), event)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	beat(1)
	seen := make(chan int, 100)
	watcher, _ := server.run("k14-halt", switches, func(bus *events.Bus) error {
		return bus.Watch(chain, state, func(event events.Event) {
			var got size
			if err := event.Decode(&got); err != nil {
				t.Error(err)
			}
			seen <- got.Size
		})
	})
	wait(t, "a connection", func() bool { return watcher.Fault() == nil })
	for range 100 {
		beat(2)
		select {
		case got := <-seen:
			if got != 2 {
				t.Errorf("a sign of life from before: %d", got)
			}
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Error("no sign of life arrives")
}

func TestWithoutATransportPublishingFailsAtOnceAndTheUnitRuns(t *testing.T) {
	server := start(t)
	source := server.source()
	got := &record{}
	server.follow(got)
	publish(t, source, 1)
	got.expect(t, 1)
	if err := server.Stop(); err != nil {
		t.Fatal(err)
	}
	wait(t, "a notice", func() bool { return source.Fault() != nil })
	begin := time.Now()
	err := source.Publish(t.Context(), checkpoint(t, source, 2))
	if found, isProblem := problem.As(err); !isProblem || found.Code != "k13.unavailable.provider" {
		t.Errorf("publishing gives %v", err)
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("publishing fails only after %s", took)
	}
	if err := server.Continue(); err != nil {
		t.Fatal(err)
	}
	wait(t, "the connection again", func() bool { return source.Fault() == nil })
	publish(t, source, 3)
	got.expect(t, 1, 3)
}
