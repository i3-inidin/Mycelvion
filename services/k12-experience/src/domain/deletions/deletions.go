// Package deletions has the rules for following what others delete (K12 LLD 3.5): what proves a
// deletion, and when to compare with the deletion log of K09.
package deletions

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Why something goes, as the evidence chain has it.
const (
	Original  = "original_deleted"
	Statement = "statement_invalidated"
)

const (
	// night is when the comparison is due, after midnight UTC.
	night = 2 * time.Hour
	day   = 24 * time.Hour
	// patience is how long comparisons may fail until somebody has to look.
	patience = 2 * day
)

// Proof returns the entry about an object that goes from records. The same step has the same entry when
// it is repeated.
func Proof(cause string, object wire.ID, records []wire.ID) evidence.Entry {
	step := sha256.Sum256(fmt.Append(nil, cause, object, records))
	return evidence.Entry{Type: "l.deletion", Key: hex.EncodeToString(step[:]), Fields: map[string]any{
		"cause": cause, "object": object, "records": len(records),
	}}
}

// Comparison is how far K12 has followed the deletion log of K09.
type Comparison struct {
	// Previous and Latest are the numbers of the last deletion in the log, at the comparison before the
	// last one and at the last one.
	Previous, Latest int64
	// Done is when the last comparison ended, or when K12 began to follow the log.
	Done time.Time
}

// Due reports whether a night has come since the last comparison.
func (c Comparison) Due(now time.Time) bool {
	last := now.UTC().Truncate(day).Add(night)
	if last.After(now) {
		last = last.Add(-day)
	}
	return c.Done.Before(last)
}

// Late reports whether comparisons have failed for so long that somebody has to look.
func (c Comparison) Late(now time.Time) bool {
	return now.Sub(c.Done) > patience
}

// From returns the number after which everything is applied again, when the log ends with the given one:
// all since the comparison before the last one, for records that came after the deletion of an original.
// A log that has become shorter was restored, and then all of it counts.
func (c Comparison) From(last int64) int64 {
	if last < c.Latest {
		return 0
	}
	return c.Previous
}

// Next returns how far K12 is after a comparison up to the last deletion in the log.
func (c Comparison) Next(last int64, now time.Time) Comparison {
	return Comparison{Previous: min(c.Latest, last), Latest: last, Done: now}
}
