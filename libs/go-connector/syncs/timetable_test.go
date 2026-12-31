// Tests of the timetable: which sync comes when, and what follows when one ends early.

package syncs_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/connectortest"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// tokenless is a source that cannot say what has changed.
type tokenless struct{ *connectortest.Cabinet }

func (t tokenless) Changes(ctx context.Context, _ string, visit func(connector.Change) error) (string, error) {
	_, err := t.Cabinet.Changes(ctx, "", visit)
	return "", err
}

// looked checks how often the source was gone through, and how often the worker looked at its changes.
func looked(t *testing.T, on *bench, full, delta int) {
	t.Helper()
	if fulls, deltas := on.looks(); fulls != full || deltas != delta {
		t.Errorf("%d full syncs and %d looks at the changes, expected %d and %d", fulls, deltas, full, delta)
	}
}

func TestTheFirstSyncIsFullAndLaterOnesAreNot(t *testing.T) {
	try(t, "mapped", with("a", "b"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.has(t, "a", "b")
		looked(t, on, 1, 0)
		if reached := on.shelf.Reached(); !reached.LastFullSync.Equal(on.started) ||
			!reached.CompleteUntil.Equal(on.started) || reached.Token != "2" {
			t.Errorf("state %+v", reached)
		}
		on.put("c", "three")
		time.Sleep(interval)
		on.has(t, "a", "b", "c")
		looked(t, on, 1, 1)
		if reached := on.shelf.Reached(); !reached.CompleteUntil.Equal(on.started.Add(interval)) {
			t.Errorf("K09 has everything until %s", reached.CompleteUntil)
		}
		same(t, "calls", on.calls()[2:], connectortest.Deliver+" c")
		time.Sleep(week)
		if full, _ := on.looks(); full != 2 {
			t.Errorf("%d full syncs in a week", full)
		}
	})
}

func TestASourceWithoutTokensIsAlwaysGoneThrough(t *testing.T) {
	without := func(on *bench, settings *syncs.Settings) {
		settings.Adapter = tokenless{on.cabinet}
		on.put("a", "one")
	}
	try(t, "mapped", without, func(t *testing.T, on *bench) {
		time.Sleep(3*interval + moment)
		looked(t, on, 4, 0)
		same(t, "calls", on.calls(), connectortest.Deliver+" a")
		on.cabinet.Remove(t, "a")
		time.Sleep(interval)
		on.has(t)
	})
}

func TestAChangedSourceIsGoneThrough(t *testing.T) {
	try(t, "mapped", with("a"), func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.shelf.Change(func(*syncs.Source) {})
		time.Sleep(interval)
		looked(t, on, 2, 1)
		time.Sleep(interval)
		looked(t, on, 2, 2)
	})
}

func TestAForgottenTokenLeadsToAFullSync(t *testing.T) {
	try(t, "mapped", nil, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.put("a", "one")
		on.cabinet.Forget()
		time.Sleep(interval)
		on.has(t, "a")
		looked(t, on, 2, 1)
		time.Sleep(interval)
		looked(t, on, 2, 2)
	})
}

func TestASyncOnDemand(t *testing.T) {
	try(t, "taken_over", nil, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		on.put("a", "one")
		on.cabinet.Slow(time.Minute)
		if err := on.Start(syncs.Delta); err != nil {
			t.Fatal(err)
		}
		time.Sleep(moment)
		looked(t, on, 1, 1)
		if refused, _ := problem.As(on.Start(syncs.Full)); refused == nil || refused.Class != problem.Conflict {
			t.Errorf("a second sync at a time: %v", refused)
		}
		time.Sleep(2 * time.Minute)
		on.has(t, "a")
		on.cabinet.Slow(0)
		if err := on.Start(syncs.Rights); err != nil {
			t.Fatal(err)
		}
		time.Sleep(moment)
		same(t, "calls", on.calls(), connectortest.Deliver+" a", connectortest.Share+" a")
	})
}

