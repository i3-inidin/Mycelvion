// What happens to an admission after the decision: somebody suspends, restores or revokes it, or a patch
// version takes it over (K04 LLD 2.2 and 3).

package registry

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/manifest"
)

// StateChange is what somebody wants to happen to an admission (AdmissionStateChange in the contract).
type StateChange struct {
	State    AdmissionState `json:"state"`
	Reason   string         `json:"reason"`
	Incident wire.ID        `json:"incident"`
}

// ChangeState suspends, restores or revokes an admission.
func (r *Registry) ChangeState(
	ctx context.Context, book Book, by Person, id wire.ID, wanted StateChange,
) (Admission, error) {
	switch wanted.State {
	case Admitted:
		return r.restore(ctx, book, by, id, wanted)
	case Revalidation:
		return Admission{}, refuse(NotBuilt, "a revalidation needs the tests of K08")
	}
	found, err := r.takeable(ctx, book, id)
	if err != nil {
		return Admission{}, err
	}
	if !found.canLose(wanted.State) {
		return Admission{}, refuse(WrongState, "the admission is "+string(found.State))
	}
	changed := found.becomes(wanted.State, wanted.Reason)
	changed.Incident = wanted.Incident
	return book.SaveAdmission(ctx, Event(wanted.State), changed)
}

// canLose says whether an admission can go into a state that takes something away.
func (a Admission) canLose(state AdmissionState) bool {
	switch a.State {
	case Admitted, Revalidation:
		return true
	case Proposed, Suspended:
		return state == Revoked
	}
	return false
}

// takeable returns an admission to somebody who may take it away: whoever may manage its entry or admit
// it.
func (r *Registry) takeable(ctx context.Context, book Book, id wire.ID) (Admission, error) {
	found, err := book.Admission(ctx, id)
	if err != nil {
		return Admission{}, err
	}
	if found == nil {
		return Admission{}, unknown()
	}
	err = r.access.Require(ctx, Manage, found.About, found.Area)
	var denial *Denial
	if errors.As(err, &denial) {
		err = r.allowed(ctx, Admit, found.About, found.Area)
	}
	return *found, err
}

// restore puts a suspended admission in force again. That takes a second person, like the decision
// before it.
func (r *Registry) restore(
	ctx context.Context, book Book, by Person, id wire.ID, wanted StateChange,
) (Admission, error) {
	found, err := r.reviewed(ctx, book, by, id)
	if err != nil {
		return Admission{}, err
	}
	switch {
	case found.State != Suspended:
		return Admission{}, refuse(WrongState, "the admission is "+string(found.State))
	case DayOf(time.Now()).After(found.Until):
		return Admission{}, refuse(WrongState, "the last day of the admission is over")
	}
	if err := r.enabled(found.About.Kind); err != nil {
		return Admission{}, err
	}
	restored := found.becomes(Admitted, wanted.Reason)
	restored.Reviewer, restored.Decided, restored.Incident = by.ID, restored.Changed, wanted.Incident
	return book.SaveAdmission(ctx, Restored, restored)
}

// inherit lets a patch version take over the admissions of the version before it, if it changes nothing
// but text. It returns their areas.
func (r *Registry) inherit(ctx context.Context, book Book, entry Entry, version Version) ([]wire.Area, error) {
	before, err := book.Before(ctx, entry.ID, version.Number)
	if err != nil || before == nil || (before.Origin == External) != (version.Origin == External) {
		return nil, err
	}
	same, err := manifest.SameRights(string(entry.Kind), before.Manifest, version.Manifest)
	if err != nil || !same {
		return nil, err
	}
	open, err := book.Open(ctx, entry.ID)
	if err != nil {
		return nil, err
	}
	var areas []wire.Area
	for _, old := range open {
		if old.Number != before.Number || old.State != Admitted || DayOf(version.Created.Time).After(old.Until) {
			continue
		}
		heir := Admission{
			About: entry, Author: version.CreatedBy, Origin: version.Origin,
			ID: wire.NewID(), Entry: entry.ID, Number: version.Number, Area: old.Area, Limits: old.Limits,
			Until: old.Until, State: Admitted, Hash: version.Hash, RequestedBy: version.CreatedBy,
			Requested: version.Created, InheritedFrom: old.ID, Changed: version.Created,
		}
		if _, err := r.admit(ctx, book, Inherited, heir); err != nil {
			return nil, err
		}
		areas = append(areas, old.Area)
	}
	return areas, nil
}
