// What people and components read about the policy sets.

package lifecycle

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// List returns the shipped sets and the versions of an area that the person may read, without their
// content. Without an area it is that of the token. Where the evidence chain says something else, the version
// is Disputed: whoever reads this has to put it right.
func (a *Administration) List(ctx context.Context, call callctx.Call, area wire.Area) ([]Version, error) {
	if area == "" {
		area = call.Token.Area
	}
	_, disputed, err := a.Proofs.Proven(ctx, area, a.Store.Active)
	if err != nil {
		return nil, err
	}
	own, err := a.Store.InArea(ctx, area)
	if err != nil {
		return nil, err
	}
	var names []string
	all := append(a.shipped(), mark(own, area, disputed)...)
	for index, version := range all {
		if index == 0 || version.Set != all[index-1].Set {
			names = append(names, version.Set)
		}
	}
	readable, err := a.mayDo(ctx, call, toRead, area, names...)
	if err != nil {
		return nil, err
	}
	var found []Version
	for _, version := range all {
		if readable[version.Set] {
			found = append(found, version)
		}
	}
	if len(found) == 0 {
		return nil, ErrDenied
	}
	return found, nil
}

// mark notes on the versions of an area what the evidence chain says instead. A version in force of which only
// the chain knows is added, so nobody overlooks that the store has lost it.
func mark(versions []Version, area wire.Area, disputed map[string]Dispute) []Version {
	for set, dispute := range disputed {
		index := slices.IndexFunc(versions, func(version Version) bool {
			return version.Set == set && version.Number == dispute.about()
		})
		if index < 0 {
			index = len(versions)
			versions = append(versions, Version{
				Content: Content{Set: set, Area: area}, Tier: policy.Area, Number: dispute.about(), State: Active,
				Hash: dispute.Hash,
			})
		}
		versions[index].Disputed = dispute.Why.Error()
	}
	slices.SortFunc(versions, func(a, b Version) int {
		return cmp.Or(strings.Compare(a.Set, b.Set), b.Number-a.Number)
	})
	return versions
}

// Get returns a version with its content: a shipped one, or one of the person's area. Whether it exists is
// only said to somebody who may read it.
func (a *Administration) Get(ctx context.Context, call callctx.Call, set string, number int) (*Version, error) {
	area := call.Token.Area
	if err := a.may(ctx, call, toRead, resource(set, area), nil); err != nil {
		return nil, err
	}
	if shipped := a.shippedVersion(set, number); shipped != nil {
		return shipped, nil
	}
	found, err := a.Store.Find(ctx, set, number)
	if err != nil {
		return nil, err
	}
	if found == nil || found.Area != area {
		return nil, ErrUnknown
	}
	_, disputed, err := a.Proofs.Proven(ctx, area, a.Store.Active)
	if err != nil {
		return nil, err
	}
	if dispute, is := disputed[set]; is && dispute.about() == number {
		found.Disputed = dispute.Why.Error()
	}
	return found, nil
}

// State returns a version of any area for a component that has to know how it stands. When the area halts,
// nobody knows that.
func (a *Administration) State(ctx context.Context, set string, number int) (*Version, error) {
	if shipped := a.shippedVersion(set, number); shipped != nil {
		return shipped, nil
	}
	found, err := a.Store.Find(ctx, set, number)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, ErrUnknown
	}
	if _, err := a.Rules.InForce(found.Area); err != nil {
		return nil, err
	}
	return found, nil
}

// shippedVersion returns a version that the product release has brought, or nil.
func (a *Administration) shippedVersion(set string, number int) *Version {
	for _, shipped := range a.shipped() {
		if shipped.Set == set && shipped.Number == number {
			return &shipped
		}
	}
	return nil
}

// shipped returns the sets of the product release as versions.
func (a *Administration) shipped() []Version {
	versions := make([]Version, 0, 2)
	for _, set := range []*policy.Set{a.Shipped.Baseline, a.Shipped.Default} {
		versions = append(versions, Version{
			Content: Content{
				Set: set.Name, Policies: set.Text, Disabled: []string{}, Tests: a.Shipped.Examples,
				Entities: a.Shipped.Written,
			},
			Tier: set.Tier, Number: set.Version, State: Active, Hash: set.Hash,
		})
	}
	return versions
}
