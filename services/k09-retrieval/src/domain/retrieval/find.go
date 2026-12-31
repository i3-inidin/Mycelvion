// The search in both indexes, and what becomes of their lists (4.1, step 2).

package retrieval

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// candidates is how many passages an index returns at most. It does not depend on how many the person
	// wants, because K03 can deny any of them.
	candidates = 200
	// rankOffset is the constant of the reciprocal rank fusion.
	rankOffset = 60
)

// How the indexes were searched: the values of k09.retrieval.v1.
const (
	hybrid   = "hybrid"
	fulltext = "fulltext"
	vector   = "vector"
)

// lead is a passage that an index named. The score only says which one is better.
type lead struct {
	entry knowledge.Entry
	score float64
}

// isStatement reports whether the index has the passage as a statement. That has a knowledge space in the
// place of a source.
func (l *lead) isStatement() bool { return l.entry.Space != "" }

// find asks both indexes at the same time, the one for vectors only when there are any. An index that does
// not answer in time is missing in the answer, which says so.
func (s *search) find(ctx context.Context) ([]lead, error) {
	sources, spaces := s.indexed(), s.told()
	if s.question.Mode == OnlyLive || s.in.Generation == 0 || len(sources)+len(spaces) == 0 {
		return nil, nil
	}
	limited, cancel := context.WithTimeout(ctx, time.Duration(s.question.Deadline)*time.Millisecond)
	defer cancel()
	wanted := knowledge.Question{Words: s.question.Words, Sources: sources, Spaces: spaces, Limit: candidates}
	if len(s.question.Languages) > 0 {
		wanted.Languages = s.question.Languages
	}
	var named, near []knowledge.Entry
	var withoutWords, withoutMeaning error
	var both sync.WaitGroup
	both.Go(func() { named, withoutWords = s.Index.Search(limited, s.in, wanted) })
	if s.in.Model != "" {
		both.Go(func() { near, withoutMeaning = s.near(limited, wanted) })
	}
	both.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.short = withoutWords != nil
	s.missing(ctx, "full-text index does not answer", withoutWords)
	s.missing(ctx, "nothing is looked for by its meaning", withoutMeaning)
	switch compared := s.in.Model != "" && withoutMeaning == nil; {
	case s.short && compared:
		s.searched = vector
		return fuse(near), nil
	case s.short:
		return nil, nil
	case compared:
		s.searched = hybrid
		return fuse(named, near), nil
	}
	s.searched = fulltext
	return fuse(named), nil
}

// near returns the passages whose vectors are nearest to that of the question. The model gets the question
// as one of the person, and as content without a label: nobody has said how much its words need to be
// protected, and the model of the vectors was chosen for this class.
func (s *search) near(ctx context.Context, wanted knowledge.Question) ([]knowledge.Entry, error) {
	made, err := s.Models.Embed(ctx, s.in.Model, s.classes.Unlabelled().ID, []string{wanted.Words})
	if err != nil {
		return nil, err
	}
	wanted.Vector = made.Each[0]
	return s.Vectors.Search(ctx, s.in, wanted)
}

// missing notes in the log why a part of the search is missing.
func (s *search) missing(ctx context.Context, what string, reason error) {
	if reason != nil {
		s.Log.WarnContext(ctx, what,
			slog.String("code", s.Problems.From(reason).Code), slog.Any("error", reason))
	}
}

// fuse makes one list of several, each with its best entry first. The scores of two indexes cannot be
// compared, but the places in their lists can: every place gives an entry its share, and an entry in both
// lists has two. The entry itself comes from the first list that has it.
func fuse(lists ...[]knowledge.Entry) []lead {
	var leads []lead
	places := map[wire.ID]int{}
	for _, list := range lists {
		for rank, entry := range list {
			place, known := places[entry.Passage.ID]
			if !known {
				place = len(leads)
				places[entry.Passage.ID] = place
				leads = append(leads, lead{entry: entry})
			}
			leads[place].score += 1 / float64(rankOffset+rank+1)
		}
	}
	slices.SortStableFunc(leads, func(one, other lead) int { return cmp.Compare(other.score, one.score) })
	return leads
}
