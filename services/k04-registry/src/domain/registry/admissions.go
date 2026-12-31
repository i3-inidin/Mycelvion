// Asking for admissions, deciding about them and reading them (K04 LLD 3).

package registry

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

// Request asks for the admission of a version in an area. It stays proposed until a second person has
// decided.
func (r *Registry) Request(
	ctx context.Context, book Book, by Person, wanted NewAdmission,
) (Admission, error) {
	entry, version, err := r.candidate(ctx, book, by, wanted)
	if err != nil {
		return Admission{}, err
	}
	declared, err := r.checkManifest(entry, version)
	if err != nil {
		return Admission{}, err
	}
	now := wire.Now()
	asked := Admission{
		About: entry, Author: version.CreatedBy, Origin: version.Origin,
		ID: wire.NewID(), Entry: entry.ID, Number: version.Number, Area: wanted.Area, State: Proposed,
		Hash: version.Hash, RequestedBy: by.ID, Requested: now, Changed: now,
	}
	if declared.PeopleRelated {
		return Admission{}, refuse(NotBuilt, "people-related agents need the review of K17 and a feature of K18")
	}
	if asked.Limits, err = narrow(declared.Limits, wanted.Limits, asked.runsHere()); err != nil {
		return Admission{}, err
	}
	if asked.Until, err = lastDay(entry.Risk, DayOf(now.Time), wanted.Until); err != nil {
		return Admission{}, err
	}
	if asked.runsHere() {
		if err := r.tested(ctx, version); err != nil {
			return Admission{}, err
		}
	}
	return book.SaveAdmission(ctx, Event(Proposed), asked)
}

// candidate returns the entry and the version for which somebody asks, if they can be admitted at all.
func (r *Registry) candidate(
	ctx context.Context, book Book, by Person, wanted NewAdmission,
) (Entry, Version, error) {
	entry, err := r.managed(ctx, book, by, wanted.Entry)
	if err != nil {
		return Entry{}, Version{}, err
	}
	if entry.State == Retired {
		return Entry{}, Version{}, refuse(WrongState, "the entry is retired")
	}
	if err := r.enabled(entry.Kind); err != nil {
		return Entry{}, Version{}, err
	}
	if area := by.place(entry); wanted.Area != area {
		return Entry{}, Version{}, refuse(InvalidRequest, "area: this entry can be admitted in "+string(area))
	}
	version, err := book.Version(ctx, entry.ID, wanted.Number)
	if err != nil {
		return Entry{}, Version{}, err
	}
	if version == nil {
		return Entry{}, Version{}, refuse(NotFound, "version: the entry does not have it")
	}
	return entry, *version, nil
}

// narrow returns the limits that hold when somebody asks for some within others. Who may be contacted
// is nobody's right until somebody asks for it.
func narrow(within, wanted limits.Limits, sessions bool) (limits.Limits, error) {
	made, err := within.Narrow(wanted, sessions)
	var fault *limits.Fault
	if errors.As(err, &fault) {
		return limits.Limits{}, refuse(InvalidLimits, fault.Error())
	}
	if sessions && made.Contacts == nil {
		made.Contacts = []string{}
	}
	return made, err
}

// Decide lets a second person admit or reject what somebody has asked for. The new admission takes the
// place of the one in force.
func (r *Registry) Decide(
	ctx context.Context, book Book, by Person, id wire.ID, decision Decision,
) (Admission, error) {
	asked, err := known(ctx, book, id)
	if err != nil {
		return Admission{}, err
	}
	if err := r.mayReview(ctx, by, asked); err != nil {
		return Admission{}, err
	}
	today := DayOf(time.Now())
	switch {
	case asked.State != Proposed:
		return Admission{}, refuse(WrongState, "the admission is "+string(asked.State))
	case today.After(asked.Until):
		return Admission{}, refuse(WrongState, "the last day of the admission is over")
	}
	decided := asked.becomes(Rejected, decision.Reason)
	decided.Reviewer, decided.Decided = by.ID, decided.Changed
	if decision.Verdict == reject {
		return book.SaveAdmission(ctx, Event(Rejected), decided)
	}
	if err := r.enabled(asked.About.Kind); err != nil {
		return Admission{}, err
	}
	if decided.Limits, err = narrow(asked.Limits, decision.Limits, asked.runsHere()); err != nil {
		return Admission{}, err
	}
	switch {
	case decision.Until.After(asked.Until):
		return Admission{}, refuse(InvalidLimits, "valid_until: later than what was asked for")
	case !decision.Until.IsZero():
		if decided.Until, err = lastDay(asked.About.Risk, today, decision.Until); err != nil {
			return Admission{}, err
		}
	}
	if err := r.mayUseNames(ctx, book, asked); err != nil {
		return Admission{}, err
	}
	decided.State = Admitted
	return r.admit(ctx, book, Event(Admitted), decided)
}

