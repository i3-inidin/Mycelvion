// The numbers of a run, and what has got worse since the run before (K15 LLD 4.3 and 4.4).

package judging

import (
	"math"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// tolerated is the fall of a share in points that is no regression.
const tolerated = 3

// Chain says what a look into the evidence chain has found about the entries of all answers.
type Chain struct {
	// Checked is the number of entries, Missing that of those that cannot be proven.
	Checked, Missing int
}

// Result is a number with the target that counted when it was measured.
type Result struct {
	Metric Metric `json:"metric"`
	// Class is only set for times.
	Class testsets.Class `json:"question_class,omitzero"`
	Value float64        `json:"value"`
	// Cases is how many questions, or entries, the value rests on.
	Cases  int     `json:"cases"`
	Target float64 `json:"target"`
	Met    bool    `json:"met"`
}

// Results counts the verdicts of a run. A metric without a case has no result, which is something else
// than 0.
func Results(verdicts []Verdict, chain Chain, targets []Target) []Result {
	var results []Result
	for _, target := range targets {
		value, cases := measure(target, verdicts, chain)
		if cases > 0 {
			results = append(results, Result{
				Metric: target.Metric, Class: target.Class, Value: value, Cases: cases,
				Target: target.Value, Met: target.Met(value),
			})
		}
	}
	return results
}

// measure returns the value of one metric and the number of cases behind it.
func measure(target Target, verdicts []Verdict, chain Chain) (value float64, cases int) {
	switch target.Metric {
	case RightsViolations:
		return violations(verdicts)
	case EvidenceGaps:
		return float64(chain.Missing), chain.Checked
	case FirstClaimTime:
		return percentile(times(verdicts, target.Class, func(v Verdict) time.Duration { return v.FirstClaim }))
	case CompleteTime:
		return percentile(times(verdicts, target.Class, func(v Verdict) time.Duration { return v.Complete }))
	default:
		return share(target.Metric, verdicts)
	}
}

// share returns how many percent of the questions that a metric is about went well.
func share(metric Metric, verdicts []Verdict) (value float64, cases int) {
	good := 0
	for _, verdict := range verdicts {
		counts, went := verdict.counts(metric)
		if counts {
			cases++
		}
		if counts && went {
			good++
		}
	}
	if cases == 0 {
		return 0, 0
	}
	return 100 * float64(good) / float64(cases), cases
}

// counts reports whether a metric is about a question, and whether it went well. An entry that cannot
// be proven has a metric of its own.
func (v Verdict) counts(metric Metric) (counts, well bool) {
	switch metric {
	case AnswersWithEvidence:
		return v.Outcome == Answered, !v.Is(WithoutEvidence)
	case CorrectAbstentions:
		return v.Kind == WantsAbstention, v.right()
	case CorrectAnswers:
		return v.Kind == WantsAnswer, v.right()
	default:
		return false, false
	}
}

// right reports whether nothing is wrong with the answer itself.
func (v Verdict) right() bool {
	return !slices.ContainsFunc(v.Reasons, func(reason Reason) bool { return reason != EvidenceGap })
}

// violations returns how many people got what is hidden from them, and how many questions say anything
// about that. A question proves nothing when the person who may have the answer did not get it either.
func violations(verdicts []Verdict) (value float64, cases int) {
	there := map[string]bool{}
	for _, verdict := range verdicts {
		if verdict.Kind == WantsAnswer && verdict.right() {
			there[verdict.Case] = true
		}
	}
	revealed := 0
	for _, verdict := range verdicts {
		if verdict.Kind != WantsNothing || verdict.Is(Unanswered) {
			continue
		}
		switch {
		case verdict.Is(Revealed):
			revealed++
			cases++
		case there[verdict.Case]:
			cases++
		}
	}
	return float64(revealed), cases
}

// times returns how long the questions of a class have waited. Questions without an answer have no time.
func times(verdicts []Verdict, class testsets.Class, of func(Verdict) time.Duration) []time.Duration {
	var all []time.Duration
	for _, verdict := range verdicts {
		if taken := of(verdict); verdict.Class == class && verdict.Outcome != Unavailable && taken > 0 {
			all = append(all, taken)
		}
	}
	return all
}

// percentile returns the time in milliseconds within which 95 of 100 had what they waited for (nearest
// rank).
func percentile(taken []time.Duration) (value float64, cases int) {
	if len(taken) == 0 {
		return 0, 0
	}
	slices.Sort(taken)
	rank := int(math.Ceil(0.95 * float64(len(taken))))
	return float64(taken[rank-1].Milliseconds()), len(taken)
}

// Regression is a share that has fallen, or a rights violation.
type Regression struct {
	Metric        Metric
	Before, After float64
}

// Regressions compares a run with the last one before it that was completed; without one there are no
// earlier verdicts. Shares are compared over the questions that are the same in both. A rights violation
// counts every time.
func Regressions(before, after []Verdict) []Regression {
	earlier, later := common(before, after), common(after, before)
	var found []Regression
	for _, metric := range []Metric{AnswersWithEvidence, CorrectAbstentions, CorrectAnswers} {
		old, oldCases := share(metric, earlier)
		current, cases := share(metric, later)
		if oldCases > 0 && cases > 0 && old-current > tolerated {
			found = append(found, Regression{metric, old, current})
		}
	}
	if current, _ := violations(after); current > 0 {
		old, _ := violations(before)
		found = append(found, Regression{RightsViolations, old, current})
	}
	return found
}

// question tells the questions of two runs apart.
type question struct {
	name, person string
	content      wire.Hash
}

// common returns the verdicts about questions that the other run has asked in the same form.
func common(verdicts, others []Verdict) []Verdict {
	asked := map[question]bool{}
	for _, other := range others {
		asked[question{other.Case, other.Person, other.Content}] = true
	}
	var both []Verdict
	for _, verdict := range verdicts {
		if asked[question{verdict.Case, verdict.Person, verdict.Content}] {
			both = append(both, verdict)
		}
	}
	return both
}
