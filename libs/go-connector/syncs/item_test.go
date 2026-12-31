// Tests of what a worker does with single items, above all when something does not work.

package syncs_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/connectortest"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
)

// team are the readers of one group.
func team(name string) connector.Rights { return connector.Rights{Groups: []string{name}} }

// broken is a source with a fault at one question, about one item or, without a name, about any.
func broken(question, name string, fault error) func(string, string) error {
	return func(asked, id string) error {
		if asked == question && (name == "" || id == name) {
			return fault
		}
		return nil
	}
}

// readers checks who may read an item according to K09. Without a group nobody may.
func readers(t *testing.T, on *bench, name, group string) {
	t.Helper()
	found := on.shelf.Has()[name].Readers
	switch {
	case found == nil:
		t.Errorf("K09 knows no readers of %s", name)
	case group == "" && !found.Stale, group != "" && (found.Stale || !slices.Equal(found.Groups, []string{group})):
		t.Errorf("readers of %s are %+v, expected %q", name, *found, group)
	}
}

// leftOut checks how many items K09 does not have as the source has them.
func leftOut(t *testing.T, on *bench, expected int) {
	t.Helper()
	if found := on.shelf.Reached().LeftOut; found != expected {
		t.Errorf("%d items are left out, expected %d", found, expected)
	}
}

func TestReadersComeBeforeTheContent(t *testing.T) {
	try(t, "taken_over", with("a"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.put("a", "new")
		on.cabinet.Allow("a", team("sales"))
		time.Sleep(interval)
		same(t, "calls", on.calls(), connectortest.Deliver+" a",
			connectortest.Stale+" a", connectortest.Share+" a", connectortest.Deliver+" a")
		readers(t, on, "a", "sales")
		on.cabinet.Allow("a", team("board"))
		time.Sleep(interval)
		same(t, "calls", on.calls()[4:], connectortest.Stale+" a", connectortest.Share+" a")
		readers(t, on, "a", "board")
	})
}

func TestNobodyReadsAnItemWhoseReadersAreNotKnown(t *testing.T) {
	try(t, "taken_over", with("a", "b"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.cabinet.Fail(broken(connectortest.Rights, "", errors.New("no answer")))
		on.cabinet.Allow("a", team("sales"))
		time.Sleep(interval)
		readers(t, on, "a", "")
		leftOut(t, on, 1)
		on.cabinet.Fail(broken("", "", nil))
		time.Sleep(interval)
		readers(t, on, "a", "sales")
		leftOut(t, on, 0)
		on.cabinet.Allow("b", connector.Rights{Groups: slices.Repeat([]string{"many"}, 5001)})
		time.Sleep(interval)
		readers(t, on, "b", "")
		leftOut(t, on, 1)
	})
}

func TestAnItemWithoutAClassLeavesK09(t *testing.T) {
	try(t, "mapped", with("a"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.shelf.Fail(failing(connectortest.Deliver, "invalid.label"))
		on.put("a", "secret")
		time.Sleep(interval)
		on.has(t)
		leftOut(t, on, 1)
		on.shelf.Fail(nothing)
		time.Sleep(3 * interval)
		on.has(t)
		on.shelf.Change(func(*syncs.Source) {})
		time.Sleep(interval)
		on.has(t, "a")
		leftOut(t, on, 0)
	})
}

func TestWhatK09RefusesIsNotOfferedEveryTime(t *testing.T) {
	without := func(on *bench, settings *syncs.Settings) {
		settings.Adapter = tokenless{on.cabinet}
		on.put("a", "one")
		on.shelf.Fail(failing(connectortest.Deliver, "conflict.erased"))
	}
	try(t, "mapped", without, func(t *testing.T, on *bench) {
		time.Sleep(3*interval + moment)
		same(t, "calls", on.calls(), connectortest.Deliver+" a")
		leftOut(t, on, 1)
		on.put("a", "two")
		time.Sleep(3 * interval)
		same(t, "calls", on.calls(), connectortest.Deliver+" a", connectortest.Deliver+" a")
		time.Sleep(week)
		same(t, "calls", on.calls()[2:], connectortest.Deliver+" a")
	})
}

func TestItemsThatK09CannotTake(t *testing.T) {
	endless := strings.Repeat("a", 513)
	try(t, "mapped", with("a", endless), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.has(t, "a")
		leftOut(t, on, 1)
		on.put("a", strings.Repeat("x", largest+1))
		on.cabinet.Set(connector.Item{ID: "b", MediaType: "text/plain", Size: largest + 1}, "")
		on.cabinet.Remove(t, endless)
		time.Sleep(interval)
		if kept := string(on.shelf.Has()["a"].Content); kept != "content of a" {
			t.Errorf("K09 has %q", kept)
		}
		if slices.Contains(on.cabinet.Asked(), connectortest.Content+" b") {
			t.Error("the content of an item was read that is too large")
		}
		leftOut(t, on, 2)
	})
}

