// Package answers has what the assistant answers: claims with the passages behind them, or the reason
// why there is no answer (K05 LLD 2.4 to 2.6). The JSON form is that of the contract k05.assistant.v1.
package answers

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Status says how far a claim or a source has been checked.
type Status string

// The statuses of the contract. An original of a source system counts as authoritative.
const (
	Authoritative Status = "authoritative"
	Reviewed      Status = "reviewed"
	Proven        Status = "proven"
	Proposal      Status = "proposal"
)

// strengths orders the statuses by how much they say (K05 LLD 2.4).
var strengths = map[Status]int{Authoritative: 4, Reviewed: 3, Proven: 2, Proposal: 1}

// Weaker returns the one of two statuses that says less. An empty one is none.
func Weaker(one, other Status) Status {
	if one == "" || other != "" && strengths[other] < strengths[one] {
		return other
	}
	return one
}

// Outranks compares two statuses for sources that contradict each other: who has checked a statement does
// not matter there, only that somebody has (K05 LLD 2.3).
func (s Status) Outranks(other Status) bool {
	return min(strengths[s], strengths[Reviewed]) > min(strengths[other], strengths[Reviewed])
}

// Carries reports whether something with this status can carry a claim. K09 has other statuses for what
// somebody has withdrawn or refused.
func (s Status) Carries() bool { return strengths[s] > 0 }

// Outcome says how a question ended.
type Outcome string

// The outcomes of the contract.
const (
	Answered    Outcome = "answered"
	Abstained   Outcome = "abstained"
	Unavailable Outcome = "unavailable"
)

// Abstention is the reason why the assistant does not answer (K05 LLD 2.5).
type Abstention string

// The reasons of the contract.
const (
	// NoQuestion says that the person has asked nothing.
	NoQuestion      Abstention = "no_question"
	NoEvidence      Abstention = "no_evidence"
	Insufficient    Abstention = "insufficient"
	Contradictory   Abstention = "contradictory"
	Outdated        Abstention = "outdated"
	NotAllowedModel Abstention = "not_allowed_model"
)

// Missing is the part that did not work when the outcome is Unavailable.
type Missing string

// The parts of the contract.
const (
	Knowledge Missing = "knowledge"
	Model     Missing = "model"
	Budget    Missing = "budget"
)

// Completeness says whether every source that was asked has answered.
type Completeness string

// The values that an answer can have.
const (
	Complete Completeness = "complete"
	Partial  Completeness = "partial"
)

// Memory says what the preferences of the person did for the form of an answer.
type Memory string

// The values of the contract. Unread says that nobody knows the preferences, because K12 did not
// answer.
const (
	Applied Memory = "applied"
	None    Memory = "none"
	Unread  Memory = "unavailable"
)

// State says what came of something that the person wants to be remembered.
type State string

// The states of the contract. NotHere says that the question came through a channel in which programs can write
// for the person, Unclear that nobody can tell the exact words of the person. Neither is given to K12.
const (
	Stored  State = "stored"
	Full    State = "full"
	Failed  State = "failed"
	NotHere State = "not_here"
	Unclear State = "unclear"
)

// Remembered is something that the person wants to be remembered, as they say in the question.
type Remembered struct {
	// Text is quoted from the question; empty with Unclear.
	Text  string `json:"text,omitzero"`
	State State  `json:"state"`
	// Entry is that of K12 with Stored.
	Entry wire.ID `json:"entry,omitzero"`
}

// Citation is a passage that K09 released for the answer.
type Citation struct {
	Passage wire.ID `json:"passage"`
	// Original is the object the passage is from; for a statement the statement itself.
	Original wire.ID `json:"original,omitzero"`
	Title    string  `json:"title,omitzero"`
	Link     string  `json:"link,omitzero"`
	// Quote is the text of the source. Only the answer to the question itself has it.
	Quote      string           `json:"quote,omitzero"`
	Status     Status           `json:"status"`
	Route      string           `json:"route,omitzero"`
	Modified   wire.Timestamp   `json:"modified,omitzero"`
	ValidUntil wire.Timestamp   `json:"valid_until,omitzero"`
	Evidence   wire.EvidenceRef `json:"evidence,omitzero"`
}

// Claim is one verified sentence or paragraph.
type Claim struct {
	Text      string     `json:"text"`
	Citations []Citation `json:"citations"`
	Status    Status     `json:"status"`
}

