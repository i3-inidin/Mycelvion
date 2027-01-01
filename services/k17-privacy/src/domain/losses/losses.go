// Package losses has the rules by which K17 compares its database with its own entries in the evidence chain (K17
// LLD 3.6). A database that came back from a backup lacks what was decided since. It knows no database and no other
// component.
package losses

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

var (
	// ErrNotCompared is returned as long as nobody knows what the database lacks.
	ErrNotCompared = errors.New("the database was not compared with the evidence chain yet")
	// ErrHolds is returned when the database lacks legal holds. Nobody can say then whose data has to stay.
	ErrHolds = errors.New("the database lacks legal holds that are in force by the evidence chain")
)

const (
	// LegalHold is the kind of a loss that is a legal hold in force. As long as one is lacking nothing is erased.
	LegalHold = "legal_hold"
	// ProposedHold is that of a legal hold which nobody had confirmed yet, so it kept nothing. Every other kind is
	// that of a request.
	ProposedHold = "proposed_hold"
)

// MadeUpBy returns the kinds of losses that a request can make up for although K02 has erased the person. Only an
// erasure can: K02 comes first in it, so one that the database lacks can have stopped before the others had erased.
func MadeUpBy(kind requests.Kind) []string {
	if kind != requests.Erasure {
		return nil
	}
	return []string{string(kind)}
}

// MadeUpByHold returns those that a new legal hold can make up for. A hold that does not name K02 goes on keeping what
// the other holders have when K02 has erased the person.
func MadeUpByHold() []string { return []string{LegalHold, ProposedHold} }

const (
	// overlap is read again in every comparison, because the clock of K17 is not that of the evidence chain.
	overlap = 24 * time.Hour
	// tolerance is how far ahead of the clock the time of the last comparison may be.
	tolerance = time.Minute
	// margin keeps apart what has just gone at the end of retention and what is missing.
	margin = 24 * time.Hour
)

// Since returns the time from which on a comparison has to read entries. Before is when the last one began: nil if
// there was none. One that lies ahead says nothing, because a clock was wrong.
func Since(before *time.Time, now time.Time) time.Time {
	if before == nil || before.After(now.Add(tolerance)) {
		return time.Unix(0, 0)
	}
	return before.Add(-overlap)
}

// Origin is where an entry stands and who has caused it.
type Origin struct {
	At    time.Time
	Area  wire.Area
	By    wire.Pseudonym
	Entry wire.EvidenceRef
}

// canBeGone says whether something that ended then may have gone at the end of retention. Over is the time before which
// that is so; the zero origin is no end.
func (o Origin) canBeGone(over time.Time) bool {
	return !o.At.IsZero() && o.At.Before(over.Add(margin))
}

// Loss is a request or a legal hold that the database lacks.
type Loss struct {
	ID   wire.ID
	Kind string
	Area wire.Area
}

// Refusal is a request that the controller has refused.
type Refusal struct {
	ID wire.ID
	Origin
}

// Hold is a legal hold that is in force. Confirmed is empty when the second person confirmed it before the time from
// which on the entries were read.
type Hold struct {
	Loss
	Confirmed Origin
}

// request is what the entries say about a request.
type request struct {
	kind                      requests.Kind
	opened, refused, complete Origin
}

// hold is what they say about a legal hold.
type hold struct {
	last      holds.Change
	area      wire.Area
	confirmed Origin
}

// Said is what the evidence chain says about requests and legal holds. The entries come in their order.
type Said struct {
	requests map[wire.ID]*request
	holds    map[wire.ID]*hold
}

// Request takes an entry about a request.
func (s *Said) Request(id wire.ID, kind requests.Kind, change requests.Change, origin Origin) {
	if s.requests == nil {
		s.requests = map[wire.ID]*request{}
	}
	found := s.requests[id]
	if found == nil {
		found = &request{kind: kind}
		s.requests[id] = found
	}
	switch change {
	case requests.WasOpened:
		found.opened = origin
	case requests.WasRejected:
		found.refused = origin
	case requests.WasCompleted:
		found.complete = origin
	}
}

