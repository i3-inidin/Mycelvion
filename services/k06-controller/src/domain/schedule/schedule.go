// Package schedule says when a trigger fires: the times of a cron expression in a time zone, what happens
// with local times that do not exist or exist twice, and with times that have passed (K06 LLD 5.1).
package schedule

import (
	"fmt"
	"slices"
	"time"
	_ "time/tzdata" // the image of the unit has no time zones of its own

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// shortestPause is how close two times of a schedule may be (K06 LLD 5).
	shortestPause = 5 * time.Minute
	// searched is how far Next looks. The rarest day of the calendar, a 29 February, can be eight years
	// away.
	searched = 9 * 366
	// near is enough to be on either side of a change of the clocks, whatever the zone.
	near = 24 * time.Hour
)

// Gap says what happens with a local time that does not exist, on the day the clocks go forward.
type Gap string

// Overlap says what happens with a local time that exists twice, on the day the clocks go back.
type Overlap string

// CatchUp says what happens with times that have passed while nobody looked, or in a pause.
type CatchUp string

// The values of the contract.
const (
	NextValid Gap     = "next_valid"
	SkipGap   Gap     = "skip"
	First     Overlap = "first"
	Both      Overlap = "both"
	Skip      CatchUp = "skip"
	LatestOne CatchUp = "latest_one"
)

// Definition is a schedule in the form of the contract (Schedule of k06.runtime.v1).
type Definition struct {
	Cron     string        `json:"cron"`
	Zone     string        `json:"time_zone"`
	Lead     wire.Duration `json:"lead_time"`
	Lateness wire.Duration `json:"max_lateness"`
	Gap      Gap           `json:"dst_gap"`
	Overlap  Overlap       `json:"dst_overlap"`
	CatchUp  CatchUp       `json:"catch_up"`
}

// Schedule has the times of a definition.
type Schedule struct {
	Definition

	cron Cron
	zone *time.Location
}

// New reads a definition. The error is ErrInvalid when it cannot be read, when its times are too close
// together, or when it has none.
func New(definition Definition) (*Schedule, error) {
	cron, err := ParseCron(definition.Cron)
	if err != nil {
		return nil, err
	}
	zone, err := time.LoadLocation(definition.Zone)
	if err != nil || definition.Zone == "" || definition.Zone == time.Local.String() {
		return nil, fmt.Errorf("%w: %.64q is no time zone", ErrInvalid, definition.Zone)
	}
	if cron.pause() < shortestPause {
		return nil, fmt.Errorf("%w: its times are less than %s apart", ErrInvalid, wire.Duration(shortestPause))
	}
	made := &Schedule{Definition: definition, cron: cron, zone: zone}
	if _, found := made.Next(time.Now()); !found {
		return nil, fmt.Errorf("%w: no day of the calendar matches", ErrInvalid)
	}
	return made, nil
}

// Next returns the first time after a moment; false when there is none.
func (s *Schedule) Next(after time.Time) (time.Time, bool) {
	day := s.dayOf(after).AddDate(0, 0, -1)
	for range searched {
		for _, at := range s.on(day) {
			if at.After(after) {
				return at, true
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}, false
}

// Between returns the times after one moment up to another one, in their order.
func (s *Schedule) Between(after, until time.Time) []time.Time {
	var all []time.Time
	for day := s.dayOf(after).AddDate(0, 0, -1); !day.After(s.dayOf(until)); day = day.AddDate(0, 0, 1) {
		for _, at := range s.on(day) {
			if at.After(after) && !at.After(until) {
				all = append(all, at)
			}
		}
	}
	// A time that does not exist can become the same as the one after it.
	slices.SortFunc(all, time.Time.Compare)
	return slices.CompactFunc(all, time.Time.Equal)
}

// dayOf returns the day of the calendar on which a moment lies in the zone, as midnight in UTC.
func (s *Schedule) dayOf(moment time.Time) time.Time {
	year, month, day := moment.In(s.zone).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// on returns the times of a day of the calendar, in their order.
func (s *Schedule) on(day time.Time) []time.Time {
	if !s.cron.isOn(day) {
		return nil
	}
	var all []time.Time
	for _, minute := range s.cron.times() {
		all = append(all, s.instants(day.Add(time.Duration(minute)*time.Minute))...)
	}
	slices.SortFunc(all, time.Time.Compare)
	return all
}

// instants returns when a local time is, which is given as if it were UTC: once, twice when the clocks go
// back over it, or never when they go forward over it.
func (s *Schedule) instants(local time.Time) []time.Time {
	var found []time.Time
	for _, side := range []time.Duration{-near, near} {
		offset := s.offset(local.Add(side))
		at := local.Add(-offset)
		if s.offset(at) == offset && !slices.ContainsFunc(found, at.Equal) {
			found = append(found, at)
		}
	}
	switch {
	case len(found) == 0 && s.Gap == NextValid:
		// With the offset from before the change, the time lies just after it.
		change, _ := local.Add(-s.offset(local.Add(-near))).In(s.zone).ZoneBounds()
		return []time.Time{change.UTC()}
	case len(found) == 2 && s.Overlap == First:
		return found[:1]
	}
	return found
}

// offset returns how far the clocks of the zone are ahead of UTC at a moment.
func (s *Schedule) offset(moment time.Time) time.Duration {
	_, seconds := moment.In(s.zone).Zone()
	return time.Duration(seconds) * time.Second
}