// Answer is the answer to one question.
type Answer struct {
	ID       wire.ID        `json:"id"`
	Question string         `json:"question"`
	Asked    wire.Timestamp `json:"asked"`
	Outcome  Outcome        `json:"outcome"`
	// MadeByAI is always true (hard limit H-04).
	MadeByAI    bool         `json:"made_by_ai"`
	Claims      []Claim      `json:"claims,omitempty"`
	Status      Status       `json:"status,omitzero"`
	Abstention  Abstention   `json:"abstention,omitzero"`
	Unavailable Missing      `json:"unavailable,omitzero"`
	Conflicting []Citation   `json:"conflicting,omitempty"`
	Differing   []Citation   `json:"differing,omitempty"`
	Complete    Completeness `json:"completeness,omitzero"`
	// MissingSourceTypes are the kinds of sources that did not answer when Complete is Partial.
	MissingSourceTypes []string `json:"missing_source_types,omitempty"`
	Memory             Memory   `json:"memory,omitzero"`
	// Remembered is what the person wants to be remembered, with what came of it.
	Remembered []Remembered `json:"remembered,omitempty"`
	// RemovedClaims is how many claims were taken out later, because what they rested on is gone.
	RemovedClaims int `json:"removed_claims,omitzero"`
	// WithheldClaims is how many claims are held back for now, because K09 does not know what they rest on.
	WithheldClaims int `json:"withheld_claims,omitzero"`
	// RemovedContradictions and WithheldContradictions are the same for the sources in Conflicting and Differing.
	// Without them it would look as if nobody had contradicted.
	RemovedContradictions  int `json:"removed_contradictions,omitzero"`
	WithheldContradictions int `json:"withheld_contradictions,omitzero"`
	// Evidence is the entry f.answer.
	Evidence wire.EvidenceRef `json:"evidence,omitzero"`
}

// Kept returns the answer as its conversation keeps it: without the text of sources.
func (a Answer) Kept() Answer {
	a.Claims = slices.Clone(a.Claims)
	for index := range a.Claims {
		a.Claims[index].Citations = unquoted(a.Claims[index].Citations)
	}
	a.Conflicting, a.Differing = unquoted(a.Conflicting), unquoted(a.Differing)
	return a
}

// unquoted returns citations without their quotes.
func unquoted(citations []Citation) []Citation {
	kept := slices.Clone(citations)
	for index := range kept {
		kept[index].Quote = ""
	}
	return kept
}

// Without returns the answer without everything that rests on an original or a statement that is gone, and how
// many claims went. A claim goes also when it has other passages, because they were checked together.
func (a Answer) Without(gone wire.ID) (Answer, int) {
	left, claims, contradictions := a.without(func(each Citation) bool { return each.Original == gone })
	left.RemovedClaims += claims
	left.RemovedContradictions += contradictions
	return left, claims
}

// Withhold returns the answer as others get it while K09 does not know some originals or statements: without
// everything that rests on them, and with the number of claims and contradictions that are missing for that.
func (a Answer) Withhold(unknown []wire.ID) Answer {
	if len(unknown) == 0 {
		return a
	}
	left, claims, contradictions := a.without(func(each Citation) bool {
		return slices.Contains(unknown, each.Original)
	})
	left.WithheldClaims, left.WithheldContradictions = claims, contradictions
	return left
}

// without returns the answer without some citations and the claims that have one of them, and how many claims and
// contradictions went.
func (a Answer) without(cites func(Citation) bool) (left Answer, claims, contradictions int) {
	left = a
	left.Claims = slices.DeleteFunc(slices.Clone(a.Claims), func(claim Claim) bool {
		return slices.ContainsFunc(claim.Citations, cites)
	})
	left.Status = ""
	for _, claim := range left.Claims {
		left.Status = Weaker(left.Status, claim.Status)
	}
	left.Conflicting = slices.DeleteFunc(slices.Clone(a.Conflicting), cites)
	left.Differing = slices.DeleteFunc(slices.Clone(a.Differing), cites)
	contradictions = len(a.Conflicting) + len(a.Differing) - len(left.Conflicting) - len(left.Differing)
	return left, len(a.Claims) - len(left.Claims), contradictions
}

// Originals returns every original and statement that the answer cites, each once.
func (a Answer) Originals() []wire.ID {
	var found []wire.ID
	take := func(citations []Citation) {
		for _, each := range citations {
			if each.Original != "" && !slices.Contains(found, each.Original) {
				found = append(found, each.Original)
			}
		}
	}
	for _, claim := range a.Claims {
		take(claim.Citations)
	}
	take(a.Conflicting)
	take(a.Differing)
	return found
}
