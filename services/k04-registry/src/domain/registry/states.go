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
	// Run is the one that K08 has passed since the incident.
	Run wire.ID `json:"revalidation_run"`
}

// ChangeState suspends, restores or revokes an admission, or has K08 test it again.
func (r *Registry) ChangeState(
	ctx context.Context, book Book, by Person, id wire.ID, wanted StateChange,
) (Admission, error) {
	if wanted.State == Admitted {
		return r.restore(ctx, book, by, id, wanted)
	}
	found, err := r.takeable(ctx, book, id)
	switch {
	case err != nil:
		return Admission{}, err
	case wanted.State == Revalidation:
		return block(ctx, book, found, wanted)
	case !found.canLose(wanted.State):
		return Admission{}, refuse(WrongState, "the admission is "+string(found.State))
	}
	changed := found.becomes(wanted.State, wanted.Reason)
	changed.Incident = wanted.Incident
	return book.SaveAdmission(ctx, Event(wanted.State), changed)
}

// canLose says whether an admission can go into a state that takes something away. What an incident blocks
// cannot be suspended: it would come back from there without the tests of K08.
func (a Admission) canLose(state AdmissionState) bool {
	switch a.State {
	case Admitted:
		return true
	case Proposed, Suspended, Revalidation:
		return state == Revoked
	}
	return false
}

// takeable returns an admission to somebody who may take it away: whoever may manage its entry or admit
// it.
func (r *Registry) takeable(ctx context.Context, book Book, id wire.ID) (Admission, error) {
	found, err := known(ctx, book, id)
	if err != nil {
		return Admission{}, err
	}
	err = r.access.Require(ctx, Manage, found.About, found.Area)
	var denial *Denial
	if errors.As(err, &denial) {
		err = r.allowed(ctx, Admit, found.About, found.Area)
	}
	return found, err
}

// restore lets something run again: after a suspension if a second person says so, like the decision
// before it, and after a revalidation if the responsible person does.
func (r *Registry) restore(
	ctx context.Context, book Book, by Person, id wire.ID, wanted StateChange,
) (Admission, error) {
	found, err := known(ctx, book, id)
	if err != nil {
		return Admission{}, err
	}
	blocked := found.State == Revalidation
	if blocked {
		wanted.Incident = found.Incident
		err = r.mayConfirm(ctx, by, found, wanted.Run)
	} else {
		err = r.mayReview(ctx, by, found)
	}
	switch {
	case err != nil:
		return Admission{}, err
	case !blocked && found.State != Suspended:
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

// heirs returns the admissions that a patch version takes over from the version before it. It has to change
// nothing but text, and K08 has to have tested it when it is an agent of the platform.
func (r *Registry) heirs(ctx context.Context, book Book, entry Entry, version Version) ([]Admission, error) {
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
	var heirs []Admission
	for _, old := range open {
		if old.Number == before.Number && old.State == Admitted && !DayOf(version.Created.Time).After(old.Until) {
			heirs = append(heirs, old.heir(version))
		}
	}
	if len(heirs) == 0 || !heirs[0].runsHere() {
		return heirs, nil
	}
	err = r.tested(ctx, version)
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return nil, nil
	}
	return heirs, err
}

// heir returns the admission with which a version takes over this one.
func (a Admission) heir(version Version) Admission {
	return Admission{
		About: a.About, Author: version.CreatedBy, Origin: version.Origin,
		ID: wire.NewID(), Entry: a.Entry, Number: version.Number, Area: a.Area, Limits: a.Limits,
		Until: a.Until, State: Admitted, Hash: version.Hash, RequestedBy: version.CreatedBy,
		Requested: version.Created, InheritedFrom: a.ID, Changed: version.Created,
	}
}

// inherit puts the heirs in force and returns their areas.
func (r *Registry) inherit(ctx context.Context, book Book, heirs []Admission) ([]wire.Area, error) {
	var areas []wire.Area
	for _, heir := range heirs {
		if _, err := r.admit(ctx, book, Inherited, heir); err != nil {
			return nil, err
		}
		areas = append(areas, heir.Area)
	}
	return areas, nil
}
