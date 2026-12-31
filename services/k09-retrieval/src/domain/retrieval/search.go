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
// state that the index shows.
type hit struct {
	lead
	known knowledge.KnownPassage
	item  *item
}

// Search answers a question with the passages that fit best among those the person may read. Nothing
// found and nothing allowed look the same, also by the time that the answer takes.
func (s *Service) Search(ctx context.Context, reader Reader, question Question) (*Result, error) {
	came := time.Now()
	reached, err := s.stock(ctx, reader, question.Spaces)
	if err != nil {
		return nil, err
	}
	if question.OnlyStatements {
		clear(reached.sources)
	}
	asked := &search{Service: s, stock: reached, question: question, now: came, silent: map[string]bool{}}
	result, err := asked.answer(ctx, reader)
	if err != nil {
		return nil, err
	}
	if len(result.Evidence) == 0 {
		return result, wait(ctx, came)
	}
	return result, nil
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
	decided, err := decide(ctx, s.Rights, itemsOf(hits))
	if err != nil {
		return nil, err
	}
	left, watermark, err := s.left(ctx, itemsOf(hits))
	if err != nil {
		return nil, err
	}
	var released []release
	for _, hit := range hits {
		allowed := decided.allows(hit.item) && left[hit.item.ID]
		if len(released) < s.question.Limit && allowed && s.confirmed(hit.item) {
			released = append(released, release{hit: hit, described: hit.entry.Described})
		}
	}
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

// lookUp returns the passages that the metadata know as the index has them. Everything is read in one
// state, which also says again which sources there are.
func (s *search) lookUp(ctx context.Context, reader Reader, leads []lead) (hits []*hit, err error) {
	if len(leads) == 0 {
		return nil, nil
	}
	in, ids := s.in, make([]wire.ID, len(leads))
	for index, each := range leads {
		ids[index] = each.entry.Passage.ID
	}
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		if s.stock, err = s.Service.stock(ctx, reader, s.question.Spaces); err != nil {
			return err
		}
		s.in = in
		known, err := s.Records.Passages(ctx, in, ids)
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
		for index, each := range leads {
			found := &hit{lead: each, known: known[ids[index]]}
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
	if found.item == nil || !found.known.Current || found.known.Passage.Revision != found.item.Revision {
		return false
	}
	if described, err := found.entry.Described.Hash(); err != nil || described != found.item.Described {
		return false
	}
	return s.genuine(ctx, found.entry, found.known)
}

// confirmed reports whether the person may read an item now that K03 allows it. Sources cannot be asked
// yet, so an item that needs it is left out, and its source counts as one that did not answer.
func (s *search) confirmed(wanted *item) bool {
	if wanted.current(s.now) {
		return true
	}
	if wanted.source.AsksLive() {
		s.silent[wanted.source.Standard] = true
	}
	return false
}

// coverage says which sources answered. Whoever reads it learns something about sources, never about
// what was left out (4.2).
func (s *search) coverage() (Completeness, []string) {
	missing, asked, answered := s.silent, 0, 0
	for _, source := range s.sources {
		if s.question.Mode != OnlyLive && source.Mode != knowledge.LiveOnly {
			asked++
			if !s.short || s.searched != "" {
				answered++
			}
			if s.short || !s.ready(source, s.now) {
				missing[source.Standard] = true
			}
		}
		// The search in sources is not built yet, so none of them answers.
		if s.question.Mode != OnlyIndex && (source.Mode == knowledge.LiveOnly || source.AsksLive()) {
			asked++
			missing[source.Standard] = true
		}
	}
	switch {
	case asked > 0 && answered == 0:
		return Unavailable, nil
	case len(missing) > 0:
		return Partial, sorted(missing)
	}
	return Complete, nil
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

// itemsOf returns the items of the passages, each once and in the order of the passages.
func itemsOf(hits []*hit) []*item {
	var items []*item
	for _, hit := range hits {
		if !slices.Contains(items, hit.item) {
			items = append(items, hit.item)
		}
	}
	return items
}
