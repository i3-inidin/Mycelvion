// Package periods says when the periods of budgets and limits begin and end: by the calendar of the
// installation's time zone, whatever its clock does (K16 LLD 3.3).
package periods

import (
	"fmt"
	"time"
	_ "time/tzdata" // the image of the unit has no time zones of its own
)

// Length is the length of a period.
type Length string

// The lengths of k16.budget.v1. Only limits have periods of an hour.
const (
	Hour  Length = "hour"
	Day   Length = "day"
	Week  Length = "week"
	Month Length = "month"
)

// Period is a span of time from its start until just before its end.
type Period struct{ Start, End time.Time }

// Calendar is the calendar of a time zone.
type Calendar struct{ zone *time.Location }

// In returns the calendar of a time zone, e.g. Europe/Tallinn.
func In(zone string) (Calendar, error) {
	found, err := time.LoadLocation(zone)
	if err != nil {
		return Calendar{}, fmt.Errorf("time zone: %w", err)
	}
	return Calendar{found}, nil
}

// At returns the period of a length that a moment lies in.
func (c Calendar) At(length Length, moment time.Time) Period {
	local := moment.In(c.zone)
	year, month, day := local.Date()
	switch length {
	case Hour:
		return hour(local)
	case Day:
		return Period{c.begin(year, month, day), c.begin(year, month, day+1)}
	case Week:
		monday := day - (int(local.Weekday())+6)%7
		return Period{c.begin(year, month, monday), c.begin(year, month, monday+7)}
	default:
		return Period{c.begin(year, month, 1), c.begin(year, month+1, 1)}
	}
}

// hour returns the hour on the clock. When the clock is set back, the hour that comes twice is two
// periods.
func hour(local time.Time) Period {
	past := time.Duration(local.Minute())*time.Minute + time.Duration(local.Second())*time.Second +
		time.Duration(local.Nanosecond())
	found := Period{local.Add(-past), local.Add(time.Hour - past)}
	from, until := local.ZoneBounds()
	if from.After(found.Start) {
		found.Start = from
	}
	if !until.IsZero() && until.Before(found.End) {
		found.End = until
	}
	return Period{found.Start.UTC(), found.End.UTC()}
}

// begin returns the first moment of a day. That is midnight, unless the clock is changed just then;
// time.Date does not say which moment it means in that case.
func (c Calendar) begin(year int, month time.Month, day int) time.Time {
	noon := time.Date(year, month, day, 12, 0, 0, 0, c.zone)
	start := midnight(noon, noon)
	changed, _ := noon.ZoneBounds()
	if changed.After(start) {
		// The clock was changed between midnight and noon, so midnight was still on the old time. When
		// the clock went past midnight, the day begins with the change.
		if start = midnight(noon, changed.Add(-time.Nanosecond)); start.After(changed) {
			start = changed
		}
	}
	return start.UTC()
}

// midnight returns the midnight before a noon on the time that is in force at a moment.
func midnight(noon, moment time.Time) time.Time {
	year, month, day := noon.Date()
	_, offset := moment.Zone()
	return time.Date(year, month, day, 0, 0, 0, 0, time.FixedZone("", offset))
}
