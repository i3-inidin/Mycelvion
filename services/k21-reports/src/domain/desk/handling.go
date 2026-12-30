// Reading and handling incidents (K21 LLD 2.4).

package desk

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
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

// Matter is what K03 has to know about an incident to decide who may read or handle it.
type Matter struct {
	ID     wire.ID
	Area   wire.Area
	Owners []wire.Pseudonym
}

// matter describes an incident for a question about a person. One without an area belongs to the platform;
// it is decided with the person's own area.
func (p Person) matter(incident incidents.Incident) Matter {
	return Matter{ID: incident.ID, Area: cmp.Or(incident.Area, p.Area), Owners: incident.Owners}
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
	page := filter.Limit
	filter.Area, filter.Limit = by.Area, candidates
	found := []incidents.Incident{}
	for {
		batch, err := d.records.Incidents(ctx, filter)
		if err != nil || len(batch) == 0 {
			return found, err
		}
		about := make([]Matter, len(batch))
		for index, each := range batch {
			about[index] = by.matter(each)
		}
		readable, err := d.access.Readable(ctx, about)
		if err != nil {
			return nil, err
		}
		for index, each := range batch {
			if readable[index] {
				found = append(found, each)
			}
		}
		if len(found) >= page {
			return found[:page], nil
		}
		if len(batch) < candidates {
			return found, nil
		}
		filter.After = batch[len(batch)-1].ID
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
		if err := d.readable(ctx, by.matter(found.Incident)); err != nil {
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
	about := by.matter(*current)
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
