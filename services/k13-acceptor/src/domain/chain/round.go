// One round: entries get their places, are written, and everybody gets an answer (K13 LLD 3.1).

package chain

import (
	"context"
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
)

// plan is what a round is going to write.
type plan struct {
	head   Head
	placed []Placed
	// results holds the answer to each submission, valid once the entries are written.
	results []result
	// known holds the entries of all keys the round has met, old and new.
	known map[Key]Placed
}

// round writes the new entries of submissions and answers all of them. After an error nobody knows
// which entries were written, so everybody gets the halt.
func (c *Chain) round(ctx context.Context, submissions []*submission) error {
	// A round that has begun is finished even when the unit ends meanwhile.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stepLimit)
	defer cancel()
	made, err := c.plan(ctx, submissions)
	if err == nil {
		err = c.store(ctx, made.placed)
	}
	if err != nil {
		for _, waiting := range submissions {
			waiting.result <- result{err: haltFor(err)}
		}
		return err
	}
	c.mu.Lock()
	c.head = made.head
	c.mu.Unlock()
	c.hear(made.placed)
	for index, waiting := range submissions {
		waiting.result <- made.results[index]
	}
	return nil
}

// store writes entries to the index first and then to the log, so that a round is never half in the
// log without anybody knowing the rest.
func (c *Chain) store(ctx context.Context, placed []Placed) error {
	if len(placed) == 0 {
		return nil
	}
	if err := c.index.Reserve(ctx, placed); err != nil {
		return err
	}
	contents := make([][]byte, len(placed))
	for index, each := range placed {
		contents[index] = each.Content
	}
	return c.tree.Append(ctx, placed[0].Sequence, contents)
}

// plan gives the entries of submissions their places behind the head.
func (c *Chain) plan(ctx context.Context, submissions []*submission) (*plan, error) {
	made := &plan{head: c.Head(), known: map[Key]Placed{}}
	var keys []Key
	for _, waiting := range submissions {
		for _, draft := range waiting.drafts {
			keys = append(keys, keyOf(draft))
		}
	}
	all, err := c.epochs()
	if err != nil {
		return nil, err
	}
	// The key of an entry that was lost is free again: the entry gets a new place in this epoch.
	for _, each := range all {
		used, err := each.used(ctx, keys)
		if err != nil {
			return nil, err
		}
		maps.Copy(made.known, used)
	}
	for _, waiting := range submissions {
		answer := result{err: c.admits(waiting.drafts)}
		if answer.err == nil {
			answer = made.take(waiting)
		}
		made.results = append(made.results, answer)
	}
	return made, nil
}

// used returns the entries of an epoch that have one of the keys.
func (e confirmed) used(ctx context.Context, keys []Key) (map[Key]Placed, error) {
	places, err := e.index.Find(ctx, e.size, keys)
	if err != nil {
		return nil, err
	}
	stored := make(map[uint64]Placed, len(places))
	for _, part := range sections(slices.Sorted(maps.Values(places))) {
		placed, err := e.read(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, each := range placed {
			stored[each.Sequence] = each
		}
	}
	found := make(map[Key]Placed, len(places))
	for key, sequence := range places {
		found[key] = stored[sequence]
	}
	return found, nil
}

// take gives the entries of one submission their places, or none of them.
func (p *plan) take(waiting *submission) result {
	if err := waiting.ctx.Err(); err != nil {
		return result{err: err}
	}
	unsure, conflict := p.compare(waiting)
	if conflict {
		return result{err: ErrConflict}
	}
	if len(unsure) > 0 {
		return result{unsure: unsure}
	}
	head, placed, places := p.head, p.placed, make([]Place, len(waiting.drafts))
	var added []Key
	for index, draft := range waiting.drafts {
		key := keyOf(draft)
		if _, used := p.known[key]; !used {
			next, err := put(head, draft, waiting.parts[index])
			if err != nil {
				for _, each := range added {
					delete(p.known, each)
				}
				return result{err: err}
			}
			head, placed = Head{next.Sequence + 1, next.Leaf}, append(placed, next)
			p.known[key], added = next, append(added, key)
		}
		stands := p.known[key]
		places[index] = Place{stands.Sequence, stands.Leaf, stands.Entry.Time}
	}
	p.head, p.placed = head, placed
	return result{places: places}
}

// compare looks at the drafts of a submission whose keys were used before, by an entry that has its
// place or by a draft before it. It reports whether one of them has different content, and returns those
// of which the round cannot tell.
func (p *plan) compare(waiting *submission) (unsure []repeat, conflict bool) {
	own := make(map[Key]intake.Draft, len(waiting.drafts))
	for _, draft := range waiting.drafts {
		key := keyOf(draft)
		stored, used := p.known[key]
		earlier, twice := own[key]
		if (used && !draft.Matches(stored.Entry)) || (twice && !draft.Equal(earlier)) {
			return nil, true
		}
		if used && len(draft.Persons) > 0 && !waiting.same[stored.Leaf] {
			unsure = append(unsure, repeat{draft, stored})
		}
		own[key] = draft
	}
	return unsure, false
}

// keyOf returns the key under which a draft can be repeated.
func keyOf(draft intake.Draft) Key {
	return Key{draft.Entry.Source, draft.Key}
}

// put gives a draft and its personal parts the place behind a head.
func put(head Head, draft intake.Draft, parts personal.Parts) (Placed, error) {
	stored := draft.Entry
	stored.Time, stored.Previous = wire.Now(), head.Leaf
	if err := parts.SealInto(&stored); err != nil {
		return Placed{}, err
	}
	content, err := stored.Canonical()
	if err != nil {
		return Placed{}, err
	}
	return Placed{head.Size, entry.Leaf(content), draft.Key, stored, content}, nil
}
