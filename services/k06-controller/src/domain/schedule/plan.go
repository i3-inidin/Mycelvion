// What becomes of the times of a schedule: when a session starts for one, and which are missed.

package schedule

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Ahead is how long before their time fires are planned. A change to a trigger counts from the next
	// time that has not begun.
	Ahead = 10 * time.Minute
	// remembered is how long after an outage a time that has passed is still recorded.
	remembered = 24 * time.Hour
)

// Plan says what becomes of the times that nobody has looked at yet.
type Plan struct {
	// Fires are times for which a session shall start.
	Fires []time.Time
	// Missed are times that have passed while nobody looked, and that are not made up for.
	Missed []time.Time
}

// Plan looks at the times after known, up to which somebody has looked before. The next look begins at
// Known(now).
func (s *Schedule) Plan(known, now time.Time) Plan {
	made := Plan{Fires: s.Between(latest(known, now), Known(now))}
	if !known.Before(now) {
		return made
	}
	made.Missed = s.Between(latest(known, now.Add(-max(remembered, time.Duration(s.Lateness)))), now)
	if last := len(made.Missed) - 1; last >= 0 && s.catchesUp(made.Missed[last], now) {
		made.Fires = slices.Insert(made.Fires, 0, made.Missed[last])
		made.Missed = made.Missed[:last]
	}
	return made
}

// Known returns up to when a look at a moment has planned the fires.
func Known(now time.Time) time.Time {
	return now.Add(Ahead)
}

// Resume returns from when on a trigger looks at its times after a pause. The times in the pause do not
// count, except the last one if the schedule makes up for it.
func (s *Schedule) Resume(paused, now time.Time) time.Time {
	passed := s.Between(latest(paused, now.Add(-time.Duration(s.Lateness))), now)
	if last := len(passed) - 1; last >= 0 && s.catchesUp(passed[last], now) {
		return passed[last].Add(-time.Second)
	}
	return now
}

// catchesUp reports whether a session starts for a time that has passed while nobody looked.
func (s *Schedule) catchesUp(at, now time.Time) bool {
	return s.CatchUp == LatestOne && !s.IsLate(at, now)
}

// IsLate reports whether it is too late to start a session for a time.
func (s *Schedule) IsLate(at, now time.Time) bool {
	return now.After(at.Add(time.Duration(s.Lateness)))
}

// Start returns when the session for a time starts: within the lead time before it. Every trigger has its
// own place there, so that not all of the many that want something at eight start in the same second.
func (s *Schedule) Start(trigger wire.ID, at time.Time) time.Time {
	lead := min(time.Duration(s.Lead), Ahead)
	if lead < time.Millisecond {
		return at
	}
	sum := sha256.Sum256([]byte(trigger))
	places := lead.Milliseconds()
	place := int64(binary.BigEndian.Uint32(sum[:4])) % places
	return at.Add(-lead + time.Duration(place)*time.Millisecond)
}

// latest returns the later one of two moments.
func latest(one, other time.Time) time.Time {
	if one.After(other) {
		return one
	}
	return other
}
