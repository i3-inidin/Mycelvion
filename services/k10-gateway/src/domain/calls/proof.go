// What the evidence chain learns about a call, and when (I-03, K10 LLD 3.6): before a provider gets
// anything, and before the caller has the whole answer.

package calls

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// entry returns an entry with what is the same for all attempts of the call.
func (r *run) entry() Entry {
	return Entry{
		Task: r.call.Task, DataClass: r.call.DataClass, Rules: r.route.Rules, Prompt: r.call.Prompt,
		Fallbacks: len(r.entries),
	}
}

// announce proves that a provider gets the call, before it gets anything. Without the confirmation nothing
// leaves. From then on the provider may have the data, so the call gets an end as well, whatever happens.
// Therefore somebody who leaves in the meantime does not end the writing: the entry could be there, and
// nobody would know its place.
func (r *run) announce(ctx context.Context, candidate routing.Candidate) error {
	hash, err := r.task.sent(candidate)
	if err != nil {
		return err
	}
	entry := r.entry()
	entry.Model, entry.Provider, entry.Masked = candidate.Model.ID, candidate.Provider.ID, !candidate.Unmasked()
	r.open = entry
	entry.Result, entry.Sent = handedOver, hash
	ctx, end := afterwards(ctx)
	defer end()
	place, err := r.Chain.Begin(ctx, entry)
	if err != nil {
		return err
	}
	r.open.RefersTo, r.sent = place.Form(), &place
	return nil
}

// refuse ends a call that no provider has got.
func (r *run) refuse(ctx context.Context, reason string) error {
	entry := r.entry()
	entry.Result, entry.Reason = refused, reason
	r.entries, r.failure = append(r.entries, entry), r.Problems.New(reason)
	_, err := r.finish(ctx)
	return err
}

// finish gives back what is reserved and not needed, and proves the ends of all attempts together. That has
// to be done however the call ended.
func (r *run) finish(ctx context.Context) (*Done, error) {
	ctx, end := afterwards(ctx)
	defer end()
	if r.held != nil {
		r.Budgets.Release(ctx, r.held.id)
	}
	step := r.call.Step.End(r.failure)
	if len(r.entries) == 0 && step == nil {
		return nil, r.failure
	}
	left := names(r.left)
	for index := range r.entries {
		r.entries[index].LeftOut = left
	}
	proofs, err := r.Chain.End(ctx, r.entries, step)
	if err != nil {
		return nil, r.unproven(ctx, err)
	}
	// The caller gets the entry about the last model, or that about the step if no model was asked.
	proof := proofs[max(len(r.entries), 1)-1]
	if r.failure != nil {
		// The problem can be that of a halt, which all calls share.
		failure := *r.failure
		failure.Evidence = &proof
		return nil, &failure
	}
	r.done.Evidence = proof
	return r.done, nil
}

// unproven returns the problem of a call whose end the chain has not confirmed; its caller gets no answer.
// When a provider may have the data, the problem says so and names the entry that proves it. If the token can
// be the reason, K10 writes the ends and the result of a step on its own account, so that they are not missing.
// They name nobody; the entries that they end do.
func (r *run) unproven(ctx context.Context, err error) error {
	cause := r.Problems.From(err)
	failure := *cause
	if r.sent != nil {
		failure = *r.Problems.New("halted.call_unproven", because(cause), problem.WithEvidence(*r.sent))
	}
	step := r.call.Step.End(&failure)
	if !errors.Is(err, ErrToken) || r.sent == nil && step == nil {
		return &failure
	}
	own, end := callctx.OnOwnAccount(ctx)
	defer end()
	written := fmt.Errorf("K10 has written the end on its own account: %w", err)
	if _, alone := r.Chain.End(own, r.entries, step); alone != nil {
		written = errors.Join(err, alone)
	}
	problem.WithCause(written)(&failure)
	return &failure
}
