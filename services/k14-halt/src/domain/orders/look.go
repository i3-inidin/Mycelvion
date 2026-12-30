// Who sees halts with their people and texts: whoever may order or release them (K14 LLD 3.2).

package orders

import (
	"context"
	"math"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// portion is how many halts K03 decides about in one question.
const portion = 200

// sight says which halts a person may see.
type sight struct {
	subjects map[Subject]bool
	// denial is the answer to a person who may do nothing with halts at all.
	denial error
}

// sees reports whether the person may see a halt. K14's own halts name nobody; whoever may do anything
// with halts sees them.
func (s sight) sees(halt *halts.Halt) bool {
	return s.subjects[subjectOf(halt)] || (halt.Scope == halts.System && len(s.subjects) > 0)
}

// Get returns one halt with its signed release.
func (s *Service) Get(ctx context.Context, call callctx.Call, id wire.ID) (halts.Halt, error) {
	if err := personal(call); err != nil {
		return halts.Halt{}, err
	}
	halt, err := s.find(ctx, id)
	if err != nil {
		return halts.Halt{}, err
	}
	seen, err := s.look(ctx, call, []halts.Halt{halt})
	switch {
	case err != nil:
		return halts.Halt{}, err
	case !seen.sees(&halt):
		return halts.Halt{}, seen.denial
	}
	return halt, nil
}

// List returns the halts in a phase, or in any, that a person may see: the newest first, and at most
// limit of them.
func (s *Service) List(ctx context.Context, call callctx.Call, phase halts.Phase, limit int) ([]halts.Halt, error) {
	if err := personal(call); err != nil {
		return nil, err
	}
	var left []halts.Halt
	err := s.Ledger.Read(ctx, func(book *halts.Book) { left = book.Halts(phase, math.MaxInt) })
	if err != nil {
		return nil, err
	}
	found, anything := []halts.Halt{}, false
	for {
		next := left[:min(portion, len(left))]
		left = left[len(next):]
		seen, err := s.look(ctx, call, next)
		if err != nil {
			return nil, err
		}
		anything = anything || len(seen.subjects) > 0
		for _, halt := range next {
			if seen.sees(&halt) {
				found = append(found, unsigned(halt))
			}
		}
		switch {
		case len(found) >= limit:
			return found[:limit], nil
		case len(left) == 0 && !anything:
			return nil, seen.denial
		case len(left) == 0:
			return found, nil
		}
	}
}

// look finds out which of some halts a person may see. It also asks K03 for every scope, so that K14
// knows what the person may halt while K03 is away.
func (s *Service) look(ctx context.Context, call callctx.Call, found []halts.Halt) (sight, error) {
	scopes := scopesIn(call.Token.Area)
	asked := slices.Clone(scopes)
	for index := range found {
		if subject := subjectOf(&found[index]); subject.Scope != halts.System && !slices.Contains(asked, subject) {
			asked = append(asked, subject)
		}
	}
	orderable, verdict, err := s.Authority.DecideAll(ctx, ToOrder, asked)
	if err != nil {
		return s.recall(ctx, call, asked, err)
	}
	if err := s.learn(ctx, call, verdict, scopes, orderable); err != nil {
		return sight{}, err
	}
	releasable, verdict, err := s.Authority.DecideAll(ctx, ToRelease, asked)
	if err != nil {
		return s.recall(ctx, call, asked, err)
	}
	seen := sight{map[Subject]bool{}, denied(verdict)}
	for index, subject := range asked {
		if orderable[index] || releasable[index] {
			seen.subjects[subject] = true
		}
	}
	return seen, nil
}

// scopesIn returns the subjects that stand for whole scopes. Of the areas a person can have a role only
// for their own.
func scopesIn(area wire.Area) []Subject {
	subjects := make([]Subject, len(halts.Orderable))
	for index, scope := range halts.Orderable {
		subjects[index].Scope = scope
		if scope == halts.Area {
			subjects[index].Target = string(area)
		}
	}
	return subjects
}

// recall returns what a person may see by the roles that K14 remembers, because K03 has not decided.
// Without a role the missing decision is the answer.
func (s *Service) recall(
	ctx context.Context, call callctx.Call, asked []Subject, missing error,
) (sight, error) {
	if refuses(missing) {
		return sight{}, missing
	}
	seen := sight{map[Subject]bool{}, missing}
	err := s.Ledger.Read(ctx, func(book *halts.Book) {
		for _, subject := range asked {
			if _, known := roleFor(book, call.Token, subject); known {
				seen.subjects[subject] = true
			}
		}
	})
	if err == nil && len(seen.subjects) == 0 {
		err = missing
	}
	return seen, err
}
