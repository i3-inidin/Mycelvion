// How a question ended.

package asking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/checking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

// Result is how a question ended, with what the evidence chain, other components and the administrators
// need to know of it.
type Result struct {
	Run wire.ID
	// Asked is the entry of the question in the evidence chain.
	Asked  wire.EvidenceRef
	Answer answers.Answer
	// Class is the highest data class of the question, its conversation and the evidence.
	Class string
	// Preferences are the entries of the personal memory that the answer follows, and Unread is why nobody
	// knows them.
	Preferences []wire.ID
	Unread      error
	// Unstored is why the memory has not taken what the person wants to be remembered.
	Unstored []error
	// Task and QuestionClass are empty when there was no plan.
	Task          models.Task
	QuestionClass planning.Class
	// Read are the passages that were there for the one who writes.
	Read []passages.Passage
	// Dropped is how many claims of the draft do not count, by the reason.
	Dropped map[checking.Drop]int
	// Cause is what did not work, with the outcome Unavailable.
	Cause error
	// Refused is what the caller gets in place of an answer: a halt, a refusal, a defect, or that nobody
	// waited for the answer any more.
	Refused error

	Started time.Time
	// Duration is the time until the answer could go out, FirstClaim that until its first claim was checked;
	// zero when there was none.
	Duration, FirstClaim time.Duration
	Steps                map[Step]time.Duration
}

// DroppedClaims returns how many claims of the draft do not count.
func (r *Result) DroppedClaims() int {
	total := 0
	for _, each := range r.Dropped {
		total += each
	}
	return total
}

// settle gives a question its end after an error of the work. The part is what the last step needed.
func (r *Result) settle(ctx context.Context, err error, part answers.Missing) {
	if errors.Is(err, answers.ErrNoModel) {
		r.abstain(answers.NotAllowedModel)
		return
	}
	r.Answer.Outcome, r.Cause = answers.Unavailable, err
	ended := context.Cause(ctx)
	failure, missing := errors.AsType[*answers.Failure](err)
	switch {
	case ended != nil && !errors.Is(ended, context.DeadlineExceeded):
		// A halt, or nobody waits any more. What the step has made of that does not matter.
		r.Cause, r.Refused = ended, ended
	case ended != nil:
		// The time is up, and this is what was not done. What the step has made of that is for the log only.
		r.Cause, r.Answer.Unavailable = fmt.Errorf("%w: %v", ended, err), part
	case missing:
		r.Answer.Unavailable = failure.Part
	default:
		r.Refused = err
	}
}

// abstain is the end without an answer although everything has worked.
func (r *Result) abstain(reason answers.Abstention) {
	r.Answer.Outcome, r.Answer.Abstention = answers.Abstained, reason
}

// take makes the answer from what is left of the draft.
func (r *Result) take(verdict *checking.Verdict) {
	r.Dropped = verdict.Dropped
	r.Answer.Conflicting, r.Answer.Differing = verdict.Conflicting, verdict.Differing
	if verdict.Abstention != "" {
		r.abstain(verdict.Abstention)
		return
	}
	r.Answer.Outcome, r.Answer.Claims, r.Answer.Status = answers.Answered, verdict.Claims, verdict.Status
}
