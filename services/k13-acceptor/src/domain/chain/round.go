// One round: entries get their places, are written, and everybody gets an answer (K13 LLD 3.1).

package chain

import (
	"context"
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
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
	used, err := c.index.Find(ctx, keys)
	if err != nil {
		return nil, err
	}
	stored, err := c.at(ctx, made.head.Size, slices.Collect(maps.Values(used)))
	if err != nil {
		return nil, err
	}
	for key, sequence := range used {
		made.known[key] = stored[sequence]
	}
	for _, waiting := range submissions {
		made.results = append(made.results, made.take(waiting))
	}
	return made, nil
}

// at returns the entries with the given sequence numbers. Neighbours are read together, because the
// log keeps them in one file.
func (c *Chain) at(ctx context.Context, size uint64, sequences []uint64) (map[uint64]Placed, error) {
	slices.Sort(sequences)
	found := make(map[uint64]Placed, len(sequences))
	for start := 0; start < len(sequences); {
		part := Section{sequences[start], 0}
		for start < len(sequences) && sequences[start] == part.First+part.Count {
			part.Count++
			start++
		}
		placed, err := c.read(ctx, size, part)
		if err != nil {
			return nil, err
		}
		for _, each := range placed {
			found[each.Sequence] = each
		}
	}
	return found, nil
}

// take gives the entries of one submission their places, or none of them.
func (p *plan) take(waiting *submission) result {
	if err := waiting.ctx.Err(); err != nil {
		return result{err: err}
	}
	if conflicts(p.known, waiting.drafts) {
		return result{err: ErrConflict}
	}
	head, placed, places := p.head, p.placed, make([]Place, len(waiting.drafts))
	var added []Key
	for index, draft := range waiting.drafts {
		key := keyOf(draft)
		if _, used := p.known[key]; !used {
			next, err := put(head, draft)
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

// conflicts reports whether a draft uses a key that belongs to different content, either of an entry
// that has its place or of a draft before it.
func conflicts(known map[Key]Placed, drafts []intake.Draft) bool {
	own := make(map[Key]entry.Entry, len(drafts))
	for _, draft := range drafts {
		key := keyOf(draft)
		if stored, used := known[key]; used && !draft.Matches(stored.Entry) {
			return true
		}
		if earlier, twice := own[key]; twice && !draft.Matches(earlier) {
			return true
		}
		own[key] = draft.Entry
	}
	return false
}

// keyOf returns the key under which a draft can be repeated.
func keyOf(draft intake.Draft) Key {
	return Key{draft.Entry.Source, draft.Key}
}

// put gives a draft the place behind a head.
func put(head Head, draft intake.Draft) (Placed, error) {
	stored := draft.Entry
	stored.Time, stored.Previous = wire.Now(), head.Leaf
	content, err := stored.Canonical()
	if err != nil {
		return Placed{}, err
	}
	return Placed{head.Size, entry.Leaf(content), draft.Key, stored, content}, nil
}
