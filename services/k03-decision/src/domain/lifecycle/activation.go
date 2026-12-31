// How a version comes into force: every instance has loaded it, K18 has signed it, its entry is in the
// evidence chain, and only then the rules change (K03 LLD 5.2 and 5.3).

package lifecycle

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Instances are the running instances of the unit. Each of them answers questions, so the rules change
// only when all have loaded the new ones.
type Instances interface {
	// Prepare asks every instance to load a version beside the rules in force, and returns when all
	// have done it. It returns ErrState while another version is being prepared, and ErrInstances when
	// an instance takes too long.
	Prepare(ctx context.Context, set string, number int) (preparation string, err error)
	// Confirm returns ErrInstances unless every instance has loaded the version. Within Store.Change no
	// instance can join any more until the step is kept.
	Confirm(ctx context.Context, preparation string) error
	// Release ends a preparation that no switch has ended.
	Release(ctx context.Context, preparation string) error
	// Settle returns when no instance decides by the rules from before the last switch any more: all have
	// taken over the new ones, or stopped deciding.
	Settle(ctx context.Context)
}

// Signer signs with the key of K03 for policies and checks its signatures.
type Signer interface {
	Sign(ctx context.Context, statement []byte) (signature jsontext.Value, err error)
	Verify(ctx context.Context, statement []byte, signature jsontext.Value) error
}

// sources are the states from which a version can take each of the steps of Activate.
var sources = map[Change][]State{
	ToShadow: {Approved}, ToActivate: {Approved, Shadow}, ToRollBack: {Superseded},
}

// Activate puts an approved version into force, or with ToRollBack one that was in force before. When
// something fails on the way, the rules stay as they are. With ToShadow they stay in any case. When it
// returns a version in force, that is so for every question from then on.
func (a *Administration) Activate(
	ctx context.Context, call callctx.Call, set string, number int, change Change,
) (*Version, error) {
	area := call.Token.Area
	if err := a.may(ctx, call, toManage, resource(set, area), nil); err != nil {
		return nil, err
	}
	// Asked now, so that nobody waits for instances in vain, and again when nothing can change any more.
	version, _, err := a.consider(ctx, area, set, number, change)
	if err != nil {
		return nil, err
	}
	if change == ToShadow {
		return a.observe(ctx, version)
	}
	preparation, err := a.Instances.Prepare(ctx, set, number)
	if err != nil {
		return nil, err
	}
	if version, err = a.switchTo(ctx, version, change, preparation); err != nil {
		return nil, errors.Join(err, a.Instances.Release(ctx, preparation))
	}
	a.Instances.Settle(ctx)
	return version, nil
}

// switchTo signs a version that all instances have loaded, and changes the rules in force.
func (a *Administration) switchTo(
	ctx context.Context, version *Version, change Change, preparation string,
) (*Version, error) {
	statement, err := version.Statement()
	if err != nil {
		return nil, err
	}
	signature, err := a.Signer.Sign(ctx, statement)
	if err != nil {
		return nil, err
	}
	err = a.Store.Change(ctx, version.Set, func(ctx context.Context, _ []Version) (Step, error) {
		if err := a.Instances.Confirm(ctx, preparation); err != nil {
			return Step{}, err
		}
		found, rules, err := a.consider(ctx, version.Area, version.Set, version.Number, change)
		if err != nil {
			return Step{}, err
		}
		version = found
		version.State, version.Signature = Active, signature
		return a.prove(ctx, change, version, rules)
	})
	return version, err
}

// consider returns a version and the name of the rules in its area with it in force, or why the step is not
// possible. Its checks run again, because the other sets of the area may have changed since the proposal.
// That two people stand behind these rules says the evidence chain and not the store. An area that contradicts
// the chain can be put right one set after the other: while another set is wrong, the area goes on halting, so
// the rules have no name.
func (a *Administration) consider(
	ctx context.Context, area wire.Area, set string, number int, change Change,
) (*Version, string, error) {
	version, err := a.Store.Find(ctx, set, number)
	if err != nil {
		return nil, "", err
	}
	if version == nil || version.Area != area {
		return nil, "", ErrUnknown
	}
	others, disputed, err := a.Proofs.Proven(ctx, area, a.Store.Active)
	if err != nil {
		return nil, "", err
	}
	replaced := disputed[set].Stored
	for _, other := range others {
		if other.Set == set {
			replaced = other.Number
		}
	}
	if err := version.canCome(change, replaced); err != nil {
		return nil, "", err
	}
	if err := a.Proofs.Approved(ctx, *version); err != nil {
		return nil, "", err
	}
	sets, err := a.Checker.Check(*version, others)
	delete(disputed, set)
	if err != nil || len(disputed) > 0 {
		return version, "", err
	}
	rules, err := sets.Apply(a.Switches.On(area))
	if err != nil {
		return nil, "", err
	}
	return version, rules.Version, nil
}

// canCome returns an error unless the version can take the place of the one that is in force, or show
// what it would change there. Zero means that there is none.
func (v Version) canCome(change Change, replaced int) error {
	if !slices.Contains(sources[change], v.State) {
		return ErrState
	}
	if change != ToRollBack && v.BasedOn != replaced {
		return ErrVersion
	}
	return nil
}

// Replace returns the versions in force in an area after a version has taken its place among them.
func Replace(others []Version, version Version) []Version {
	return append(without(others, version.Set), version)
}

// without returns the versions of the other sets.
func without(versions []Version, set string) []Version {
	return slices.DeleteFunc(slices.Clone(versions), func(version Version) bool { return version.Set == set })
}
