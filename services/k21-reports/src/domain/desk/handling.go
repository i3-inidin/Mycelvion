// Reading and handling incidents (K21 LLD 2.4).

package desk

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	// candidates is the number of incidents about which K03 is asked at once when somebody reads a list.
	candidates = 500
	// newestSignals is the number of signals that an incident is shown with.
	newestSignals = 200
)

// Person is somebody behind a call.
type Person struct {
	ID   wire.Pseudonym
	Area wire.Area
}

// Matter is what K03 has to know about an incident or an obligation to decide who may read or handle it.
type Matter struct {
	ID     wire.ID
	Area   wire.Area
	Owners []wire.Pseudonym
}

// matter describes an incident or an obligation for a question about a person. One without an area belongs
// to the platform; it is decided with the person's own area.
func (p Person) matter(id wire.ID, area wire.Area, owners []wire.Pseudonym) Matter {
	return Matter{ID: id, Area: cmp.Or(area, p.Area), Owners: owners}
}

// Filter chooses incidents for a list. What is empty lets everything through.
type Filter struct {
	State    incidents.State
	Severity rules.Severity
	Kind     signals.Kind
	Agent    wire.Pseudonym
	Tool     string
	// Area is that of the person who reads; incidents of the platform have none and count as well.
	Area wire.Area
	// After is the last incident of the page before.
	After wire.ID
	Limit int
}

// Detail is an incident with its newest signals.
type Detail struct {
	Incident incidents.Incident `json:"incident"`
	Signals  []signals.Signal   `json:"signals"`
}

// Incidents returns a page of the incidents that a person may read, the newest first.
func (d *Desk) Incidents(ctx context.Context, by Person, filter Filter) ([]incidents.Incident, error) {
	limit := filter.Limit
	filter.Area, filter.Limit = by.Area, candidates
	about := func(each incidents.Incident) Matter { return by.matter(each.ID, each.Area, each.Owners) }
	return visible(ctx, d.access, limit, about, func(last *incidents.Incident) ([]incidents.Incident, error) {
		if last != nil {
			filter.After = last.ID
		}
		return d.records.Incidents(ctx, filter)
	})
}

// visible returns the first of what the person behind the call may read. The function next returns the page
// after the last one of the page before, and the first page for nil.
func visible[T any](
	ctx context.Context, access Access, limit int, about func(T) Matter, next func(last *T) ([]T, error),
) ([]T, error) {
	found := []T{}
	var last *T
	for {
		batch, err := next(last)
		if err != nil || len(batch) == 0 {
			return found, err
		}
		matters := make([]Matter, len(batch))
		for index, each := range batch {
			matters[index] = about(each)
		}
		readable, err := access.Readable(ctx, matters)
		if err != nil {
			return nil, err
		}
		for index, each := range batch {
			if readable[index] {
				found = append(found, each)
			}
		}
		if len(found) >= limit {
			return found[:limit], nil
		}
		if len(batch) < candidates {
			return found, nil
		}
		last = &batch[len(batch)-1]
	}
}

// Incident returns an incident with its newest signals to a person who may read it, or to a component on
// its own account, for which by is nil. What people wrote is only for people.
func (d *Desk) Incident(ctx context.Context, by *Person, id wire.ID) (Detail, error) {
	found, err := d.records.Incident(ctx, id, newestSignals)
	if err != nil {
		return Detail{}, err
	}
	if found == nil {
		return Detail{}, unknown()
	}
	if by != nil {
		about := by.matter(id, found.Incident.Area, found.Incident.Owners)
		if err := d.readable(ctx, about); err != nil {
			return Detail{}, err
		}
	}
	for index := range found.Signals {
		found.Signals[index].Area = "" // that of the incident counts
		if by == nil {
			found.Signals[index].Description = ""
		}
	}
	return *found, nil
}

// Handle acknowledges or closes an incident for a person who may do that.
func (d *Desk) Handle(
	ctx context.Context, book Book, by Person, id wire.ID, wanted incidents.Handling,
) (incidents.Incident, error) {
	current, err := d.managed(ctx, book, by, id)
	if err != nil {
		return incidents.Incident{}, err
	}
	next, change, allowed := current.Handle(wanted, time.Now())
	if !allowed {
		return incidents.Incident{}, &Refusal{Reason: WrongState, Detail: "the incident is " + string(current.State)}
	}
	author := by.ID
	if next.Note == "" {
		author = ""
	}
	if err := book.Author(ctx, next.ID, author); err != nil {
		return incidents.Incident{}, err
	}
	if err := book.Meet(ctx, obligations.AcknowledgeIncident, string(next.ID)); err != nil {
		return incidents.Incident{}, err
	}
	return book.Prove(ctx, next, change)
}

// managed returns an incident for a change by a person who may handle it. Nothing else changes it until
// the change ends.
func (d *Desk) managed(ctx context.Context, book Book, by Person, id wire.ID) (*incidents.Incident, error) {
	current, err := book.Hold(ctx, id)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, unknown()
	}
	about := by.matter(id, current.Area, current.Owners)
	refused := d.access.Require(ctx, Manage, about)
	if _, denied := errors.AsType[*Denial](refused); denied {
		// Somebody who may not even read it does not learn that it exists.
		if err := d.readable(ctx, about); err != nil {
			return nil, err
		}
	}
	return current, refused
}

// readable returns nil when the person may read an incident. A denial looks as if there was none.
func (d *Desk) readable(ctx context.Context, about Matter) error {
	err := d.access.Require(ctx, Read, about)
	if _, denied := errors.AsType[*Denial](err); denied {
		return unknown()
	}
	return err
}

// unknown returns the refusal for an incident that does not exist, or that the caller may not know of.
func unknown() error { return &Refusal{Reason: NotFound, Detail: "there is no such incident"} }
