// Package deletions has the rules for what goes, because others delete it or because its time is over
// (K12 LLD 3.5 and 3.6): what proves a deletion, and when the work of a night is due.
package deletions

import (
	"crypto/sha256"
	"encoding/binary"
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
	Erasure   = "erasure"
	Retention = "retention"
	Leaving   = "left"
)

const (
	// night is when the work of a night is due, after midnight UTC.
	night = 2 * time.Hour
	day   = 24 * time.Hour
	// patience is how long comparisons may fail until somebody has to look.
	patience = 2 * day
)

// Proof returns the entry about an object that goes from records. The same step has the same entry when
// it is repeated.
func Proof(cause string, object wire.ID, records []wire.ID) evidence.Entry {
	return proof(map[string]any{"cause": cause, "object": object, "records": len(records)}, records)
}

// Erased returns the entry about a step of an erasure that a person has asked for. It names the request
// and never the person. The store is the wrapped key of their personal store, or nil when there is none. Somebody can
// begin another store while the request goes on, and its end is a step of its own.
func Erased(request wire.ID, records []wire.ID, store []byte) evidence.Entry {
	return proof(map[string]any{
		"cause": Erasure, "request": request, "records": len(records), "personal_store": store != nil,
	}, records, store)
}

// Ended returns the entry about records whose time is over.
func Ended(records []wire.ID) evidence.Entry {
	return proof(map[string]any{"cause": Retention, "records": len(records)}, records)
}

// Left returns the entry about the personal store of somebody who has left. It names the process with
// which K18 destroys their ring, and never the person.
func Left(process wire.ID) evidence.Entry {
	return proof(map[string]any{"cause": Leaving, "request": process, "personal_store": true})
}

// kind is the type of every entry about a deletion.
const kind = "l.deletion"

// proof returns an entry whose key stands for its fields and for what is behind them. It stands for the version of
// the type as well: K13 refuses a repeat in another one, so a step that is repeated after an update can have a
// second entry, but is never refused.
func proof(fields map[string]any, behind ...any) evidence.Entry {
	version := 0
	if current, known := evidence.Types.EvidenceType(kind); known {
		version = current.Version
	}
	step := sha256.Sum256(fmt.Append(nil, kind, "@", version, " ", fields, behind))
	return evidence.Entry{Type: kind, Version: version, Key: hex.EncodeToString(step[:]), Fields: fields}
}

// Run returns the run to which the entry of a step belongs. It follows from the key and so from the step, and is the
// same for every attempt. As an ID it is a UUIDv7, but its time is zero, because it stands for no moment.
func Run(entry evidence.Entry) wire.ID {
	sum := sha256.Sum256([]byte("run/" + entry.Key))
	high, low := binary.BigEndian.Uint16(sum[:2])&0xfff, binary.BigEndian.Uint16(sum[2:4])&0x3fff
	return wire.ID(fmt.Sprintf("00000000-0000-7%03x-%04x-%x", high, 0x8000|low, sum[4:10]))
}

// Night returns when the work of a night was due the last time.
func Night(now time.Time) time.Time {
	last := now.UTC().Truncate(day).Add(night)
	if last.After(now) {
		return last.Add(-day)
	}
	return last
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
func (c Comparison) Due(now time.Time) bool { return c.Done.Before(Night(now)) }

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