func TestWhatFailsIsTriedAgain(t *testing.T) {
	try(t, "mapped", with("a"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.cabinet.Fail(broken(connectortest.Content, "b", errors.New("a bad moment")))
		on.shelf.Fail(failing(connectortest.Deliver, "internal.unexpected"))
		on.put("b", "two")
		on.put("c", "three")
		time.Sleep(interval)
		on.has(t, "a")
		leftOut(t, on, 2)
		on.cabinet.Fail(broken("", "", nil))
		on.shelf.Fail(nothing)
		time.Sleep(interval)
		on.has(t, "a", "b", "c")
		leftOut(t, on, 0)
	})
}

func TestOnlySomeOfWhatFailsIsTriedAgain(t *testing.T) {
	try(t, "mapped", nil, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.shelf.Fail(failing(connectortest.Deliver, "internal.unexpected"))
		for number := range 1200 {
			on.put(fmt.Sprintf("n-%04d", number), "x")
		}
		time.Sleep(3 * interval)
		leftOut(t, on, 1200)
		on.shelf.Fail(nothing)
		time.Sleep(interval)
		leftOut(t, on, 200)
		time.Sleep(week)
		leftOut(t, on, 0)
	})
}

func TestTheWorkerWaitsForK09(t *testing.T) {
	try(t, "mapped", with("a"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.shelf.Fail(failing(connectortest.Deliver, "halted.evidence"))
		on.put("b", "two")
		time.Sleep(interval + 10*time.Minute)
		same(t, "pauses", on.gaps(connectortest.Deliver)[1:6],
			5*time.Second, 10*time.Second, 20*time.Second, 40*time.Second, time.Minute)
		if on.Health().State != syncs.Degraded || on.Fault() == nil {
			t.Errorf("health %+v, fault %v", on.Health(), on.Fault())
		}
		on.shelf.Fail(nothing)
		time.Sleep(time.Minute)
		on.has(t, "a", "b")
		attempts := on.shelf.Calls(connectortest.Deliver)[1:]
		if attempts[0].Key != attempts[len(attempts)-1].Key {
			t.Errorf("the attempts have different keys: %+v", attempts)
		}
		said := slices.DeleteFunc(on.log.Messages(), func(text string) bool {
			return text != "k09 takes nothing at the moment"
		})
		if len(said) != 1 || on.Fault() != nil {
			t.Errorf("%d log lines, fault %v", len(said), on.Fault())
		}
	})
}

func TestAHaltStopsTheWorker(t *testing.T) {
	try(t, "mapped", func(on *bench, settings *syncs.Settings) {
		with("a")(on, settings)
		on.gate.halt(true)
	}, func(t *testing.T, on *bench) {
		time.Sleep(time.Hour)
		if calls, asked := on.shelf.Calls(), on.cabinet.Asked(); len(calls)+len(asked) > 0 {
			t.Errorf("during a halt K09 got %+v, and the source %v", calls, asked)
		}
		on.gate.halt(false)
		time.Sleep(time.Minute)
		on.has(t, "a")
	})
}

func TestASyncThatEndsEarlyStoresNothing(t *testing.T) {
	try(t, "mapped", with("a", "b", "c"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		before := on.shelf.Reached()
		on.put("a", "new")
		on.cabinet.Remove(t, "b")
		on.shelf.Fail(failing(connectortest.Delete, "internal.unexpected"))
		time.Sleep(interval)
		if now := on.shelf.Reached(); now != before {
			t.Errorf("state %+v after a sync that ended early, before it %+v", now, before)
		}
		on.shelf.Fail(nothing)
		on.cabinet.Fail(broken(connectortest.Content, "a", connector.ErrAway))
		on.put("a", "newer")
		time.Sleep(time.Minute)
		if on.Health().State != syncs.Degraded {
			t.Errorf("health %+v", on.Health())
		}
		on.cabinet.Fail(broken(connectortest.Content, "c", connector.ErrGone))
		on.put("c", "gone in a moment")
		time.Sleep(2 * time.Minute)
		on.has(t, "a")
	})
}

func TestALongSyncLooksAtTheChangesMeanwhile(t *testing.T) {
	var names []string
	for number := range 60 {
		names = append(names, fmt.Sprintf("n-%02d", number))
	}
	one := func(on *bench, settings *syncs.Settings) {
		with(names...)(on, settings)
		settings.AtATime = 1
	}
	try(t, "taken_over", one, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		// The next full sync takes an hour, because every answer of the source takes a minute.
		on.cabinet.Slow(time.Minute)
		on.shelf.Change(func(*syncs.Source) {})
		time.Sleep(interval + 5*time.Minute)
		on.cabinet.Allow("n-59", team("sales"))
		time.Sleep(30 * time.Minute)
		readers(t, on, "n-59", "sales")
		reached := on.shelf.Reached()
		if !reached.LastFullSync.Equal(on.started) || reached.CompleteUntil.Before(on.started.Add(2*interval)) {
			t.Errorf("state %+v while the full sync runs", reached)
		}
		time.Sleep(time.Hour)
		if reached = on.shelf.Reached(); !reached.LastFullSync.Equal(on.started.Add(interval)) {
			t.Errorf("state %+v after the full sync", reached)
		}
		on.has(t, names...)
	})
}
