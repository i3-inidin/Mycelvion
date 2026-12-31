// Work: what has to be done after a change, and who does it (K09 LLD 3.1 and 3.4).

package knowledge

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Work is something that has to be done for an object or a statement after a change.
type Work string

// The kinds of work.
const (
	// Derive makes text and passages of a revision.
	Derive Work = "derive"
	// Embed gives the passages of a revision their vectors.
	Embed Work = "embed"
	// Publish puts a statement into both indexes.
	Publish Work = "publish"
	// Remove takes a deleted object out of every store, and a statement that has ended out of the indexes.
	Remove Work = "remove"
)

// Works are all kinds of work. Each has workers of its own, so that what one of them waits for does not hold
// up the others.
var Works = []Work{Derive, Embed, Publish, Remove}

// Job is work that a worker has taken on. Its ticket is only good until the work is given to somebody
// else or is no longer needed.
type Job struct {
	Work Work
	// Object is the object or the statement.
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
	// Refused is the choice under which no model was allowed to make the vectors, and empty for every other
	// reason. After a change of the choice somebody may try again at once.
	Refused Choice
}

// Choice is which models K10 lets K09 use, as far as K09 has heard: not which ones they are, only whether
// something has changed.
type Choice struct {
	// Change is the number of the last change, from 1 on.
	Change int64
	// Settled says that everybody decides by the last change by now.
	Settled bool
}

// WorkSelection chooses some of the work that was given up: all that has what is named here.
type WorkSelection struct {
	Work   Work    `json:"kind"`
	Source wire.ID `json:"source"`
	Reason string  `json:"reason"`
}

// GivenUp is work that nobody tries again until somebody orders it, as far as it has all this in common.
type GivenUp struct {
	Work Work `json:"kind"`
	// Source is that of the items, and Space that of the statements.
	Source wire.ID `json:"source,omitzero"`
	Space  string  `json:"space,omitzero"`
	Reason string  `json:"reason"`
	Count  int     `json:"count"`
}

// Pending says how much work of a kind is left.
type Pending struct {
	Waiting int
	// Refused is the work that waits for a change of the choice of models.
	Refused int
	GivenUp int
}
