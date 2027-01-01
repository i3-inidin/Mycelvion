// Package checking decides what of a draft counts: every claim needs passages that K09 released for this
// question and that support it, and contradictions between sources are not passed over (K05 LLD 2.3 to
// 2.5). Without enough evidence there is no answer but the reason why.
package checking

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/composing"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
)

// Drop is the reason why a claim does not count.
type Drop string

// The reasons.
const (
	// Invented says that the claim names a passage that was not released.
	Invented Drop = "invented"
	// Unsupported says that its passages do not say what it says; Partial that they say only a part.
	Unsupported Drop = "unsupported"
	Partial     Drop = "partial"
	// Outranked says that it rests on the lower side of a contradiction.
	Outranked Drop = "outranked"
	// Disclaimed says that the draft itself takes the question for unanswered and has the claim all the same.
	Disclaimed Drop = "disclaimed"
)

// Verdict is what is left of a draft.
type Verdict struct {
	// Claims are the ones that count. There are none when the assistant abstains.
	Claims     []answers.Claim
	Status     answers.Status
	Abstention answers.Abstention
	// Conflicting are sources that contradict each other and count the same, Differing those that contradict
	// the answer and count less.
	Conflicting, Differing []answers.Citation
	// Dropped is how many claims were dropped, by the reason.
	Dropped map[Drop]int
	// Waited is how long the checks took after the draft was complete.
	Waited time.Duration
}

// Checker lets a model write and checks what it writes.
type Checker struct {
	models   models.Models
	composer *composing.Composer
}

// New returns a checker.
func New(orders models.Models) *Checker {
	return &Checker{orders, composing.New(orders)}
}

// Write returns the checked answer to a brief. It gives send every claim as soon as it and those in front of
// it are checked, unless a contradiction could still take them back. What was sent counts only together
// with the verdict.
func (c *Checker) Write(
	ctx context.Context, brief *composing.Brief, send func(answers.Claim) error,
) (*Verdict, error) {
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	made := newReview(ctx, c.models, brief, send)
	made.end = end
	err := c.composer.Compose(ctx, brief, made)
	drafted := time.Now()
	made.group.Wait()
	if stopped := made.failed(); stopped != nil {
		// The end of the draft is then only a consequence.
		return nil, stopped
	}
	if err != nil {
		return nil, err
	}
	verdict := made.conclude()
	verdict.Waited = time.Since(drafted)
	if made.waits() {
		for _, claim := range verdict.Claims {
			if err := send(claim); err != nil {
				return nil, err
			}
		}
	}
	return verdict, nil
}
