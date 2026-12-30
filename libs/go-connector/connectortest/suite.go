// The tests that every connector passes, whatever its source is.

package connectortest

import (
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/worker"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// The names of the items in the tests. The first one has what can go wrong in an address.
const (
	travel   = "Rules/Übersicht & Reisen, 100 %?.txt"
	holidays = "Rules/holidays.txt"
)

// Source is what the tests change behind a connector.
type Source interface {
	// Put makes an item or gives it another content. The name says where the item is.
	Put(t *testing.T, name, content string)
	Remove(t *testing.T, name string)
	// Away takes the whole source away, or brings it back.
	Away(t *testing.T, away bool)
}

// Subject is a connector with a source that has no items yet.
type Subject struct {
	Connector worker.Connector
	Source    Source
	// Mode is the rights mode of the source.
	Mode string
	// Settings lead the connector to its source.
	Settings map[string]string
	// Name returns the ID of an item at the connector. Without it that is the name itself.
	Name func(name string) string
}

// Open prepares a connector for a test.
type Open func(t *testing.T, kernel *trusttest.Kernel) Subject

// Check runs the tests.
func Check(t *testing.T, open Open) {
	t.Run("the contract holds", func(t *testing.T) { checkContract(t, open) })
	t.Run("K09 gets what the source has", func(t *testing.T) { checkSyncs(t, open) })
	t.Run("nothing is delivered twice after a restart", func(t *testing.T) { checkRestart(t, open) })
	t.Run("the worker waits for K09", func(t *testing.T) { checkPatience(t, open) })
	t.Run("a source that is away is not an empty one", func(t *testing.T) { checkAway(t, open) })
	t.Run("a stopped source delivers nothing", func(t *testing.T) { checkStopped(t, open) })
}

// Stage is a running connector with the K09 that it delivers to.
type Stage struct {
	Subject

	Shelf *Shelf
	Unit  *trusttest.Unit

	t        *testing.T
	kernel   *trusttest.Kernel
	settings map[string]string
	// calls is K09 as a caller of the connector.
	calls *client.Client
}

// Start runs a connector that syncs every second.
func Start(t *testing.T, open Open) *Stage {
	t.Helper()
	kernel := trusttest.New(t)
	made := &Stage{Subject: open(t, kernel), t: t, kernel: kernel}
	made.Shelf = NewShelf(made.Connector.Standard, made.Mode)
	made.settings = made.Shelf.Serve(kernel)
	made.settings["SYNC_INTERVAL"] = "1s"
	maps.Copy(made.settings, made.Settings)
	made.Run()
	return made
}

// Run runs the connector, also once more after a stop.
func (s *Stage) Run() {
	s.t.Helper()
	s.Unit = s.kernel.Start(s.Connector.Unit(s.Connector.Workload), s.settings)
	s.calls = s.kernel.Client("k09", client.Provider{
		Workload: s.Connector.Workload, Address: s.Unit.Address(), Contract: worker.Contract,
	}, nil)
}

// Sync asks the connector for a sync now. The error is what the connector itself has said.
func (s *Stage) Sync(kind syncs.Kind) error {
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("system.ingest"))
	defer end()
	_, err := s.calls.Call(ctx, "startSync", client.Input{Body: map[string]any{"kind": kind}}, nil)
	if refusal, refused := client.Received(err); refused {
		return refusal
	}
	return err
}

// ID returns the ID of an item at the connector.
func (s *Stage) ID(name string) string {
	if s.Name == nil {
		return name
	}
	return s.Name(name)
}

// Await waits until K09 has these contents and nothing else, by the names of the items.
func (s *Stage) Await(expected map[string]string) {
	s.t.Helper()
	s.Shelf.Await(s.t, "the contents of a test", func(items map[string]Kept) bool {
		for name, content := range expected {
			if kept, known := items[s.ID(name)]; !known || string(kept.Content) != content {
				return false
			}
		}
		return len(items) == len(expected)
	})
}

// Turns waits for as many further syncs.
func (s *Stage) Turns(count int) {
	s.t.Helper()
	before := len(s.Shelf.Calls(Own))
	s.Until("another sync", func() bool { return len(s.Shelf.Calls(Own)) > before+count })
}

// State asks the connector how it is.
func (s *Stage) State() string {
	s.t.Helper()
	var answer struct {
		State string `json:"state"`
	}
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("operations"))
	defer end()
	if _, err := s.calls.Call(ctx, "health", client.Input{}, &answer); err != nil {
		s.t.Fatal(err)
	}
	return answer.State
}

// Until waits until something holds.
func (s *Stage) Until(expected string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("there was never %s", expected)
		}
	}
}

// checkContract checks the unit against k09.connector.v1.
func checkContract(t *testing.T, open Open) {
	subject := open(t, trusttest.New(t))
	settings := map[string]string{"K09_INGEST_ADDRESS": "https://127.0.0.1:1"}
	maps.Copy(settings, subject.Settings)
	contracttest.Check(t, contracttest.Unit{
		Component: subject.Connector.Unit(subject.Connector.Workload), Settings: settings,
		DuringHalt: []string{"health"},
	})
}

