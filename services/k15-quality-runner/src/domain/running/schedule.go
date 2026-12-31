// When runs begin by themselves.

package running

import "time"

// settling is how long nothing begins after the start of the unit. After an update of the platform the
// other units start as well, and their first minutes say nothing about the quality.
const settling = 10 * time.Minute

// Schedule says when a run is due.
type Schedule struct {
	// Nightly is the time of the day in UTC at which all test sets run.
	Nightly time.Duration
	// Platform is the version of the platform.
	Platform string
	// Begun is when the unit started.
	Begun time.Time
}

// Due reports whether a test set runs now, and why. The last run of the test set may be nil. A run that
// has failed counts like any other, so nobody tries again before the next night. A night in which the unit
// did not run is made up for.
func (s Schedule) Due(last *Run, now time.Time) (Reason, bool) {
	switch {
	case now.Before(s.Begun.Add(settling)):
		return "", false
	case last == nil:
		return Update, true
	case last.Platform != s.Platform && last.Started.Before(s.Begun):
		// Runs of another version that began later are those of a newer unit, which replaces this one.
		return Update, true
	case last.Started.Before(s.night(now)):
		return Nightly, true
	}
	return "", false
}

// night returns the last time at which all test sets were to run.
func (s Schedule) night(now time.Time) time.Time {
	latest := now.UTC().Truncate(24 * time.Hour).Add(s.Nightly)
	if latest.After(now) {
		return latest.Add(-24 * time.Hour)
	}
	return latest
}
