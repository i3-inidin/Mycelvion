// The release of a halt: K03 must allow it now, and K18 signs it before it takes effect (K14 LLD 3.4).

package orders

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// statementType names the form of a signed release.
const statementType = "mycelvion.halt-release.v1"

// Consent is a person's wish to end a halt.
type Consent struct {
	// Revision is that of the halt as the person has seen it.
	Revision      int
	Justification string
	// Minutes is the length of the observation, or zero for the one that the operator has set.
	Minutes int
}

// Release takes a person's consent. With the last one that is needed the observation begins. When somebody
// else has agreed in the same moment, K14 prepares the consent once more: two people who act together must
// not hinder each other.
func (s *Service) Release(
	ctx context.Context, call callctx.Call, id wire.ID, consent Consent,
) (halts.Halt, error) {
	for again := false; ; again = true {
		approve, err := s.prepare(ctx, call, id, consent)
		if err != nil {
			return halts.Halt{}, err
		}
		halt, err := s.propose(ctx, halts.Command{Approve: approve})
		if again || !errors.Is(err, halts.Changed) {
			return halt, err
		}
	}
}

// prepare makes the command for a person's consent to the release of a halt as it is now.
func (s *Service) prepare(
	ctx context.Context, call callctx.Call, id wire.ID, consent Consent,
) (*halts.Approve, error) {
	halt, err := s.reachable(ctx, call, id)
	if err != nil {
		return nil, err
	}
	person, before := call.Token.Subject, halt.Approvals()
	verdict, err := s.Authority.Decide(ctx, Question{ToRelease, subjectOf(&halt), len(before) > 0})
	switch {
	case err != nil:
		return nil, err // no remembered role releases anything
	case !verdict.Allowed:
		return nil, denied(verdict)
	}
	if fault := halt.Refuses(person); fault != "" {
		return nil, fault
	}
	if halt.Revision != consent.Revision {
		return nil, halts.Changed // K18 signs nothing that the book would refuse
	}
	approve := &halts.Approve{
		Halt: id, Revision: consent.Revision, Before: before, Minutes: s.minutes(&halt, consent.Minutes),
		Approval: halts.Approval{Author: person, Justification: consent.Justification, Approved: wire.Now()},
		Cause:    causeOf(call, halts.ByDecision, person),
	}
	approve.Cause.Area, approve.Cause.Decision = call.Token.Area, verdict.Decision
	if len(before)+1 == halt.Consents() {
		if err := s.sign(ctx, &halt, approve); err != nil {
			return nil, err
		}
	}
	return approve, nil
}

// minutes returns how long the halt will be observed: the longest time that anybody wants.
func (s *Service) minutes(halt *halts.Halt, wanted int) int {
	switch {
	case wanted > 0:
	case halt.Scope == halts.Installation:
		wanted = s.InstallationMinutes
	default:
		wanted = s.Minutes
	}
	if halt.Release != nil {
		return max(wanted, halt.Release.ObservationMinutes)
	}
	return wanted
}

// statement is what K14 signs when people release a halt (k14.halt.v1, ReleaseStatement).
type statement struct {
	Type               string         `json:"type"`
	Installation       string         `json:"installation"`
	Halt               wire.ID        `json:"halt"`
	Revision           int            `json:"revision"`
	Scope              halts.Scope    `json:"scope"`
	Target             string         `json:"target,omitzero"`
	Effect             halts.Effect   `json:"effect"`
	Approvals          []signed       `json:"approvals"`
	ObservationMinutes int            `json:"observation_minutes"`
	Issued             wire.Timestamp `json:"issued"`
}

// signed is the consent of a person in a statement, with the hash of their words.
type signed struct {
	Author            wire.Pseudonym `json:"author"`
	JustificationHash wire.Hash      `json:"justification_hash"`
	Approved          wire.Timestamp `json:"approved"`
}

// sign adds the signed statement about all consents to the last one.
func (s *Service) sign(ctx context.Context, halt *halts.Halt, approve *halts.Approve) error {
	made := statement{
		Type: statementType, Installation: s.Installation,
		Halt: halt.ID, Revision: halt.Revision, Scope: halt.Scope, Target: halt.Target, Effect: halt.Effect,
		ObservationMinutes: approve.Minutes, Issued: approve.Approval.Approved,
	}
	for _, approval := range slices.Concat(approve.Before, []halts.Approval{approve.Approval}) {
		made.Approvals = append(made.Approvals, signed{
			approval.Author, wire.SHA256([]byte(approval.Justification)), approval.Approved,
		})
	}
	text, err := json.Marshal(&made)
	if err != nil {
		return fmt.Errorf("encode the release: %w", err)
	}
	approve.StatementHash = wire.SHA256(text)
	approve.Statement, err = s.Signer.Sign(ctx, text)
	return err
}
