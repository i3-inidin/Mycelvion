// What people do with the policy sets of their area. K03 asks itself whether they may.

package lifecycle

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// The actions of the entity model about policy sets.
const (
	toRead    = "policy.read"
	toManage  = "policy.manage"
	toApprove = "policy.approve"
)

// Store keeps the versions of policy sets.
type Store interface {
	// InArea returns the versions of all sets of an area, by set and newest first, without their content.
	InArea(ctx context.Context, area wire.Area) ([]Version, error)
	// Active returns the versions in force in an area with their content.
	Active(ctx context.Context, area wire.Area) ([]Version, error)
	// Find returns a version with its content, or nil.
	Find(ctx context.Context, set string, number int) (*Version, error)
	// Change decides about a step while nobody else changes the set, and keeps it. Known are all
	// versions of the set without their content. When decide returns an error, nothing changes.
	Change(ctx context.Context, set string, decide func(ctx context.Context, known []Version) (Step, error)) error
	// Report returns what is known about the version of a set that was put into shadow mode last, or nil.
	Report(ctx context.Context, set string) (*Report, error)
}

// Evidence proves a step in the evidence chain. An error means that the step must not take place.
type Evidence interface {
	RecordStep(ctx context.Context, step Step) (wire.EvidenceRef, error)
}

// Decider answers questions to K03; decision.Engine does.
type Decider interface {
	Decide(ctx context.Context, call callctx.Call, question decision.Question) (decision.Decision, error)
}

// Administration leads policy sets through their states. All its fields are needed.
type Administration struct {
	Shipped   *policy.Shipped
	Checker   *Checker
	Decider   Decider
	Rules     decision.Rules
	Switches  policy.Switches
	Store     Store
	Evidence  Evidence
	Instances Instances
	Signer    Signer
}

