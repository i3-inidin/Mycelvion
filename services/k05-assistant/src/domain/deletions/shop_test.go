// Answers and a library that a test of the comparison holds in its hands.

package deletions_test

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// shop is everything around a comparison.
type shop struct {
	// kept are the answers, which are listed in parts. Each source has a claim of its own.
	kept [][]deletions.Quoting
	// lost and unknown are the references that are not in force.
	lost, unknown []wire.ID
	// silent is the reference about which K09 does not answer.
	silent wire.ID
	broken error
	// stuck are answers that cannot be changed, and busy those that another instance has.
	stuck, busy []wire.ID
	// asking is what the test does while K09 is asked.
	asking func()
	// faster is what another instance does before this one decides.
	faster func()
	chain  error

	asked   [][]wire.ID
	noted   []wire.ID
	tried   []wire.ID
	entries []string
}

func (s *shop) Cited(_ context.Context, after wire.ID, _ int) ([]deletions.Quoting, error) {
	for index, part := range s.kept {
		if after == "" {
			return part, nil
		}
		if part[len(part)-1].Answer == after && index+1 < len(s.kept) {
			return s.kept[index+1], nil
		}
	}
	return nil, nil
}

func (s *shop) Note(_ context.Context, gone ...deletions.Loss) error {
	for _, each := range gone {
		s.noted = append(s.noted, each.Source)
	}
	return s.broken
}

func (s *shop) Withhold(_ context.Context, _, id wire.ID, decide deletions.Decision) (err error) {
	if s.tried = append(s.tried, id); slices.Contains(s.stuck, id) {
		return errStuck
	}
	if slices.Contains(s.busy, id) {
		return deletions.ErrBusy
	}
	if s.faster != nil {
		s.faster()
	}
	s.each(func(kept *deletions.Quoting) {
		if kept.Answer != id {
			return
		}
		var whole answers.Answer
		for _, each := range kept.Sources {
			whole.Claims = append(whole.Claims, answers.Claim{Citations: []answers.Citation{{Original: each}}})
		}
		var next []wire.ID
		if next, err = decide(whole, kept.Withheld); err == nil {
			kept.Withheld = next
		}
	})
	return err
}

func (s *shop) Withheld(context.Context) (deletions.Withheld, error) {
	var found deletions.Withheld
	s.each(func(kept *deletions.Quoting) {
		if len(kept.Withheld) > 0 {
			found.Answers++
			found.Sources += len(kept.Withheld)
		}
	})
	return found, s.broken
}

// each goes through all answers.
func (s *shop) each(take func(kept *deletions.Quoting)) {
	for _, part := range s.kept {
		for index := range part {
			take(&part[index])
		}
	}
}

func (s *shop) Standing(_ context.Context, cited []wire.ID) (found deletions.Standing, err error) {
	if slices.Contains(cited, s.silent) {
		return found, errDown
	}
	s.asked = append(s.asked, cited)
	if s.asking != nil {
		s.asking()
	}
	for _, each := range cited {
		if slices.Contains(s.lost, each) {
			found.Lost = append(found.Lost, deletions.Loss{Source: each, Reason: deletions.StatementEnded})
		}
		if slices.Contains(s.unknown, each) {
			found.Unknown = append(found.Unknown, each)
		}
	}
	return found, nil
}

func (s *shop) ClaimsShifted(_ context.Context, conversation wire.ID, withheld, back deletions.Portion) error {
	if s.chain != nil {
		return s.chain
	}
	if len(withheld.Sources) > 0 {
		s.entries = append(s.entries, fmt.Sprintf("%s withheld %v %d", conversation, withheld.Sources, withheld.Claims))
	}
	if len(back.Sources) > 0 {
		s.entries = append(s.entries, fmt.Sprintf("%s given back %v %d", conversation, back.Sources, back.Claims))
	}
	return nil
}

// errStuck is a failure that is about one answer only.
var errStuck = errors.New("stuck")

// passing says of the failures of the test which ones are not about one answer.
func passing(err error) bool { return errors.Is(err, errDown) }

// comparison returns one that is always due.
func (s *shop) comparison() *deletions.Comparison {
	return deletions.NewComparison(s, s, s, passing, 0)
}

// answer returns a kept answer.
func answer(id wire.ID, sources ...wire.ID) deletions.Quoting {
	return deletions.Quoting{Conversation: "talk", Answer: id, Sources: sources}
}

// one returns answers that are listed in one part.
func one(kept ...deletions.Quoting) [][]deletions.Quoting { return [][]deletions.Quoting{kept} }
