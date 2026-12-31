// The answer to a question: search, look-up in one state of the metadata, decision, release (4.1).

package retrieval

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// search is the work on one question.
type search struct {
	*Service
	*stock
	question Question
	now      time.Time
	// silent has the standards of the sources that did not answer about single items.
	silent map[string]bool
	// searched says how the indexes were searched. It is empty when none was asked and when none answered.
	searched string
	// short says that the full-text index did not answer. Only that one has every passage.
	short bool
}

// hit is a passage that exists: its text is the one that the metadata know, and its object is in the
// state that the index shows. It belongs to an item, or it is a statement.
type hit struct {
	lead
	known knowledge.KnownPassage
	item  *item
	said  *said
}

// whole returns that about which K03 decides.
func (h *hit) whole() readable {
	if h.said != nil {
		return h.said
	}
	return h.item
}

// Search answers a question with the passages that fit best among those the person may read. Nothing
// found and nothing allowed look the same, also by the time that the answer takes.
func (s *Service) Search(ctx context.Context, reader Reader, question Question) (*Result, error) {
	came := time.Now()
	asked := &search{Service: s, question: question, now: came, silent: map[string]bool{}}
	if err := asked.reach(ctx, reader); err != nil {
		return nil, err
	}
	result, err := asked.answer(ctx, reader)
	if err != nil {
		return nil, err
	}
	if len(result.Evidence) == 0 {
		return result, wait(ctx, came)
	}
	return result, nil
}

// reach finds out what the reader can reach with the question.
func (s *search) reach(ctx context.Context, reader Reader) (err error) {
	if s.stock, err = s.Service.stock(ctx, reader, s.question.Spaces); err == nil && s.question.OnlyStatements {
		clear(s.sources)
	}
	return err
}

// answer carries out the steps in their order.
func (s *search) answer(ctx context.Context, reader Reader) (*Result, error) {
	leads, err := s.find(ctx)
	if err != nil {
		return nil, err
	}
	hits, err := s.lookUp(ctx, reader, leads)
	if err != nil {
		return nil, err
	}
	decided, err := decide(ctx, s.Rights, wholes(hits))
	if err != nil {
		return nil, err
	}
	allowed := []release{}
	for _, hit := range hits {
		if decided.allows(hit.whole()) {
			allowed = append(allowed, release{hit: hit, described: hit.entry.Described})
		}
	}
	if err := s.relate(ctx, reader, allowed); err != nil {
		return nil, err
	}
	there, watermark, err := s.last(ctx, allowed)
	if err != nil {
		return nil, err
	}
	released := s.best(there)
	result := &Result{
		Snapshot: Snapshot{Generation: s.in.Generation, Watermark: watermark}, Searched: s.searched,
	}
	result.Completeness, result.Missing = s.coverage()
	if len(released) > 0 {
		result.Snapshot.Policy = decided.batch.PolicyVersion
	}
	result.Evidence, err = s.prove(ctx, released, proof{
		decided: decided, words: s.question.Words, generation: s.in.Generation, now: time.Now(),
	})
	return result, err
}

// best returns the best of the passages that the person may read, as many as they want.
func (s *search) best(allowed []release) (chosen []release) {
	for _, each := range allowed {
		if len(chosen) < s.question.Limit && s.confirmed(each.hit) {
			chosen = append(chosen, each)
		}
	}
	return chosen
}

// lookUp returns the passages that the metadata know as the index has them. Everything is read in one
// state, which also says again which sources and spaces there are.
func (s *search) lookUp(ctx context.Context, reader Reader, leads []lead) (hits []*hit, err error) {
	if len(leads) == 0 {
		return nil, nil
	}
	in, passages, told := s.in, []wire.ID{}, []wire.ID{}
	for _, each := range leads {
		if each.isStatement() {
			told = append(told, each.entry.Passage.ID)
		} else {
			passages = append(passages, each.entry.Passage.ID)
		}
	}
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		if err := s.reach(ctx, reader); err != nil {
			return err
		}
		s.in = in
		known, err := s.Records.Passages(ctx, in, passages)
		if err != nil {
			return err
		}
		var objects []wire.ID
		for _, passage := range known {
			objects = append(objects, passage.Passage.Object)
		}
		slices.Sort(objects)
		items, err := s.items(ctx, s.stock, slices.Compact(objects))
		if err != nil {
			return err
		}
		statements, err := s.statements(ctx, s.stock, told)
		if err != nil {
			return err
		}
		for _, each := range leads {
			found := &hit{lead: each, known: known[each.entry.Passage.ID], said: statements[each.entry.Passage.ID]}
			found.item = items[found.known.Passage.Object]
			if s.fits(ctx, found) {
				hits = append(hits, found)
			}
		}
		return nil
	})
	return hits, err
}

// fits reports whether a passage from the index is in force as it is there. A passage of a state that has
// been replaced meanwhile, or with a title that has changed, is not.
func (s *search) fits(ctx context.Context, found *hit) bool {
	if found.isStatement() {
		return s.stands(ctx, found)
	}
	if found.item == nil || !found.known.Current || found.known.Passage.Revision != found.item.Revision {
		return false
	}
	if described, err := found.entry.Described.Hash(); err != nil || described != found.item.Described {
		return false
	}
	return s.genuine(ctx, found.entry, found.known)
}

// confirmed reports whether the person may read a passage now that K03 allows it. Sources cannot be asked
// yet, so an item that needs it is left out, and its source counts as one that did not answer. A statement
// has no source that could confirm anything.
func (s *search) confirmed(wanted *hit) bool {
	if wanted.said != nil || wanted.item.current(s.now) {
		return true
	}
	if wanted.item.source.AsksLive() {
		s.silent[wanted.item.source.Standard] = true
	}
	return false
}

// coverage says which sources answered. Whoever reads it learns something about sources, never about
// what was left out (4.2). The statements of the knowledge spaces count as a source of their own.
func (s *search) coverage() (Completeness, []string) {
	all := &tally{missing: s.silent}
	indexed, heard := s.question.Mode != OnlyLive, !s.short || s.searched != ""
	for _, source := range s.sources {
		if indexed && source.Mode != knowledge.LiveOnly {
			all.count(source.Standard, heard, !s.short && s.ready(source, s.now))
		}
		// The search in sources is not built yet, so none of them answers.
		if s.question.Mode != OnlyIndex && (source.Mode == knowledge.LiveOnly || source.AsksLive()) {
			all.count(source.Standard, false, false)
		}
	}
	if indexed && len(s.rooms) > 0 {
		all.count(ownStandard, heard, !s.short)
	}
	switch {
	case all.asked && !all.answered:
		return Unavailable, nil
	case len(all.missing) > 0:
		return Partial, sorted(all.missing)
	}
	return Complete, nil
}

// tally is what has become of the sources that a question reaches.
type tally struct {
	asked, answered bool
	// missing has the standards of those that did not answer with everything they have.
	missing map[string]bool
}

// count adds a source that was asked: whether it answered at all, and whether with everything it has.
func (t *tally) count(standard string, answered, whole bool) {
	t.asked, t.answered = true, t.answered || answered
	if !whole {
		t.missing[standard] = true
	}
}

// sorted returns the names in a set.
func sorted(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// wholes returns the items and statements of the passages, each once and in the order of the passages.
func wholes(hits []*hit) (all []readable) {
	for _, hit := range hits {
		if whole := hit.whole(); !slices.Contains(all, whole) {
			all = append(all, whole)
		}
	}
	return all
}