// List returns the shipped sets and the versions of an area that the person may read, without their
// content. Without an area it is that of the token.
func (a *Administration) List(ctx context.Context, call callctx.Call, area wire.Area) ([]Version, error) {
	if area == "" {
		area = call.Token.Area
	}
	own, err := a.Store.InArea(ctx, area)
	if err != nil {
		return nil, err
	}
	var names []string
	all := append(a.shipped(), own...)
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

// Get returns a version with its content. Whether it exists is only said to somebody who may read it.
func (a *Administration) Get(ctx context.Context, call callctx.Call, set string, number int) (*Version, error) {
	area := call.Token.Area
	if err := a.may(ctx, call, toRead, resource(set, area), nil); err != nil {
		return nil, err
	}
	for _, shipped := range a.shipped() {
		if shipped.Set == set && shipped.Number == number {
			return &shipped, nil
		}
	}
	found, err := a.Store.Find(ctx, set, number)
	if err == nil && (found == nil || found.Area != area) {
		err = ErrUnknown
	}
	return found, err
}

// Propose stores a new version of a policy set that passes its checks.
func (a *Administration) Propose(ctx context.Context, call callctx.Call, content Content) (*Version, error) {
	if err := a.may(ctx, call, toManage, resource(content.Set, content.Area), nil); err != nil {
		return nil, err
	}
	hash, err := content.Digest()
	if err != nil {
		return nil, err
	}
	version := Version{
		Content: content, Tier: policy.Area, State: Proposed, Hash: hash, ProposedBy: call.Token.Subject,
	}
	others, err := a.Store.Active(ctx, content.Area)
	if err != nil {
		return nil, err
	}
	if _, err := a.Checker.Check(version, others); err != nil {
		return nil, err
	}
	err = a.Store.Change(ctx, content.Set, func(ctx context.Context, known []Version) (Step, error) {
		if len(known) > 0 && known[0].Area != content.Area {
			return Step{}, Flaws{"the name " + content.Set + " belongs to a set of another area"}
		}
		if content.BasedOn != active(known) {
			return Step{}, ErrVersion
		}
		version.Number = 1
		if len(known) > 0 {
			version.Number = known[0].Number + 1
		}
		return a.keepRules(ctx, ToPropose, &version)
	})
	if err != nil {
		return nil, err
	}
	return &version, nil
}

// Approve lets a second person accept a proposed version.
func (a *Administration) Approve(
	ctx context.Context, call callctx.Call, set string, verdict Verdict,
) (*Version, error) {
	found, err := a.Store.Find(ctx, set, verdict.Number)
	if err != nil {
		return nil, err
	}
	person, own := call.Token.Subject, false
	if found != nil && found.Area == call.Token.Area {
		own = found.ProposedBy == person
	}
	second := !own
	err = a.may(ctx, call, toApprove, resource(set, call.Token.Area), &second)
	if own && errors.Is(err, ErrDenied) {
		return nil, ErrSecondPerson
	}
	if err != nil {
		return nil, err
	}
	return a.settle(ctx, call, set, verdict, func(version *Version) (Change, error) {
		if version.State != Proposed {
			return "", ErrState
		}
		version.State, version.ApprovedBy = Approved, person
		return ToApprove, nil
	})
}

// Reject ends a version that is not in force and was never. A second person rejects it, or the
// proposer withdraws it.
func (a *Administration) Reject(
	ctx context.Context, call callctx.Call, set string, verdict Verdict,
) (*Version, error) {
	found, err := a.Store.Find(ctx, set, verdict.Number)
	if err != nil {
		return nil, err
	}
	action, second := toApprove, new(true)
	if found != nil && found.Area == call.Token.Area && found.ProposedBy == call.Token.Subject {
		action, second = toManage, nil
	}
	if err := a.may(ctx, call, action, resource(set, call.Token.Area), second); err != nil {
		return nil, err
	}
	return a.settle(ctx, call, set, verdict, func(version *Version) (Change, error) {
		if version.State != Proposed && version.State != Approved && version.State != Shadow {
			return "", ErrState
		}
		version.State = Rejected
		return ToReject, nil
	})
}

// settle changes a version of the person's area according to a verdict.
func (a *Administration) settle(
	ctx context.Context, call callctx.Call, set string, verdict Verdict, decide func(version *Version) (Change, error),
) (*Version, error) {
	var settled Version
	err := a.Store.Change(ctx, set, func(ctx context.Context, known []Version) (Step, error) {
		found := find(known, verdict.Number)
		if found == nil || found.Area != call.Token.Area {
			return Step{}, ErrUnknown
		}
		settled = *found
		change, err := decide(&settled)
		if err != nil {
			return Step{}, err
		}
		settled.Justification = verdict.Justification
		return a.keepRules(ctx, change, &settled)
	})
	if err != nil {
		return nil, err
	}
	return &settled, nil
}

// keepRules proves a step that leaves the rules in force as they are.
func (a *Administration) keepRules(ctx context.Context, change Change, version *Version) (Step, error) {
	rules, err := a.Rules.InForce(version.Area)
	if err != nil {
		return Step{}, err
	}
	return a.prove(ctx, change, version, rules.Version)
}

// prove writes the entry of a step and returns the step with it.
func (a *Administration) prove(
	ctx context.Context, change Change, version *Version, policyVersion string,
) (Step, error) {
	version.Changed = wire.Now()
	step := Step{Change: change, Version: *version, PolicyVersion: policyVersion}
	proof, err := a.Evidence.RecordStep(ctx, step)
	version.Evidence, step.Version.Evidence = proof, proof
	return step, err
}

// may returns ErrDenied when the rules do not let the person do something with a set.
func (a *Administration) may(
	ctx context.Context, call callctx.Call, action string, set decision.Resource, second *bool,
) error {
	made, err := a.Decider.Decide(ctx, call, decision.Question{
		Action: action, Resources: []decision.Resource{set}, SecondPerson: second,
	})
	if err != nil {
		return err
	}
	if !made.Findings[0].Allowed {
		return ErrDenied
	}
	return nil
}

// mayDo returns with which of several sets the rules let the person do something.
func (a *Administration) mayDo(
	ctx context.Context, call callctx.Call, action string, area wire.Area, sets ...string,
) (map[string]bool, error) {
	question := decision.Question{Action: action, Batch: true}
	for _, set := range sets {
		question.Resources = append(question.Resources, resource(set, area))
	}
	made, err := a.Decider.Decide(ctx, call, question)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(sets))
	for index, set := range sets {
		allowed[set] = made.Findings[index].Allowed
	}
	return allowed, nil
}

// resource describes a set to the rules.
func resource(set string, area wire.Area) decision.Resource {
	return decision.Resource{Type: "PolicySet", ID: set, Attributes: map[string]any{"area": string(area)}}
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
