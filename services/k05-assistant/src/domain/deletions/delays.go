// The answers that could not be changed, and when each of them is tried again.

package deletions

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// again is the pause before an answer that could not be changed is tried again for the first time. It doubles
	// each time, up to longest.
	again   = time.Minute
	longest = time.Hour
)

// ErrBusy says that somebody else has an answer now: another instance changes it, or its conversation is being
// deleted. That is no defect, and it does not say what becomes of the answer.
var ErrBusy = errors.New("somebody else has this answer")

// delay is an answer that could not be changed.
type delay struct {
	which Quoting
	// due is when it is tried again, and pause the time from the last failure until then. seen is the round in
	// which the answer was there for the last time.
	due, seen time.Time
	pause     time.Duration
	cause     error
}

// delays are the answers that could not be changed, each with a pause of its own.
type delays map[wire.ID]delay

// note keeps what came of an attempt in the round that began at a time.
func (d delays) note(which Quoting, begun time.Time, err error) {
	if err == nil {
		delete(d, which.Answer)
		return
	}
	next := delay{which: which, due: begun.Add(again), seen: begun, pause: d[which.Answer].pause, cause: err}
	if !errors.Is(err, ErrBusy) {
		next.pause = min(max(again, 2*next.pause), longest)
		next.due = begun.Add(next.pause)
	}
	d[which.Answer] = next
}

// skip reports whether an answer has to wait for a later round, and notes that it is still there.
func (d delays) skip(answer wire.ID, begun time.Time) bool {
	found, planned := d[answer]
	if !planned || !begun.Before(found.due) {
		return false
	}
	found.seen = begun
	d[answer] = found
	return true
}

// due returns the answers whose pause is over, in the order of their IDs.
func (d delays) due(now time.Time) []Quoting {
	var found []Quoting
	for _, answer := range slices.Sorted(maps.Keys(d)) {
		if !now.Before(d[answer].due) {
			found = append(found, d[answer].which)
		}
	}
	return found
}

// forget drops the answers that were not there any more in a round that has seen all of them.
func (d delays) forget(begun time.Time) {
	maps.DeleteFunc(d, func(_ wire.ID, each delay) bool { return each.seen.Before(begun) })
}

// fault says how many answers cannot be changed and why it is so with the first one, or nil. An answer that only
// somebody else has does not count.
func (d delays) fault() error {
	var first error
	failed := 0
	for _, answer := range slices.Sorted(maps.Keys(d)) {
		if cause := d[answer].cause; !errors.Is(cause, ErrBusy) {
			if failed++; first == nil {
				first = cause
			}
		}
	}
	if first == nil {
		return nil
	}
	return fmt.Errorf("%d kept answers cannot be changed, the first one because of this: %w", failed, first)
}