// mayUseNames refuses an application when another one has the namespace of its package. Every name of an
// action type has one meaning in the whole installation (K11 LLD 2.3).
func (r *Registry) mayUseNames(ctx context.Context, book Book, asked Admission) error {
	if asked.About.Kind != App {
		return nil
	}
	version, err := book.Version(ctx, asked.Entry, asked.Number)
	if err != nil {
		return err
	}
	declared, err := r.checkManifest(asked.About, *version)
	if err != nil || declared.Namespace == "" {
		return err
	}
	taken, err := book.NamespaceTaken(ctx, declared.Namespace, asked.Entry)
	if err == nil && taken {
		err = refuse(NamespaceTaken, "package: another application has the namespace "+declared.Namespace)
	}
	return err
}

// known returns an admission that a change is about.
func known(ctx context.Context, book Book, id wire.ID) (Admission, error) {
	found, err := book.Admission(ctx, id)
	if err != nil {
		return Admission{}, err
	}
	if found == nil {
		return Admission{}, unknown()
	}
	return *found, nil
}

// mayReview returns nil when a person may admit something. Whoever has had a part in it may not: the
// owner of the entry, the author of the version and whoever asked (four eyes, K04 LLD 3).
func (r *Registry) mayReview(ctx context.Context, by Person, about Admission) error {
	refused := r.allowed(ctx, Admit, about.About, about.Area)
	var denial *Denial
	if refused != nil && !errors.As(refused, &denial) {
		return refused
	}
	if by.ID == about.About.Owner || by.ID == about.RequestedBy || by.ID == about.Author {
		return refuse(SelfAdmission, "somebody else has to decide")
	}
	return refused
}

// admit puts an admission in force. The one before it is superseded, unless an incident blocks the same
// version: only the tests of K08 end that.
func (r *Registry) admit(
	ctx context.Context, book Book, happened Event, admission Admission,
) (Admission, error) {
	open, err := book.Open(ctx, admission.Entry)
	if err != nil {
		return Admission{}, err
	}
	for _, before := range open {
		if before.Area != admission.Area || !before.inForce() {
			continue
		}
		if before.State == Revalidation && before.Number == admission.Number {
			return Admission{}, refuse(StillBlocked, "an incident blocks this version until K08 has passed it")
		}
		before = before.becomes(Superseded, "another admission took its place")
		if _, err := book.SaveAdmission(ctx, Event(Superseded), before); err != nil {
			return Admission{}, err
		}
	}
	return book.SaveAdmission(ctx, happened, admission)
}

// Admission returns an admission to a person who may read its entry in its area.
func (r *Registry) Admission(ctx context.Context, by Person, id wire.ID) (Admission, error) {
	found, err := r.records.Admission(ctx, id)
	if err != nil {
		return Admission{}, err
	}
	if found == nil || found.Area != by.Area {
		return Admission{}, unknown()
	}
	if err := r.readable(ctx, found.About, found.Area); err != nil {
		return Admission{}, err
	}
	return *found, nil
}

// Admissions returns a page of admissions for the area of a person, as far as they may read the
// entries.
func (r *Registry) Admissions(ctx context.Context, by Person, filter AdmissionFilter) ([]Admission, error) {
	filter.Area = by.Area
	return page(filter.Limit, filter.After, func(after wire.ID) ([]Admission, []bool, error) {
		filter.After, filter.Limit = after, candidates
		found, err := r.records.Admissions(ctx, filter)
		if err != nil || len(found) == 0 {
			return nil, nil, err
		}
		entries := make([]Entry, len(found))
		for index, admission := range found {
			entries[index] = admission.About
		}
		readable, err := r.access.Readable(ctx, entries, by.Area)
		return found, readable, err
	}, func(admission Admission) wire.ID { return admission.ID })
}
