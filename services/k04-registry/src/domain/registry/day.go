// Days: admissions end with a day, not at a moment (K04 LLD 3).

package registry

import (
	"fmt"
	"time"
)

// Day is a calendar day in UTC.
type Day struct{ start time.Time }

// DayOf returns the day of a moment.
func DayOf(moment time.Time) Day {
	return Day{moment.UTC().Truncate(24 * time.Hour)}
}

// IsZero says that nobody has named a day.
func (d Day) IsZero() bool { return d.start.IsZero() }

// End returns the first moment after the day.
func (d Day) End() time.Time { return d.start.AddDate(0, 0, 1) }

// After says whether a day comes after another one.
func (d Day) After(other Day) bool { return d.start.After(other.start) }

// plus returns the same day some months later, or the last one of that month when it is shorter.
func (d Day) plus(months int) Day {
	year, month, day := d.start.Date()
	last := time.Date(year, month+time.Month(months)+1, 0, 0, 0, 0, 0, time.UTC)
	return Day{last.AddDate(0, 0, min(day-last.Day(), 0))}
}

// String returns the day as 2006-01-02.
func (d Day) String() string { return d.start.Format(time.DateOnly) }

// MarshalText implements encoding.TextMarshaler.
func (d Day) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Day) UnmarshalText(text []byte) error {
	start, err := time.Parse(time.DateOnly, string(text))
	if err != nil {
		return fmt.Errorf("%.40q is not a day", text)
	}
	d.start = start
	return nil
}
