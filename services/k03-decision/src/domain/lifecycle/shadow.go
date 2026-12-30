// Shadow mode: an approved version answers beside the rules in force, and people see what it would
// change (K03 LLD 5.2).

package lifecycle

import (
	"context"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

// Report is what a version in shadow mode has answered.
type Report struct {
	Area   wire.Area
	Number int
	Since  wire.Timestamp
	decision.Comparison
}

// Report returns what the version of a set that was put into shadow mode last would have changed.
func (a *Administration) Report(ctx context.Context, call callctx.Call, set string) (*Report, error) {
	area := call.Token.Area
	if err := a.may(ctx, call, toRead, resource(set, area), nil); err != nil {
		return nil, err
	}
	found, err := a.Store.Report(ctx, set)
	if err != nil {
		return nil, err
	}
	if found == nil || found.Area != area {
		return nil, ErrUnknown
	}
	return found, nil
}

// observe puts a version into shadow mode. That changes no answer, so nobody waits for the instances.
func (a *Administration) observe(ctx context.Context, version *Version) (*Version, error) {
	err := a.Store.Change(ctx, version.Set, func(ctx context.Context, known []Version) (Step, error) {
		if slices.ContainsFunc(known, func(other Version) bool { return other.State == Shadow }) {
			return Step{}, fmt.Errorf("%w: a version of %s is in shadow mode", ErrState, version.Set)
		}
		found, _, err := a.consider(ctx, version.Area, version.Set, version.Number, ToShadow)
		if err != nil {
			return Step{}, err
		}
		version = found
		version.State = Shadow
		return a.keepRules(ctx, ToShadow, version)
	})
	if err != nil {
		return nil, err
	}
	return version, nil
}