// Hold takes an entry about a legal hold.
func (s *Said) Hold(id wire.ID, change holds.Change, origin Origin) {
	if s.holds == nil {
		s.holds = map[wire.ID]*hold{}
	}
	found := s.holds[id]
	if found == nil {
		found = &hold{area: origin.Area}
		s.holds[id] = found
	}
	found.last = change
	if change == holds.Confirmation {
		found.confirmed = origin
	}
}

// Refused returns every request that the controller has refused, in the order of their identifiers.
func (s *Said) Refused() (found []Refusal) {
	for _, id := range slices.Sorted(maps.Keys(s.requests)) {
		if each := s.requests[id]; !each.refused.At.IsZero() {
			found = append(found, Refusal{ID: id, Origin: each.refused})
		}
	}
	return found
}

// RefusedErasures returns every erasure that the controller has refused and that has to be in the database, because it
// cannot have gone at the end of retention yet.
func (s *Said) RefusedErasures(over time.Time) (found []Loss) {
	for _, id := range slices.Sorted(maps.Keys(s.requests)) {
		each := s.requests[id]
		if each.kind == requests.Erasure && !each.refused.At.IsZero() && !each.refused.canBeGone(over) {
			found = append(found, Loss{ID: id, Kind: string(each.kind), Area: each.refused.Area})
		}
	}
	return found
}

// Opened returns every request that was opened and has to be in the database: not a refused one, which leaves
// nothing to do, and not one that was complete before the given time, because it may have gone at the end of
// retention.
func (s *Said) Opened(over time.Time) (found []Loss) {
	for _, id := range slices.Sorted(maps.Keys(s.requests)) {
		each := s.requests[id]
		if each.opened.At.IsZero() || !each.refused.At.IsZero() || each.complete.canBeGone(over) {
			continue
		}
		found = append(found, Loss{ID: id, Kind: string(each.kind), Area: each.opened.Area})
	}
	return found
}

// InForce returns every legal hold that keeps data.
func (s *Said) InForce() (found []Hold) {
	for _, id := range slices.Sorted(maps.Keys(s.holds)) {
		each := s.holds[id]
		switch each.last {
		case holds.Confirmation, holds.ReleaseProposal, holds.ReleaseRejection:
			found = append(found, Hold{
				Loss: Loss{ID: id, Kind: LegalHold, Area: each.area}, Confirmed: each.confirmed,
			})
		}
	}
	return found
}

// Proposed returns every legal hold that waits for the second person.
func (s *Said) Proposed() (found []Loss) {
	for _, id := range slices.Sorted(maps.Keys(s.holds)) {
		if each := s.holds[id]; each.last == holds.Proposal {
			found = append(found, Loss{ID: id, Kind: ProposedHold, Area: each.area})
		}
	}
	return found
}

// Count is how many losses of a kind there are, and when K17 has found the last of them.
type Count struct {
	Kind   string
	Number int
	Last   time.Time
}

// Notice says what the database lacks; it is empty if that is nothing. It has the time that an administrator has to
// name when everything is dealt with.
func Notice(counts []Count) string {
	if len(counts) == 0 {
		return ""
	}
	numbers := map[string]int{}
	for _, each := range counts {
		switch each.Kind {
		case string(requests.Erasure), LegalHold, ProposedHold:
			numbers[each.Kind] += each.Number
		default:
			numbers[""] += each.Number
		}
	}
	var said []string
	for _, each := range []struct{ kind, text string }{
		{string(requests.Erasure), "erasures"}, {LegalHold, "legal holds"},
		{ProposedHold, "proposed legal holds"}, {"", "other requests"},
	} {
		if numbers[each.kind] > 0 {
			said = append(said, fmt.Sprintf("%s: %d", each.text, numbers[each.kind]))
		}
	}
	last := slices.MaxFunc(counts, func(a, b Count) int { return a.Last.Compare(b.Last) })
	return fmt.Sprintf("the database lacks what the evidence chain has: %s, the last found at %s",
		strings.Join(said, ", "), wire.At(last.Last))
}
