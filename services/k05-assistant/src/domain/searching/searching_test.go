// Tests of the search with a library that the test holds in its hands.

package searching_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/searching"
)

// library has a result for every query, and passages by their ID.
type library struct {
	results map[string]searching.Result
	kept    map[wire.ID]passages.Passage
	fault   error

	mu      sync.Mutex
	queries []searching.Query
	fetched []wire.ID
}

func (l *library) Search(_ context.Context, query searching.Query) (searching.Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queries = append(l.queries, query)
	result, known := l.results[query.Text]
	if !known {
		return searching.Result{}, l.fault
	}
	return result, nil
}

func (l *library) Passage(_ context.Context, id wire.ID) (*passages.Passage, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fetched = append(l.fetched, id)
	if passage, known := l.kept[id]; known {
		return &passage, nil
	}
	return nil, nil
}

// found returns a complete result with passages of originals.
func found(ids ...wire.ID) searching.Result {
	result := searching.Result{Complete: true}
	for _, id := range ids {
		result.Passages = append(result.Passages, original(id))
	}
	return result
}

// original returns a passage of a source system.
func original(id wire.ID) passages.Passage {
	return passages.Passage{ID: id, Text: "Text of " + string(id), Status: answers.Authoritative}
}

// plan returns a plan with queries for a data class with or without live checks.
func plan(check catalogue.LiveCheck, queries ...string) *planning.Plan {
	return &planning.Plan{Queries: queries, Task: models.Answer, Protection: catalogue.Class{LiveCheck: check}}
}

// ids returns the IDs of the evidence in its order.
func ids(evidence *searching.Evidence) string {
	var list []string
	for _, each := range evidence.Passages {
		list = append(list, string(each.ID))
	}
	return strings.Join(list, " ")
}

func TestSeveralQueriesGiveOneList(t *testing.T) {
	from := &library{results: map[string]searching.Result{"one": found("a", "b"), "two": found("b", "c")}}
	evidence, err := searching.Search(t.Context(), from, plan(catalogue.Never, "one", "two"), []string{"hr"}, nil)
	if err != nil || ids(evidence) != "b a c" || evidence.Complete != answers.Complete {
		t.Errorf("the evidence is %+v, %v", evidence, err)
	}
	for _, query := range from.queries {
		if query.Time != 3500*time.Millisecond || query.Most != 20 || !slices.Equal(query.Spaces, []string{"hr"}) {
			t.Errorf("the query is %+v", query)
		}
	}
	if _, err := searching.Search(t.Context(), from, plan(catalogue.Never, "one"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if query := from.queries[2]; query.Time != 1500*time.Millisecond || query.Spaces != nil {
		t.Errorf("the query of a simple question is %+v", query)
	}
}

func TestMissingSourcesAreNamed(t *testing.T) {
	some, more := found("a"), found("b")
	some.Complete, some.Missing = false, []string{"imap", "graph"}
	more.Complete, more.Missing = false, []string{"graph"}
	from := &library{results: map[string]searching.Result{"one": some, "two": more, "three": found()}}
	evidence, err := searching.Search(t.Context(), from, plan(catalogue.Never, "one", "two", "three"), nil, nil)
	if err != nil || evidence.Complete != answers.Partial ||
		!slices.Equal(evidence.Missing, []string{"graph", "imap"}) {
		t.Errorf("the evidence is %+v, %v", evidence, err)
	}
}

func TestOneFailedQueryFailsTheSearch(t *testing.T) {
	broken := &answers.Failure{Part: answers.Knowledge, Cause: errors.New("halted")}
	from := &library{results: map[string]searching.Result{"one": found("a")}, fault: broken}
	evidence, err := searching.Search(t.Context(), from, plan(catalogue.Never, "one", "two"), nil, nil)
	if evidence != nil || !errors.Is(err, broken) {
		t.Errorf("the evidence is %+v, %v", evidence, err)
	}
}

func TestWithdrawnStatementsAreNoEvidence(t *testing.T) {
	result := found("a", "b", "c", "d")
	for index, status := range []answers.Status{"invalid", answers.Proposal, "rejected", "something-new"} {
		result.Passages[index].Statement, result.Passages[index].Status = true, status
	}
	from := &library{results: map[string]searching.Result{"one": result}}
	evidence, err := searching.Search(t.Context(), from, plan(catalogue.Never, "one"), nil, nil)
	if err != nil || ids(evidence) != "b" {
		t.Errorf("the evidence is %+v, %v", evidence, err)
	}
}

func TestSourcesOfEarlierAnswersAreFetchedAgain(t *testing.T) {
	// turn returns an answer that cites passages.
	turn := func(cited ...wire.ID) conversations.Turn {
		claim := answers.Claim{}
		for _, id := range cited {
			claim.Citations = append(claim.Citations, answers.Citation{Passage: id})
		}
		return conversations.Turn{Answer: answers.Answer{Claims: []answers.Claim{claim}}}
	}
	earlier := []conversations.Turn{turn("a", "gone"), turn("b", "a")}
	from := &library{
		results: map[string]searching.Result{"one": found("c")},
		kept:    map[wire.ID]passages.Passage{"a": original("a"), "b": original("b")},
	}
	about := plan(catalogue.Never, "one")
	evidence, err := searching.Search(t.Context(), from, about, nil, earlier)
	if err != nil || ids(evidence) != "c" || len(from.fetched) != 0 {
		t.Errorf("a new question gets %+v, %v; %q were fetched", evidence, err, from.fetched)
	}
	about.EarlierSources = true
	evidence, err = searching.Search(t.Context(), from, about, nil, earlier)
	if err != nil || ids(evidence) != "c b a" {
		t.Errorf("the evidence is %+v, %v", evidence, err)
	}
	if fetched := slices.Sorted(slices.Values(from.fetched)); !slices.Equal(fetched, []wire.ID{"a", "b", "gone"}) {
		t.Errorf("%q were fetched", fetched)
	}
}
