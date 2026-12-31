// Tests of what becomes of the times of a schedule.

package schedule_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/schedule"
)

func TestTimesArePlannedOnce(t *testing.T) {
	made := open(t, definition("*/5 * * * *", "UTC"))
	now := at(t, "2026-06-05 08:01")
	known := now
	var fires []time.Time
	for range 10 {
		plan := made.Plan(known, now)
		if len(plan.Missed) != 0 {
			t.Errorf("missed %q", write(plan.Missed))
		}
		fires = append(fires, plan.Fires...)
		known, now = schedule.Known(now), now.Add(90*time.Second)
	}
	if got := write(fires); !slices.Equal(got, []string{
		"2026-06-05 08:05", "2026-06-05 08:10", "2026-06-05 08:15", "2026-06-05 08:20",
	}) {
		t.Errorf("planned %q", got)
	}
}

func TestAfterAnOutage(t *testing.T) {
	// Somebody has planned until 08:00 and nobody has looked since.
	known := "2026-06-05 08:00"
	for _, test := range []struct {
		name          string
		change        func(made *schedule.Definition)
		now           string
		fires, missed []string
	}{
		{"nothing is made up for", func(*schedule.Definition) {}, "2026-06-05 10:35",
			[]string{}, []string{"2026-06-05 09:00", "2026-06-05 10:00"}},
		{"the latest one is", latestOne, "2026-06-05 10:35",
			[]string{"2026-06-05 10:00"}, []string{"2026-06-05 09:00"}},
		{"the latest one, and the next is near", latestOne, "2026-06-05 09:55",
			[]string{"2026-06-05 09:00", "2026-06-05 10:00"}, []string{}},
		{"the latest one is too old", func(made *schedule.Definition) {
			made.CatchUp, made.Lateness = schedule.LatestOne, wire.Duration(10*time.Minute)
		}, "2026-06-05 09:20", []string{}, []string{"2026-06-05 09:00"}},
		{"only those of a day are recorded", func(*schedule.Definition) {}, "2026-06-08 08:30",
			[]string{}, []string{"2026-06-07 09:00", "2026-06-08 08:00"}},
	} {
		plan := open(t, definition("0 * * * *", "UTC", test.change)).Plan(at(t, known), at(t, test.now))
		missed := write(plan.Missed)
		if len(missed) > 2 {
			missed = []string{missed[0], missed[len(missed)-1]}
		}
		if fires := write(plan.Fires); !slices.Equal(fires, test.fires) || !slices.Equal(missed, test.missed) {
			t.Errorf("%s: %q, and missed %q", test.name, fires, missed)
		}
	}
}

func TestAPauseIsNotMadeUpFor(t *testing.T) {
	paused, now := at(t, "2026-06-05 07:30"), at(t, "2026-06-05 10:20")
	made := open(t, definition("0 * * * *", "UTC"))
	if plan := made.Plan(made.Resume(paused, now), now); len(plan.Fires)+len(plan.Missed) != 0 {
		t.Errorf("%+v", plan)
	}
	made = open(t, definition("0 * * * *", "UTC", latestOne))
	plan := made.Plan(made.Resume(paused, now), now)
	if got := write(plan.Fires); !slices.Equal(got, []string{"2026-06-05 10:00"}) || len(plan.Missed) != 0 {
		t.Errorf("%q, and missed %q", got, write(plan.Missed))
	}
}

func TestStartsAreSpreadOverTheLeadTime(t *testing.T) {
	made, eight := open(t, definition("0 8 * * *", "UTC")), at(t, "2026-06-05 08:00")
	starts := map[time.Time]bool{}
	for range 500 {
		trigger := wire.NewID()
		start := made.Start(trigger, eight)
		if start.Before(eight.Add(-2*time.Minute)) || !start.Before(eight) || !made.Start(trigger, eight).Equal(start) {
			t.Fatalf("a session for eight starts at %s", start)
		}
		starts[start.Truncate(time.Second)] = true
	}
	if len(starts) < 100 {
		t.Errorf("500 sessions start in only %d different seconds", len(starts))
	}
	atOnce := open(t, definition("0 8 * * *", "UTC", func(made *schedule.Definition) { made.Lead = 0 }))
	if start := atOnce.Start(wire.NewID(), eight); !start.Equal(eight) {
		t.Errorf("without a lead time it starts at %s", start)
	}
}

func TestAFireCanBeTooLate(t *testing.T) {
	made, eight := open(t, definition("0 8 * * *", "UTC")), at(t, "2026-06-05 08:00")
	if made.IsLate(eight, eight.Add(time.Hour)) || !made.IsLate(eight, eight.Add(time.Hour+time.Second)) {
		t.Error("the limit is an hour")
	}
}
