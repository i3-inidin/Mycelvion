// Registering, changing and reading entries (K04 LLD 2, 3 and 3.4).

package registry

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// candidates is the number of entries about which K03 is asked at once when somebody reads a list.
const candidates = 500

// Filter chooses entries for a list. What is empty lets everything through.
type Filter struct {
	Kind    Kind
	Subject string
	Areas   []wire.Area
	Owner   wire.Pseudonym
	// After is the last entry of the page before.
	After wire.ID
	Limit int
}

// Register adds an entry. Nothing of it can run until a version is admitted.
func (r *Registry) Register(ctx context.Context, book Book, by Person, wanted NewEntry) (Entry, error) {
	if err := r.enabled(wanted.Kind); err != nil {
		return Entry{}, err
	}
	entry, err := wanted.entry()
	if err != nil {
		return Entry{}, err
	}
	if err := r.checkPurpose(ctx, entry); err != nil {
		return Entry{}, err
	}
	if err := r.access.Require(ctx, Manage, entry, by.place(entry)); err != nil {
		return Entry{}, err
	}
	return entry, book.SaveEntry(ctx, Registered, entry)
}

// Change changes or retires an entry. What was asked for already is no change. A retired entry stays
// as it is.
func (r *Registry) Change(
	ctx context.Context, book Book, by Person, id wire.ID, wanted EntryChange,
) (Entry, error) {
	before, err := r.managed(ctx, book, by, id)
	if err != nil {
		return Entry{}, err
	}
	after := before.with(wanted)
	switch {
	case after == before:
		return before, nil
	case before.State == Retired:
		return Entry{}, refuse(WrongState, "the entry is retired")
	}
	if err := after.checkPeople(); err != nil {
		return Entry{}, err
	}
	if after.Purpose != before.Purpose {
		if err := r.checkPurpose(ctx, after); err != nil {
			return Entry{}, err
		}
	}
	open, err := book.Open(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if after.State == Retired {
		return after, retire(ctx, book, after, open)
	}
	if err := checkOpen(before, after, open); err != nil {
		return Entry{}, err
	}
	return after, book.SaveEntry(ctx, Changed, after)
}

// checkOpen refuses to change what a reviewer is looking at. Purpose and risk class also stay as they
// were reviewed as long as an admission is in force (K04 LLD 3).
func checkOpen(before, after Entry, open []Admission) error {
	reviewed := after.Purpose != before.Purpose || after.Risk != before.Risk
	people := after.Owner != before.Owner || after.Responsible != before.Responsible
	for _, admission := range open {
		if reviewed || people && admission.State == Proposed {
			return refuse(WrongState, "an admission of the entry is proposed or in force")
		}
	}
	return nil
}

// retire ends an entry and with it all its admissions.
func retire(ctx context.Context, book Book, entry Entry, open []Admission) error {
	for _, admission := range open {
		admission = admission.becomes(Revoked, "the entry was retired")
		if _, err := book.SaveAdmission(ctx, Event(Revoked), admission); err != nil {
			return err
		}
	}
	return book.SaveEntry(ctx, Retirement, entry)
}

// managed returns an entry for a change by somebody who may manage it.
func (r *Registry) managed(ctx context.Context, book Book, by Person, id wire.ID) (Entry, error) {
	entry, err := book.Entry(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if entry == nil {
		return Entry{}, unknown()
	}
	return *entry, r.allowed(ctx, Manage, *entry, by.place(*entry))
}

// checkPurpose refuses a purpose that the installation does not have, or under which K03 would never let
// an agent do anything.
func (r *Registry) checkPurpose(ctx context.Context, entry Entry) error {
	known, agents, err := r.access.Purpose(ctx, entry.Purpose)
	switch {
	case err != nil:
		return err
	case !known:
		return refuse(InvalidRequest, "purpose: not in the catalogue of purposes")
	case entry.Kind == Agent && !agents:
		return refuse(InvalidRequest, "purpose: agents may not work for it")
	}
	return nil
}

// Entry returns an entry to a person who may read it, or to a component on its own account, for which
// by is nil.
func (r *Registry) Entry(ctx context.Context, by *Person, id wire.ID) (Entry, error) {
	entry, err := r.records.Entry(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if entry == nil {
		return Entry{}, unknown()
	}
	if by == nil {
		return *entry, nil
	}
	return *entry, r.readable(ctx, *entry, by.place(*entry))
}

// Entries returns a page of entries. A person gets those of their area and of the installation that
// they may read, a component on its own account gets all.
func (r *Registry) Entries(ctx context.Context, by *Person, filter Filter) ([]Entry, error) {
	if by == nil {
		return r.records.Entries(ctx, filter)
	}
	filter.Areas = by.areas(filter.Areas)
	if len(filter.Areas) == 0 {
		return []Entry{}, nil
	}
	return page(filter.Limit, filter.After, func(after wire.ID) ([]Entry, []bool, error) {
		filter.After, filter.Limit = after, candidates
		found, err := r.records.Entries(ctx, filter)
		if err != nil || len(found) == 0 {
			return nil, nil, err
		}
		readable, err := r.access.Readable(ctx, found, by.Area)
		return found, readable, err
	}, func(entry Entry) wire.ID { return entry.ID })
}

// areas returns those of the wanted areas from which a person can see something; without a wish all of
// them.
func (p Person) areas(wanted []wire.Area) []wire.Area {
	if len(wanted) == 0 {
		return []wire.Area{p.Area, Installation}
	}
	var found []wire.Area
	for _, area := range wanted {
		if area == p.Area || area == Installation {
			found = append(found, area)
		}
	}
	return found
}

// page collects what somebody may read until a page is full or nothing is left. Next returns the
// candidates after an ID, and for each whether it may be read.
func page[T any](
	limit int, after wire.ID, next func(after wire.ID) ([]T, []bool, error), id func(T) wire.ID,
) ([]T, error) {
	found := []T{}
	for {
		batch, readable, err := next(after)
		if err != nil {
			return nil, err
		}
		for index, item := range batch {
			if !readable[index] {
				continue
			}
			if found = append(found, item); len(found) == limit {
				return found, nil
			}
		}
		if len(batch) < candidates {
			return found, nil
		}
		after = id(batch[len(batch)-1])
	}
}
