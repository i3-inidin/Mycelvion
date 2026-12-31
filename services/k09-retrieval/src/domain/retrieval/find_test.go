// Tests of the search in both indexes: how their lists become one, and what the answer says when one of
// them is missing.

package retrieval_test

import (
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// entriesOf returns what an index has of papers from the wanted sources and knowledge spaces.
func entriesOf(papers []*paper, wanted knowledge.Question) (found []knowledge.Entry) {
	for _, each := range papers {
		if entry := each.entry; entry != nil &&
			(slices.Contains(wanted.Sources, entry.Source) || slices.Contains(wanted.Spaces, entry.Space)) {
			found = append(found, *entry)
		}
	}
	return found
}

// newVectors returns an area whose items a, b, c and d have vectors.
func newVectors(t *testing.T) (*standIns, []*paper) {
	t.Helper()
	stage := newArea()
	stage.model = "words/1"
	source := stage.addSource("graph")
	for _, text := range []string{"a", "b", "c", "d"} {
		stage.add(t, source, text)
	}
	return stage, stage.papers
}

func TestBothIndexesHaveTheirShare(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, papers := newVectors(t)
		stage.byWords, stage.byMeaning = papers[:2], []*paper{papers[2], papers[1]}
		result := stage.ask(t, func(question *retrieval.Question) { question.Languages = []string{"en"} })
		// b is second in both lists. a and c are first in one of them, and the words come first.
		if found := texts(result); !slices.Equal(found, []string{"b", "a", "c"}) || result.Searched != "hybrid" ||
			result.Completeness != retrieval.Complete {
			t.Errorf("%s, searched %s: %v", result.Completeness, result.Searched, found)
		}
		if best := result.Evidence[0].Score; best != 1.0/62+1.0/62 {
			t.Errorf("the best score is %f", best)
		}
		// The model gets the question as content without a label, and both indexes look in the same places.
		if !slices.Equal(stage.embedded, []string{"words/1", "confidential", "trips"}) {
			t.Errorf("the gateway got %q", stage.embedded)
		}
		wanted := *stage.wanted
		wanted.Vector = []float32{1, 2}
		if !reflect.DeepEqual(*stage.compared, wanted) {
			t.Errorf("asked by meaning: %+v, by words: %+v", *stage.compared, wanted)
		}
	})
}

func TestWhatOnlyItsMeaningFindsIsDecidedAsWell(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, papers := newVectors(t)
		stage.byWords, stage.byMeaning, stage.denied = []*paper{}, papers, papers[1:2]
		papers[2].known.Current, papers[3].entry.Passage.Text = false, "Somebody has changed this."
		if found := texts(stage.ask(t, nil)); !slices.Equal(found, []string{"a"}) || len(stage.proven) != 1 {
			t.Errorf("found %v, proven %+v", found, stage.proven)
		}
	})
}

func TestWithoutVectorsNobodyAsksTheGateway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, _ := newVectors(t)
		stage.model = ""
		result := stage.ask(t, nil)
		if result.Searched != "fulltext" || stage.embedded != nil || stage.compared != nil {
			t.Errorf("searched %s, the gateway got %q", result.Searched, stage.embedded)
		}
	})
}

func TestAnIndexThatIsMissing(t *testing.T) {
	away, refused, late := problems.New("unavailable.provider"), problems.New("forbidden.denied"), time.Hour
	for name, wanted := range map[string]struct {
		faults       map[string]error
		takes        map[string]time.Duration
		searched     string
		completeness retrieval.Completeness
		missing      []string
		found        int
	}{
		"nothing": {searched: "hybrid", completeness: retrieval.Complete, found: 4},
		"the gateway": {
			faults: map[string]error{"embed": away}, searched: "fulltext", completeness: retrieval.Complete, found: 2,
		},
		"a model for the question": {
			faults: map[string]error{"embed": refused}, searched: "fulltext", completeness: retrieval.Complete,
			found: 2,
		},
		"the vectors": {
			faults: map[string]error{"compare": away}, searched: "fulltext", completeness: retrieval.Complete, found: 2,
		},
		"a gateway that takes too long": {
			takes: map[string]time.Duration{"embed": late}, searched: "fulltext", completeness: retrieval.Complete,
			found: 2,
		},
		"the full text": {
			faults: map[string]error{"search": away}, searched: "vector", completeness: retrieval.Partial,
			missing: []string{"graph"}, found: 3,
		},
		"full text that takes too long": {
			takes: map[string]time.Duration{"search": late}, searched: "vector", completeness: retrieval.Partial,
			missing: []string{"graph"}, found: 3,
		},
		"both": {
			faults: map[string]error{"search": away, "embed": away}, completeness: retrieval.Unavailable,
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage, papers := newVectors(t)
			stage.byWords, stage.byMeaning = papers[:2], papers[1:]
			if wanted.faults != nil {
				stage.faults = wanted.faults
			}
			stage.takes = wanted.takes
			began := time.Now()
			result := stage.ask(t, nil)
			if result.Searched != wanted.searched || result.Completeness != wanted.completeness ||
				!slices.Equal(result.Missing, wanted.missing) || len(result.Evidence) != wanted.found {
				t.Errorf("without %s: %+v", name, result)
			}
			if took := time.Since(began); took > 2500*time.Millisecond {
				t.Errorf("without %s the answer takes %s", name, took)
			}
		})
	}
}
