// Package searching finds the evidence for a question (K05 LLD 2.1). It asks K09 and nobody else.
package searching

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/parallel"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

const (
	// most is how many passages a model gets, and characters how long they are together.
	most       = 20
	characters = 60_000
	// atOnce is how many passages of earlier answers are fetched at a time.
	atOnce = 8
	// The time that K09 has to search, from the latency budget of the question class (ADR-0040). When it
	// is over, K09 says which sources did not answer.
	simpleTime  = 1500 * time.Millisecond
	complexTime = 3500 * time.Millisecond
)

// Query is one search.
type Query struct {
	Text string
	// Spaces are the knowledge spaces to search; none means all that the person may read.
	Spaces []string
	Most   int
	Time   time.Duration
}

// Result is what one search found.
type Result struct {
	// Passages are the hits, the best first.
	Passages []passages.Passage
	// Complete says that every source has answered; otherwise Missing has the kinds that did not.
	Complete bool
	Missing  []string
}

// Library is K09. An error is an answers.Failure or a refusal that concerns the person or this component.
type Library interface {
	Search(ctx context.Context, query Query) (Result, error)
	// Passage returns a passage again, with a new check of the person's rights. It is nil when there is
	// none that the person may read.
	Passage(ctx context.Context, id wire.ID) (*passages.Passage, error)
}

// Evidence is what an answer can rest on.
type Evidence struct {
	Passages []passages.Passage
	Complete answers.Completeness
	Missing  []string
}

// Search finds the evidence for a plan. All searches must succeed: with one missing nobody could tell
// what is not there. The earlier turns count only if the plan needs their sources.
func Search(
	ctx context.Context, library Library, plan *planning.Plan, spaces []string, earlier []conversations.Turn,
) (*Evidence, error) {
	query := Query{Spaces: spaces, Most: most, Time: simpleTime}
	if plan.Class() == planning.Complex {
		query.Time = complexTime
	}
	var cited []wire.ID
	if plan.EarlierSources {
		cited = citedIn(earlier)
	}
	results := make([]Result, len(plan.Queries))
	again := make([]*passages.Passage, len(cited))
	err := parallel.Each(ctx, len(results)+len(again), len(results)+atOnce, func(ctx context.Context, index int) error {
		if place := index - len(results); place >= 0 {
			found, err := library.Passage(ctx, cited[place])
			again[place] = found
			return err
		}
		each := query
		each.Text = plan.Queries[index]
		found, err := library.Search(ctx, each)
		results[index] = found
		return err
	})
	if err != nil {
		return nil, err
	}
	return combine(results, again), nil
}

// combine puts the results together. Passages of earlier answers count like the hits of one more search.
func combine(results []Result, again []*passages.Passage) *Evidence {
	found := &Evidence{Complete: answers.Complete}
	var lists [][]passages.Passage
	for _, result := range results {
		lists = append(lists, usable(result.Passages))
		if !result.Complete {
			found.Complete = answers.Partial
			found.Missing = append(found.Missing, result.Missing...)
		}
	}
	var earlier []passages.Passage
	for _, passage := range again {
		if passage != nil {
			earlier = append(earlier, *passage)
		}
	}
	lists = append(lists, usable(earlier))
	slices.Sort(found.Missing)
	found.Missing = slices.Compact(found.Missing)
	found.Passages = passages.Best(passages.Merge(lists...), most, characters)
	return found
}

// usable leaves out statements that somebody has withdrawn. They never carry a claim, even if K09 should
// release one (K05 LLD 2.4).
func usable(list []passages.Passage) []passages.Passage {
	return slices.DeleteFunc(slices.Clone(list), func(each passages.Passage) bool { return !each.Status.Carries() })
}

// citedIn returns the passages that earlier answers rest on, those of the last answer first, and not more
// than a model gets.
func citedIn(turns []conversations.Turn) []wire.ID {
	var cited []wire.ID
	for _, turn := range slices.Backward(turns) {
		for _, claim := range turn.Answer.Claims {
			for _, citation := range claim.Citations {
				if !slices.Contains(cited, citation.Passage) && len(cited) < most {
					cited = append(cited, citation.Passage)
				}
			}
		}
	}
	return cited
}
