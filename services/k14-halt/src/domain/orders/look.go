// Who sees halts with their people and texts: whoever may order or release them (K14 LLD 3.2).

package orders

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// portion is how many halts K03 decides about in one question.
const portion = 200

// Page says which halts a person wants to have.
type Page struct {
	// Phase is where the halts are, or empty for all.
	Phase halts.Phase
	// Before is the last halt of the page before, or empty for the first page.
	Before wire.ID
	// Limit is the most that a page can have. One with fewer is the last.
	Limit int
}

// Scopes is what a person may do at the moment (k14.halt.v1, HaltScopes).
type Scopes struct {
	// Decided says that K03 has said this, and not a remembered role.
	Decided bool          `json:"decided"`
	Order   []halts.Scope `json:"order"`
	Release []halts.Scope `json:"release"`
}

// rights is what a person may do with some subjects, each at its index.
type rights struct {
	decided               bool
	orderable, releasable []bool
	// denial is the answer to a person who may do nothing with halts at all.
	denial error
}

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

// List returns a page of the halts that a person may see, the newest first.
func (s *Service) List(ctx context.Context, call callctx.Call, page Page) ([]halts.Halt, error) {
	if err := personal(call); err != nil {
		return nil, err
	}
	left, err := s.older(ctx, call, page)
	if err != nil {
		return nil, err
	}
	// Whoever has had a page may see halts, also when none is left.
	found, anything := []halts.Halt{}, page.Before != ""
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
		case len(found) >= page.Limit:
			return found[:page.Limit], nil
		case len(left) == 0 && !anything:
			return nil, seen.denial
		case len(left) == 0:
			return found, nil
		}
	}
}

// older returns all halts after a page.
func (s *Service) older(ctx context.Context, call callctx.Call, page Page) ([]halts.Halt, error) {
	if page.Before != "" {
		// Nobody learns from a page that there is a halt which they may not see.
		if _, err := s.Get(ctx, call, page.Before); err != nil {
			return nil, err
		}
	}
	var found []halts.Halt
	known := false
	err := s.Ledger.Read(ctx, func(book *halts.Book) { found, known = book.Older(page.Before, page.Phase) })
	if err == nil && !known {
		err = halts.Unknown
	}
	return found, err
}

// Scopes returns what a person may halt and release at the moment.
func (s *Service) Scopes(ctx context.Context, call callctx.Call) (Scopes, error) {
	if err := personal(call); err != nil {
		return Scopes{}, err
	}
	allowed, err := s.rightsTo(ctx, call, nil)
	if err != nil {
		return Scopes{}, err
	}
	found := Scopes{allowed.decided, []halts.Scope{}, []halts.Scope{}}
	for index, scope := range halts.Orderable {
		if allowed.orderable[index] {
			found.Order = append(found.Order, scope)
		}
		if allowed.releasable[index] {
			found.Release = append(found.Release, scope)
		}
	}
	if len(found.Order)+len(found.Release) == 0 {
		return Scopes{}, allowed.denial
	}
	return found, nil
}

// look finds out which of some halts a person may see.
func (s *Service) look(ctx context.Context, call callctx.Call, found []halts.Halt) (sight, error) {
	known := scopesIn(call.Token.Area)
	var others []Subject
	for index := range found {
		subject := subjectOf(&found[index])
		if subject.Scope != halts.System && !slices.Contains(known, subject) {
			known, others = append(known, subject), append(others, subject)
		}
	}
	allowed, err := s.rightsTo(ctx, call, others)
	if err != nil {
		return sight{}, err
	}
	seen := sight{map[Subject]bool{}, allowed.denial}
	for index, subject := range known {
		if allowed.orderable[index] || allowed.releasable[index] {
			seen.subjects[subject] = true
		}
	}
	return seen, nil
}

// rightsTo returns what a person may do with whole scopes, in the order of halts.Orderable, and then
// with some other subjects. It asks K03 for every scope each time, so that K14 knows what the person may
// halt while K03 is away.
func (s *Service) rightsTo(ctx context.Context, call callctx.Call, others []Subject) (rights, error) {
	scopes := scopesIn(call.Token.Area)
	asked := slices.Concat(scopes, others)
	orderable, verdict, err := s.Authority.DecideAll(ctx, ToOrder, asked)
	if err != nil {
		return s.recall(ctx, call, asked, err)
	}
	if err := s.learn(ctx, call, verdict, scopes, orderable); err != nil {
		return rights{}, err
	}
	releasable, verdict, err := s.Authority.DecideAll(ctx, ToRelease, asked)
	if err != nil {
		return s.recall(ctx, call, asked, err)
	}
	return rights{true, orderable, releasable, denied(verdict)}, nil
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

// recall returns what a person may halt by the roles that K14 remembers, because K03 has not decided;
// nobody releases anything with a role. Without one the missing decision is the answer.
func (s *Service) recall(
	ctx context.Context, call callctx.Call, asked []Subject, missing error,
) (rights, error) {
	if refuses(missing) {
		return rights{}, missing
	}
	allowed := rights{false, make([]bool, len(asked)), make([]bool, len(asked)), missing}
	err := s.Ledger.Read(ctx, func(book *halts.Book) {
		for index, subject := range asked {
			_, allowed.orderable[index] = roleFor(book, call.Token, subject)
		}
	})
	if err == nil && !slices.Contains(allowed.orderable, true) {
		err = missing
	}
	return allowed, err
}
