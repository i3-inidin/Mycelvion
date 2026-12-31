// What is held back because K09 does not know it, and what is given back.

package deletions

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

// Portion is a number of claims with the sources that are the reason of a change. Without sources there is no
// change.
type Portion struct {
	Sources []wire.ID
	Claims  int
}

// Proofs are the entries about claims that are held back, in the evidence chain (K13).
type Proofs interface {
	// ClaimsShifted writes which claims of a conversation are held back from now on, and which ones are given
	// out again: all of it or nothing, and in one call, because an answer is locked meanwhile.
	ClaimsShifted(ctx context.Context, conversation wire.ID, withheld, givenBack Portion) error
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
	if len(added)+len(back) == 0 {
		return nil
	}
	most := without(slices.Concat(before, added))
	return c.proofs.ClaimsShifted(
		ctx, conversation, Portion{added, most - without(before)}, Portion{back, most - without(next)},
	)
}
