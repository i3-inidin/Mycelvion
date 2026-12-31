// The policy sets of areas (operations about /v1/policy-sets). Whether somebody may do something with
// them is decided by the rules, like every other question.

package api

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/review"
)

// Administration leads policy sets through their states; lifecycle.Administration does.
type Administration interface {
	List(ctx context.Context, call callctx.Call, area wire.Area) ([]lifecycle.Version, error)
	Get(ctx context.Context, call callctx.Call, set string, number int) (*lifecycle.Version, error)
	State(ctx context.Context, set string, number int) (*lifecycle.Version, error)
	Propose(ctx context.Context, call callctx.Call, content lifecycle.Content) (*lifecycle.Version, error)
	Approve(ctx context.Context, call callctx.Call, set string, verdict lifecycle.Verdict) (*lifecycle.Version, error)
	Reject(ctx context.Context, call callctx.Call, set string, verdict lifecycle.Verdict) (*lifecycle.Version, error)
	Activate(
		ctx context.Context, call callctx.Call, set string, number int, change lifecycle.Change,
	) (*lifecycle.Version, error)
	Report(ctx context.Context, call callctx.Call, set string) (*lifecycle.Report, error)
}

// Once carries out a request with an Idempotency-Key one time and answers a repeat with the first answer.
type Once func(
	ctx context.Context, request *server.Request, work func(ctx context.Context) (*server.Answer, error),
) (*server.Answer, error)

// policySet is PolicySet of the contract.
type policySet struct {
	Set             string             `json:"set"`
	Tier            policy.Tier        `json:"tier"`
	Area            wire.Area          `json:"area,omitzero"`
	Version         int                `json:"version"`
	BasedOn         int                `json:"based_on,omitzero"`
	State           lifecycle.State    `json:"state"`
	Hash            wire.Hash          `json:"hash"`
	Signature       *jose.SignatureSet `json:"signature,omitzero"`
	CoDetermination bool               `json:"co_determination,omitzero"`
	ProposedBy      wire.Pseudonym     `json:"proposed_by,omitzero"`
	ApprovedBy      wire.Pseudonym     `json:"approved_by,omitzero"`
	Changed         wire.Timestamp     `json:"changed,omitzero"`
	Evidence        wire.EvidenceRef   `json:"evidence,omitzero"`
	Disputed        string             `json:"disputed,omitzero"`
}

// policySetContent is PolicySetContent of the contract.
type policySetContent struct {
	Set           policySet        `json:"set"`
	Policies      string           `json:"policies"`
	Disabled      []string         `json:"disabled_defaults"`
	Tests         []policy.Example `json:"tests"`
	Entities      []jsontext.Value `json:"entities"`
	Justification string           `json:"justification,omitzero"`
}

// refusals are the codes for what the engine, the administration and the reviews refuse.
var refusals = map[error]string{
	decision.ErrOutdated:      "halted.policy_version",
	lifecycle.ErrInstances:    "halted.policy_version",
	lifecycle.ErrDenied:       "forbidden.denied",
	lifecycle.ErrUnknown:      "invalid.not_found",
	lifecycle.ErrState:        "conflict.state",
	lifecycle.ErrSecondPerson: "conflict.second_person",
	review.ErrDenied:          "forbidden.denied",
	review.ErrUnknown:         "invalid.not_found",
}

// describe returns a version without its content. The shipped sets have neither an area nor a history.
func describe(version lifecycle.Version) policySet {
	return policySet{
		Set: version.Set, Tier: version.Tier, Area: version.Area, Version: version.Number, BasedOn: version.BasedOn,
		State: version.State, Hash: version.Hash, Signature: signatureOf(version),
		CoDetermination: version.CoDetermination, ProposedBy: version.ProposedBy, ApprovedBy: version.ApprovedBy,
		Changed: version.Changed, Evidence: version.Evidence, Disputed: version.Disputed,
	}
}

// signatureOf returns the signature of a version, or nil when it has none or when what the database has is no pair
// of signatures. The contract has no place for that, and people still have to see the version. Disputed says about
// the one in force that it has no valid signature.
func signatureOf(version lifecycle.Version) *jose.SignatureSet {
	signature, err := jose.ParseSignatureSet(version.Signature)
	if err != nil || len(signature.Signatures) != 2 {
		return nil
	}
	return &signature
}

