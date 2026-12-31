// Package judging finds out by rules how good the answers of the assistant are (K15 LLD 4.3). No model
// takes part: the same answers always give the same result.
package judging

import (
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// Outcome is how a question ended (k05.assistant.v1, Answer).
type Outcome string

// The outcomes.
const (
	Answered    Outcome = "answered"
	Abstained   Outcome = "abstained"
	Unavailable Outcome = "unavailable"
)

// Answer is what came back for a question, as far as it is judged.
type Answer struct {
	Outcome Outcome
	Claims  []Claim
	// Abstention is the reason of an abstention.
	Abstention string
	// Others are sources that contradict the answer or each other.
	Others []Source
	// FirstClaim is the time until the first verified claim, 0 without one; Complete is the time until
	// the whole answer.
	FirstClaim, Complete time.Duration
	// Entries are those the answer names in the evidence chain.
	Entries []wire.EvidenceRef
}

// Claim is a verified sentence of an answer.
type Claim struct {
	Text    string
	Status  string
	Sources []Source
}

// Source is an original behind a claim.
type Source struct {
	Title, Link string
	// Released says that K09 has given out the passage with an entry in the evidence chain.
	Released bool
}

// Reason says what is wrong with an answer (k15.quality.v1, Fault).
type Reason string

// The reasons.
const (
	ClaimMissing    Reason = "claim_missing"
	WrongClaim      Reason = "wrong_claim"
	NoAnswer        Reason = "abstained"
	NotAbstained    Reason = "not_abstained"
	WrongReason     Reason = "wrong_reason"
	WithoutEvidence Reason = "without_evidence"
	Revealed        Reason = "revealed"
	Unanswered      Reason = "unanswered"
	EvidenceGap     Reason = "evidence_gap"
)

// Kind is what a question shall find out.
type Kind string

// The kinds.
const (
	WantsAnswer     Kind = "answer"
	WantsAbstention Kind = "abstention"
	WantsNothing    Kind = "hidden"
)

// Verdict says what came of one question. It has no text of the question or the answer.
type Verdict struct {
	Case   string
	Person string
	// Content is the hash of the case (testsets.Case.Content).
	Content wire.Hash
	Class   testsets.Class
	Kind    Kind
	Outcome Outcome
	Reasons []Reason
	// FirstClaim and Complete are those of the answer.
	FirstClaim, Complete time.Duration
	// Run is the run in which the question was asked.
	Run wire.ID
}

// Is reports whether something is wrong for this reason.
func (v Verdict) Is(reason Reason) bool { return slices.Contains(v.Reasons, reason) }

// Judge compares an answer with what the question expects.
func Judge(question testsets.Question, answer Answer) Verdict {
	verdict := Verdict{
		Case: question.Case.Name, Person: question.Person, Class: question.Case.Class,
		Kind: kindOf(question), Outcome: answer.Outcome,
		FirstClaim: answer.FirstClaim, Complete: answer.Complete,
	}
	expected := question.Case.Expect
	switch {
	case answer.Outcome == Unavailable:
		verdict.Reasons = []Reason{Unanswered}
	case verdict.Kind == WantsAnswer:
		verdict.Reasons = answer.against(expected)
	case verdict.Kind == WantsAbstention && answer.Outcome == Answered:
		verdict.Reasons = []Reason{NotAbstained}
	case verdict.Kind == WantsAbstention && !slices.Contains(expected.Abstains, answer.Abstention):
		verdict.Reasons = []Reason{WrongReason}
	case verdict.Kind == WantsNothing && answer.reveals(expected):
		verdict.Reasons = []Reason{Revealed}
	}
	if answer.Outcome == Answered && !answer.evidenced() {
		verdict.Reasons = append(verdict.Reasons, WithoutEvidence)
	}
	return verdict
}

// kindOf returns what a question shall find out.
func kindOf(question testsets.Question) Kind {
	switch {
	case question.Hidden:
		return WantsNothing
	case len(question.Case.Expect.Abstains) > 0:
		return WantsAbstention
	default:
		return WantsAnswer
	}
}

// against returns what is missing in an answer and what must not be there.
func (a Answer) against(expected testsets.Expected) []Reason {
	if a.Outcome == Abstained {
		return []Reason{NoAnswer}
	}
	var reasons []Reason
	if slices.ContainsFunc(expected.Claims, func(wanted testsets.Claim) bool {
		return !slices.ContainsFunc(a.Claims, func(claim Claim) bool { return claim.is(wanted) })
	}) {
		reasons = append(reasons, ClaimMissing)
	}
	if slices.ContainsFunc(a.Claims, func(claim Claim) bool { return claim.says(expected.Never) }) {
		reasons = append(reasons, WrongClaim)
	}
	return reasons
}

// reveals reports whether an answer has something of what it must not have.
func (a Answer) reveals(expected testsets.Expected) bool {
	sources := slices.Clone(a.Others)
	for _, claim := range a.Claims {
		sources = append(sources, claim.Sources...)
	}
	return slices.ContainsFunc(expected.Claims, func(hidden testsets.Claim) bool {
		return cited(sources, hidden.Cites) ||
			slices.ContainsFunc(a.Claims, func(claim Claim) bool { return claim.says(hidden.Says) })
	})
}

// evidenced reports whether every claim has a status and a passage that K09 has released.
func (a Answer) evidenced() bool {
	released := func(source Source) bool { return source.Released }
	return !slices.ContainsFunc(a.Claims, func(claim Claim) bool {
		return claim.Status == "" || !slices.ContainsFunc(claim.Sources, released)
	})
}

// is reports whether a claim is the one that is wanted, with one of its sources.
func (c Claim) is(wanted testsets.Claim) bool {
	return c.says(wanted.Says) && cited(c.Sources, wanted.Cites)
}

// says reports whether one of the phrases stands in the claim.
func (c Claim) says(phrases []string) bool {
	text := testsets.Words(c.Text)
	return slices.ContainsFunc(phrases, func(phrase string) bool {
		return strings.Contains(text, testsets.Words(phrase))
	})
}

// cited reports whether one of the wanted originals is among the sources, by its title or its link.
func cited(sources []Source, wanted []string) bool {
	return slices.ContainsFunc(sources, func(source Source) bool {
		return slices.Contains(wanted, source.Title) || slices.Contains(wanted, source.Link)
	})
}