// checkSyncs checks what becomes of new, changed and removed items.
func checkSyncs(t *testing.T, open Open) {
	stage := Start(t, open)
	stage.Source.Put(t, travel, "By train.")
	stage.Source.Put(t, holidays, "Thirty days.")
	stage.Await(map[string]string{travel: "By train.", holidays: "Thirty days."})
	kept := stage.Shelf.Has()[stage.ID(travel)]
	if kept.Version == "" || kept.MediaType == "" || kept.Title == "" || kept.Modified.IsZero() {
		t.Errorf("K09 does not know everything about an item: %+v", kept.Item)
	}
	if mapped := kept.Readers == nil; mapped != (stage.Mode == "mapped") {
		t.Errorf("rights %+v for the mode %s", kept.Readers, stage.Mode)
	}
	stage.Source.Put(t, travel, "By train or by bus.")
	stage.Source.Remove(t, holidays)
	stage.Await(map[string]string{travel: "By train or by bus."})
	stage.Until("a sync that came to its end", func() bool { return stage.State() == syncs.Ready })
	if reached := stage.Shelf.Reached(); reached.LastFullSync.IsZero() || reached.CompleteUntil.IsZero() {
		t.Errorf("K09 does not know how far it has the source: %+v", reached)
	}
}

// checkRestart checks that a worker goes on where the one before it was.
func checkRestart(t *testing.T, open Open) {
	stage := Start(t, open)
	stage.Source.Put(t, travel, "By train.")
	stage.Await(map[string]string{travel: "By train."})
	stage.Until("a stored state", func() bool { return !stage.Shelf.Reached().LastFullSync.IsZero() })
	if err := stage.Unit.Stop(); err != nil {
		t.Fatal(err)
	}
	delivered := len(stage.Shelf.Calls(Deliver))
	stage.Source.Put(t, holidays, "Thirty days.")
	stage.Run()
	stage.Await(map[string]string{travel: "By train.", holidays: "Thirty days."})
	stage.Turns(1)
	for _, call := range stage.Shelf.Calls(Deliver)[delivered:] {
		if call.Item != stage.ID(holidays) {
			t.Errorf("%s was delivered again", call.Item)
		}
	}
}

// checkPatience checks that nothing is lost while K09 cannot take anything.
func checkPatience(t *testing.T, open Open) {
	stage := Start(t, open)
	stage.Shelf.Fail(func(call Call) string {
		if call.Operation == Deliver {
			return "halted.evidence"
		}
		return ""
	})
	stage.Source.Put(t, travel, "By train.")
	stage.Until("a second attempt", func() bool { return len(stage.Shelf.Calls(Deliver)) > 1 })
	if state := stage.State(); state != syncs.Degraded {
		t.Errorf("the worker is %s while K09 takes nothing", state)
	}
	stage.Shelf.Fail(func(Call) string { return "" })
	stage.Await(map[string]string{travel: "By train."})
	attempts := stage.Shelf.Calls(Deliver)
	for _, call := range attempts {
		if call.Key != attempts[0].Key {
			t.Errorf("the attempts have different keys: %+v", attempts)
		}
	}
}

// checkAway checks that K09 keeps what it has while the source does not answer.
func checkAway(t *testing.T, open Open) {
	stage := Start(t, open)
	stage.Source.Put(t, travel, "By train.")
	stage.Await(map[string]string{travel: "By train."})
	stage.Source.Away(t, true)
	stage.Until("a fault", func() bool { return stage.State() == syncs.Degraded })
	reached := stage.Shelf.Reached()
	stage.Turns(2)
	if now := stage.Shelf.Reached(); now != reached {
		t.Errorf("K09 is told that it has everything until %s", now.CompleteUntil)
	}
	stage.Source.Away(t, false)
	stage.Until("the end of the fault", func() bool { return stage.State() == syncs.Ready })
	stage.Await(map[string]string{travel: "By train."})
	if deleted := stage.Shelf.Calls(Delete); len(deleted) > 0 {
		t.Errorf("deletions %+v", deleted)
	}
}

// checkStopped checks that nothing comes from a stopped source, and everything after it was started again.
func checkStopped(t *testing.T, open Open) {
	stage := Start(t, open)
	stage.Shelf.Change(func(source *syncs.Source) { source.Stopped = true })
	stage.Turns(1)
	stage.Source.Put(t, travel, "By train.")
	stage.Turns(2)
	if calls := stage.Shelf.Calls(Deliver); len(calls) > 0 {
		t.Errorf("deliveries for a stopped source: %+v", calls)
	}
	stage.Shelf.Change(func(source *syncs.Source) { source.Stopped = false })
	stage.Await(map[string]string{travel: "By train."})
}
