// Work: what has to be done after a change, and who does it (K09 LLD 3.1 and 3.4).

package knowledge

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Work is something that has to be done for an object after a change.
type Work string

// The kinds of work.
const (
	// Derive makes text and passages of a revision.
	Derive Work = "derive"
	// Remove takes a deleted object out of every store.
	Remove Work = "remove"
)

// Works are all kinds of work.
var Works = []Work{Derive, Remove}

// Job is work that a worker has taken on. Its ticket is only good until the work is given to somebody
// else or is no longer needed.
type Job struct {
	Work     Work
	Object   wire.ID
	Revision int
	// Attempt is the number of the attempts, this one included.
	Attempt int
	Ticket  int64
}

// Setback says what becomes of work that failed.
type Setback struct {
	// Failure is the code of the error.
	Failure string
	// Pause is the time until somebody may try again.
	Pause time.Duration
	// Excused says that the attempt does not count, because something that the unit needs was away.
	Excused bool
	// Final says that nobody tries again. The work stays, so that an administrator sees it.
	Final bool
}

// Pending says how much work of a kind is left.
type Pending struct {
	Waiting int
	GivenUp int
}