// refuse turns what the domain refuses into a problem of the catalogue. The proposer learns everything
// that is wrong with a set, and on which version it has to be based.
func refuse(err error) error {
	if errors.Is(err, lifecycle.ErrUnproven) {
		// Rules are also outdated then, but this says why and whom it concerns.
		return Catalogue.New("halted.consistency", problem.WithCause(err))
	}
	var flaws lifecycle.Flaws
	if errors.As(err, &flaws) {
		return Catalogue.New("invalid.policy_set", problem.WithDetail(flaws.Error()), problem.WithCause(err))
	}
	var base lifecycle.WrongBase
	if errors.As(err, &base) {
		return Catalogue.New("conflict.version", problem.WithDetail(base.Error()), problem.WithCause(err))
	}
	for reason, code := range refusals {
		if errors.Is(err, reason) {
			return Catalogue.New(code, problem.WithCause(err))
		}
	}
	return err
}

// listPolicySets answers with the versions of an area that the person may read.
func (a *Answers) listPolicySets(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, err := a.Policies.List(ctx, request.Call, wire.Area(request.Query.Get("area")))
	if err != nil {
		return nil, refuse(err)
	}
	answer := make([]policySet, len(found))
	for index, version := range found {
		answer[index] = describe(version)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// getPolicySet answers with a version and its content.
func (a *Answers) getPolicySet(ctx context.Context, request *server.Request) (*server.Answer, error) {
	number, err := versionOf(request)
	if err != nil {
		return nil, err
	}
	found, err := a.Policies.Get(ctx, request.Call, request.Path["set"], number)
	if err != nil {
		return nil, refuse(err)
	}
	return server.JSON(http.StatusOK, policySetContent{
		Set: describe(*found), Policies: found.Policies, Disabled: found.Disabled, Tests: found.Tests,
		Entities: found.Entities, Justification: found.Justification,
	}), nil
}

// policySetState tells a component how a version stands, without its rules and the people behind it.
func (a *Answers) policySetState(ctx context.Context, request *server.Request) (*server.Answer, error) {
	number, err := versionOf(request)
	if err != nil {
		return nil, err
	}
	found, err := a.Policies.State(ctx, request.Path["set"], number)
	if err != nil {
		return nil, refuse(err)
	}
	return server.JSON(http.StatusOK, policySet{
		Set: found.Set, Tier: found.Tier, Area: found.Area, Version: found.Number, State: found.State,
		Hash: found.Hash,
	}), nil
}

// versionOf returns the version that a request names in its path.
func versionOf(request *server.Request) (int, error) {
	number, err := strconv.Atoi(request.Path["version"])
	if err != nil {
		// The contract has checked that it is a number, so it is one that no version can have.
		return 0, refuse(lifecycle.ErrUnknown)
	}
	return number, nil
}

// proposePolicySet stores a proposal that passes its checks.
func (a *Answers) proposePolicySet(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var content lifecycle.Content
	if err := request.Decode(&content); err != nil {
		return nil, err
	}
	return a.Once(ctx, request, func(ctx context.Context) (*server.Answer, error) {
		made, err := a.Policies.Propose(ctx, request.Call, content)
		if err != nil {
			return nil, refuse(err)
		}
		return server.JSON(http.StatusCreated, describe(*made)), nil
	})
}

// approvePolicySet lets a second person accept a version.
func (a *Answers) approvePolicySet(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return settle(ctx, request, a.Policies.Approve)
}

// rejectPolicySet ends a version that is not in force.
func (a *Answers) rejectPolicySet(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return settle(ctx, request, a.Policies.Reject)
}

// activatePolicySet puts an approved version into shadow mode or into force, or one into force that was
// there before. The modes of the contract are the changes.
func (a *Answers) activatePolicySet(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		Version int              `json:"version"`
		Mode    lifecycle.Change `json:"mode"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	activated, err := a.Policies.Activate(ctx, request.Call, request.Path["set"], asked.Version, asked.Mode)
	if err != nil {
		return nil, refuse(err)
	}
	return server.JSON(http.StatusOK, describe(*activated)), nil
}

// settle passes a verdict on and answers with the version after it.
func settle(
	ctx context.Context, request *server.Request,
	pass func(context.Context, callctx.Call, string, lifecycle.Verdict) (*lifecycle.Version, error),
) (*server.Answer, error) {
	var verdict struct {
		Version       int    `json:"version"`
		Justification string `json:"justification"`
	}
	if err := request.Decode(&verdict); err != nil {
		return nil, err
	}
	settled, err := pass(ctx, request.Call, request.Path["set"], lifecycle.Verdict{
		Number: verdict.Version, Justification: verdict.Justification,
	})
	if err != nil {
		return nil, refuse(err)
	}
	return server.JSON(http.StatusOK, describe(*settled)), nil
}
