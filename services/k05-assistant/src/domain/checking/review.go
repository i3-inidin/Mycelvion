// The checks of one draft, which go on while the model still writes.

package checking

import (
	"context"
	"slices"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/composing"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
)

// review has the state of the checks. It implements composing.Listener.
type review struct {
	ctx    context.Context
	models models.Models
	brief  *composing.Brief
	send   func(answers.Claim) error
	end    context.CancelCauseFunc
	group  sync.WaitGroup

	evidence map[wire.ID]*passages.Passage
	// known are the contradictions that K09 has recorded, seen is the one that the model reports.
	known, seen  []dispute
	insufficient bool

	mu      sync.Mutex
	claims  []*examined
	sent    int
	failure error
}

// examined is a claim with what the checks have found.
type examined struct {
	text  string
	cited []*passages.Passage
	done  bool
	drop  Drop
}

// newReview returns a review of an empty draft.
func newReview(
	ctx context.Context, orders models.Models, brief *composing.Brief, send func(answers.Claim) error,
) *review {
	made := &review{
		ctx: ctx, models: orders, brief: brief, send: send, evidence: map[wire.ID]*passages.Passage{},
		known: recorded(brief.Evidence, brief.Today),
	}
	for index := range brief.Evidence {
		made.evidence[brief.Evidence[index].ID] = &brief.Evidence[index]
	}
	return made
}

// released returns the passages behind IDs that a model has named, and whether all of them were released.
func (r *review) released(ids []string) (found []*passages.Passage, all bool) {
	all = true
	for _, id := range ids {
		passage, known := r.evidence[wire.ID(id)]
		if !known {
			all = false
		} else if !slices.Contains(found, passage) {
			found = append(found, passage)
		}
	}
	return found, all
}

// Begin implements composing.Listener.
func (r *review) Begin(insufficient bool, contradiction *composing.Contradiction) {
	r.insufficient, r.seen = insufficient, r.reported(contradiction)
}

// Claim implements composing.Listener. It does not wait for the check.
func (r *review) Claim(claim composing.Claim) {
	cited, all := r.released(claim.Passages)
	one := &examined{text: claim.Text, cited: cited}
	r.mu.Lock()
	r.claims = append(r.claims, one)
	r.mu.Unlock()
	switch {
	case r.insufficient:
		r.finish(one, Disclaimed, nil)
		return
	case !all:
		r.finish(one, Invented, nil)
		return
	}
	r.group.Go(func() {
		drop, err := r.supported(r.ctx, one.text, one.cited)
		r.finish(one, drop, err)
	})
}

// finish notes the result of a check and sends what can go out. The first failure ends everything.
func (r *review) finish(one *examined, drop Drop, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one.done, one.drop = true, drop
	if r.failure != nil {
		return
	}
	if err == nil {
		err = r.flush()
	}
	if err != nil {
		r.failure = err
		r.end(err)
	}
}

// failed returns why the checks could not be completed.
func (r *review) failed() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failure
}

// waits reports whether all claims have to wait until the draft is complete: two sources that count the same
// contradict each other. If a later claim rests on one of them, there is no answer at all.
func (r *review) waits() bool {
	tied := func(each dispute) bool { return each.tied() }
	return slices.ContainsFunc(r.known, tied) || slices.ContainsFunc(r.seen, tied)
}

// flush sends the claims that are checked, in their order. The caller holds the lock.
func (r *review) flush() error {
	if r.waits() {
		return nil
	}
	for ; r.sent < len(r.claims) && r.claims[r.sent].done; r.sent++ {
		one := r.claims[r.sent]
		if one.drop != "" || r.outranked(one) {
			continue
		}
		if err := r.send(one.claim()); err != nil {
			return err
		}
	}
	return nil
}

// outranked reports whether a claim rests on the lower side of a contradiction.
func (r *review) outranked(one *examined) bool {
	holds := func(each dispute) bool { return each.lower.holds(one.cited) }
	return slices.ContainsFunc(r.known, holds) || slices.ContainsFunc(r.seen, holds)
}

// claim returns the claim as the answer has it. It is as strong as its weakest passage.
func (e *examined) claim() answers.Claim {
	made := answers.Claim{Text: e.text}
	for _, passage := range e.cited {
		made.Citations = append(made.Citations, passage.Citation())
		made.Status = answers.Weaker(made.Status, passage.Status)
	}
	return made
}