func TestPausesAfterAFaultOfTheSource(t *testing.T) {
	try(t, "mapped", func(on *bench, _ *syncs.Settings) { on.cabinet.Away(t, true) }, func(t *testing.T, on *bench) {
		time.Sleep(time.Hour)
		same(t, "pauses", on.gaps(connectortest.Own)[:6], time.Minute, 2*time.Minute, 4*time.Minute, 8*time.Minute,
			interval, interval)
		if health := on.Health(); health.State != syncs.Degraded || on.Fault() == nil {
			t.Errorf("health %+v, fault %v", health, on.Fault())
		}
		if stored := on.shelf.Calls(connectortest.SaveState); len(stored) > 0 {
			t.Errorf("a state was stored: %+v", stored)
		}
		on.cabinet.Away(t, false)
		time.Sleep(interval + moment)
		if health := on.Health(); health.State != syncs.Ready || on.Fault() != nil {
			t.Errorf("health %+v, fault %v", health, on.Fault())
		}
	})
}

func TestASourceThatIsNotForTheWorker(t *testing.T) {
	try(t, "row_owner", nil, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		for _, wrong := range []syncs.Source{
			{Standard: "graph", Mode: "mapped"}, {Standard: "files", Mode: "row_owner"},
		} {
			on.shelf.Change(func(source *syncs.Source) { source.Standard, source.Mode = wrong.Standard, wrong.Mode })
			time.Sleep(time.Minute)
			if on.Fault() == nil || on.Health().State != syncs.Degraded {
				t.Errorf("%+v: fault %v, health %+v", wrong, on.Fault(), on.Health())
			}
		}
		on.shelf.Fail(failing(connectortest.Own, "invalid.not_found"))
		time.Sleep(time.Minute)
		if fault := on.Fault(); fault == nil || !strings.Contains(fault.Error(), "no source") {
			t.Errorf("a worker without a source has the fault %v", fault)
		}
		looked(t, on, 0, 0)
	})
}

func TestNothingIsWrongWithAStoppedSource(t *testing.T) {
	stop := func(on *bench, _ *syncs.Settings) {
		on.shelf.Change(func(source *syncs.Source) { source.Stopped = true })
	}
	try(t, "mapped", stop, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		if health := on.Health(); health.State != syncs.Ready || on.Fault() != nil {
			t.Errorf("health %+v, fault %v", health, on.Fault())
		}
		on.shelf.Change(func(source *syncs.Source) { source.Stopped = false })
		time.Sleep(time.Minute)
		looked(t, on, 1, 0)
	})
}

func TestTheFirstSyncAndAnImpatientSourceShowInTheHealth(t *testing.T) {
	slow := func(on *bench, _ *syncs.Settings) {
		on.put("a", "one")
		on.cabinet.Slow(time.Minute)
	}
	try(t, "mapped", slow, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		if state := on.Health().State; state != syncs.Syncing {
			t.Errorf("state %s during the first sync", state)
		}
		time.Sleep(time.Minute)
		if health := on.Health(); health.State != syncs.Ready || !health.Synced.Equal(on.started) {
			t.Errorf("health %+v after the first sync", health)
		}
	})
	replace := func(_ *bench, settings *syncs.Settings) { settings.Adapter = &impatient{} }
	try(t, "mapped", replace, func(t *testing.T, on *bench) {
		time.Sleep(moment)
		if state := on.Health().State; state != syncs.Throttled {
			t.Errorf("state %s while the source wants to be left alone", state)
		}
		time.Sleep(time.Hour)
		if state := on.Health().State; state != syncs.Ready {
			t.Errorf("state %s afterwards", state)
		}
	})
}

// impatient is an empty source that asks once for a pause of half an hour.
type impatient struct {
	connector.Adapter

	once sync.Once
}

func (i *impatient) Changes(ctx context.Context, _ string, _ func(connector.Change) error) (string, error) {
	var err error
	i.once.Do(func() { err = connector.Wait(ctx, 30*time.Minute) })
	return "1", err
}
