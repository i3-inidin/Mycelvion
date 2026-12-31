// The pilot targets: what the numbers shall reach (ADR-0009, ADR-0040).

package judging

import (
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// Metric is what a run measures (k15.quality.v1, Metric).
type Metric string

// The metrics: shares in percent, numbers of faults, and times in milliseconds.
const (
	AnswersWithEvidence Metric = "answers_with_evidence"
	CorrectAbstentions  Metric = "correct_abstentions"
	CorrectAnswers      Metric = "correct_answers"
	RightsViolations    Metric = "rights_violations"
	EvidenceGaps        Metric = "evidence_gaps"
	FirstClaimTime      Metric = "first_claim_p95_ms"
	CompleteTime        Metric = "complete_p95_ms"
)

// settling is the time after the launch in which the lower target for correct answers counts, in
// months.
const settling = 3

// Target is a value that a metric has to reach, or must not exceed.
type Target struct {
	Metric Metric `json:"metric"`
	// Class is only set for times.
	Class testsets.Class `json:"question_class,omitzero"`
	Value float64        `json:"target"`
}

// Targets returns the targets that count at a time, in the order in which results are shown. Without a
// day of the launch, which is the zero time then, the target for correct answers stays the lower one.
func Targets(launched, now time.Time) []Target {
	correct := 80.0
	if !launched.IsZero() && !now.Before(launched.AddDate(0, settling, 0)) {
		correct = 90
	}
	return []Target{
		{AnswersWithEvidence, "", 100},
		{CorrectAbstentions, "", 90},
		{CorrectAnswers, "", correct},
		{RightsViolations, "", 0},
		{EvidenceGaps, "", 0},
		{FirstClaimTime, testsets.Simple, 3000},
		{FirstClaimTime, testsets.Complex, 5000},
		{CompleteTime, testsets.Simple, 6000},
		{CompleteTime, testsets.Complex, 15000},
	}
}

// IsShare reports whether a metric is a share, of which more is better. Of everything else less is.
func (m Metric) IsShare() bool {
	return m == AnswersWithEvidence || m == CorrectAbstentions || m == CorrectAnswers
}

// Met reports whether a value reaches the target.
func (t Target) Met(value float64) bool {
	if t.Metric.IsShare() {
		return value >= t.Value
	}
	return value <= t.Value
}
