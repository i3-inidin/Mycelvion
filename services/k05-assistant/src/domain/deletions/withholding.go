// What is held back because K09 does not know it, and what is given back.

package deletions

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

// Proofs are the entries about claims that are held back, in the evidence chain (K13).
type Proofs interface {
	// ClaimsWithheld writes that claims of a conversation are held back because of these sources.
	ClaimsWithheld(ctx context.Context, conversation wire.ID, sources []wire.ID, claims int) error
	// ClaimsGivenBack writes that they are given out again.
	ClaimsGivenBack(ctx context.Context, conversation wire.ID, sources []wire.ID, claims int) error
}

// view is what K09 has said about everything that some answers cite.
type view struct{ lost, unknown map[wire.ID]bool }

// holds returns because of which sources of an answer something has to be held back: those that K09 does not
// know. What was held back before and is gone now stays so until the cleaner takes it out.
func (v view) holds(sources, before []wire.ID) []wire.ID {
	var next []wire.ID
	for _, source := range sources {
		if v.unknown[source] || v.lost[source] && slices.Contains(before, source) {
			next = append(next, source)
		}
	}
	return next
}

// withhold holds back what rests on sources that K09 does not know, and gives back what rests on those that it
// knows again. Whether there is anything to do is seen in the list; what is done is decided with the answer as it
// is then, because another instance can have been faster.
func (c *Comparison) withhold(ctx context.Context, which Quoting, now view) error {
	if slices.Equal(now.holds(which.Sources, which.Withheld), which.Withheld) {
		return nil
	}
	return c.citations.Withhold(ctx, which.Conversation, which.Answer,
		func(whole answers.Answer, before []wire.ID) ([]wire.ID, error) {
			next := now.holds(whole.Originals(), before)
			return next, c.prove(ctx, which.Conversation, whole, before, next)
		})
}

// prove writes into the evidence chain what changes for an answer, if anything does. A source that the answer
// does not cite any more changes nothing.
func (c *Comparison) prove(
	ctx context.Context, conversation wire.ID, whole answers.Answer, before, next []wire.ID,
) error {
	without := func(sources []wire.ID) int { return whole.Withhold(sources).WithheldClaims }
	cited := whole.Originals()
	added := slices.DeleteFunc(slices.Clone(next), func(each wire.ID) bool { return slices.Contains(before, each) })
	back := slices.DeleteFunc(slices.Clone(before), func(each wire.ID) bool {
		return slices.Contains(next, each) || !slices.Contains(cited, each)
	})
	most := without(slices.Concat(before, added))
	if len(added) > 0 {
		if err := c.proofs.ClaimsWithheld(ctx, conversation, added, most-without(before)); err != nil {
			return err
		}
	}
	if len(back) == 0 {
		return nil
	}
	return c.proofs.ClaimsGivenBack(ctx, conversation, back, most-without(next))
}
