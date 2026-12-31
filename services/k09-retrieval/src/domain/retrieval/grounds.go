// What a new statement can rest on (2.2).

package retrieval

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Grounds are what a new statement names: the passages that it rests on, and other statements.
type Grounds struct {
	Sources []knowledge.Support
	// Class is the highest data class of the sources.
	Class catalogue.Class
	// Related are the statements by their IDs.
	Related map[wire.ID]knowledge.Statement
}

// Grounds returns what a person can build a new statement on: passages and statements, each named once.
// They must be allowed to read all of it, as if they followed a citation. Anything else does not exist for
// them, whatever the reason is.
func (s *Service) Grounds(ctx context.Context, reader Reader, passages, related []wire.ID) (*Grounds, error) {
	reached, err := s.stock(ctx, reader, nil)
	if err != nil {
		return nil, err
	}
	known, err := s.Records.Passages(ctx, reached.in, passages)
	if err != nil {
		return nil, err
	}
	if len(known) < len(passages) {
		return nil, s.Problems.New("invalid.not_found")
	}
	made, objects := &Grounds{Related: map[wire.ID]knowledge.Statement{}}, []wire.ID{}
	for _, id := range passages {
		at := known[id].Passage
		made.Sources = append(made.Sources, knowledge.Support{Passage: id, Object: at.Object, Revision: at.Revision})
		if !slices.Contains(objects, at.Object) {
			objects = append(objects, at.Object)
		}
	}
	items, err := s.items(ctx, reached, objects)
	if err != nil {
		return nil, err
	}
	others, err := s.statements(ctx, reached, related)
	if err != nil {
		return nil, err
	}
	if len(items) < len(objects) || len(others) < len(related) {
		return nil, s.Problems.New("invalid.not_found")
	}
	for _, each := range items {
		if made.Class.ID == "" || each.class.Rank > made.Class.Rank {
			made.Class = each.class
		}
	}
	for id, each := range others {
		made.Related[id] = each.Statement
	}
	return made, s.allRead(ctx, items, others)
}

// allRead returns an error unless the person may read all of these items and statements now.
func (s *Service) allRead(ctx context.Context, items map[wire.ID]*item, statements map[wire.ID]*said) error {
	var wanted []readable
	for _, each := range items {
		wanted = append(wanted, each)
	}
	for _, each := range statements {
		wanted = append(wanted, each)
	}
	allowed, err := decide(ctx, s.Rights, wanted)
	if err != nil {
		return err
	}
	if len(allowed.rules) < len(wanted) {
		return s.Problems.New("invalid.not_found")
	}
	now, unconfirmed := time.Now(), false
	for _, each := range items {
		if each.current(now) {
			continue
		}
		if !each.source.AsksLive() {
			return s.Problems.New("invalid.not_found")
		}
		unconfirmed = true
	}
	if unconfirmed {
		return s.Problems.New("unavailable.not_built", problem.WithDetail("a source must confirm the right"))
	}
	return nil
}
