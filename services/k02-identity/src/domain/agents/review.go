// Reviews of agents (K02 LLD part 5, 4; EU AI Act, Art. 14 and 26).

package agents

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// ReviewKind is the question that a review answers.
type ReviewKind string

// The kinds of reviews.
const (
	// Qualification asks whether the responsible person can oversee the agent.
	Qualification ReviewKind = "qualification"
	// Oversight asks how the agent has worked since the last review.
	Oversight ReviewKind = "oversight"
)

// Result is the answer of a review.
type Result string

// The results.
const (
	Passed Result = "passed"
	// Conditions is passed, but for a shorter time.
	Conditions Result = "conditions"
	Failed     Result = "failed"
)

// failedReview is the reason in the evidence chain for the end of an agent's work.
const failedReview = "review_failed"

// Finding is what a review has found (ReviewNew in the contract).
type Finding struct {
	Kind   ReviewKind `json:"kind"`
	Result Result     `json:"result"`
	// Due is when the next review of this kind takes place at the latest.
	Due wire.Timestamp `json:"next_due,omitzero"`
}

// Review is a finding with who has recorded it (Review in the contract).
type Review struct {
	ID       wire.ID        `json:"id"`
	Agent    wire.Pseudonym `json:"agent"`
	Reviewer wire.Pseudonym `json:"reviewer"`
	Finding
	Time     wire.Timestamp   `json:"time"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Review records what somebody has found. After a failed review the agent is suspended.
func (a *Agents) Review(
	ctx context.Context, book Book, by Person, id wire.Pseudonym, found Finding,
) (Review, error) {
	agent, err := a.open(ctx, book, by, id)
	if err != nil {
		return Review{}, err
	}
	if err := a.mayReview(ctx, by, agent, found.Kind); err != nil {
		return Review{}, err
	}
	if agent.State == Retired || found.Kind == Oversight && agent.Oversight.IsZero() {
		return Review{}, refusal.New(refusal.WrongState, "the agent is retired, or has never worked")
	}
	now := wire.Now()
	due, err := a.rules.Of(agent.Area).due(found, now)
	if err != nil {
		return Review{}, err
	}
	if found.Kind == Qualification {
		agent.Qualification = due
	} else {
		agent.Oversight = due
	}
	if found.Result != Failed {
		found.Due = due
	}
	happened := []Event{{Kind: WasReviewed, Finding: &found}}
	if found.Result == Failed && agent.State == Active {
		agent.State = Suspended
		happened = append(happened, Event{Kind: WasSuspended, Reason: failedReview})
	}
	_, proofs, err := book.Save(ctx, agent, happened...)
	if err != nil {
		return Review{}, err
	}
	review := Review{
		ID: wire.NewID(), Agent: agent.ID, Reviewer: by.ID, Finding: found, Time: now, Evidence: proofs[0],
	}
	return review, book.AddReview(ctx, review)
}

// mayReview makes sure that somebody may record a review. Nobody confirms their own qualification.
func (a *Agents) mayReview(ctx context.Context, by Person, agent Definition, kind ReviewKind) error {
	switch {
	case kind == Qualification && by.ID == agent.Responsible:
		return refusal.New(refusal.Denied, "nobody confirms their own qualification")
	case by.ID == agent.Owner || by.ID == agent.Responsible:
		return nil
	}
	return a.manages(ctx, by, agent)
}

// due returns when the next review has to take place at the latest. After a failed one that is at once.
func (r Rules) due(found Finding, now wire.Timestamp) (wire.Timestamp, error) {
	latest := wire.At(now.Add(r.Review))
	switch {
	case found.Result == Failed && found.Due.IsZero():
		return now, nil
	case found.Result == Failed:
		return now, refusal.New(refusal.InvalidAgent, "after a failed review nothing is due but another one")
	case found.Due.IsZero():
		return latest, nil
	case !found.Due.After(now.Time) || found.Due.After(latest.Time):
		return now, refusal.New(refusal.InvalidAgent, "the next review is after today, within the interval of the area")
	}
	return found.Due, nil
}
