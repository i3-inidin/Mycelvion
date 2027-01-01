// Tests of the index of vectors with a real Qdrant: what is near, what is no longer there, and what
// happens when the program does not work.

package vectors_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/vectors"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// axes are vectors that have nothing in common.
var axes = [][]float32{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}

func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }

// open returns the index of a unit.
func open(t *testing.T) *vectors.Index {
	t.Helper()
	installation := servicetest.New(t)
	var index *vectors.Index
	_, err := unittest.Run(t, installation, "k09-ingest", knowledgetest.StartVectors(t, installation),
		func(_ context.Context, base *unit.Base) error {
			index = vectors.Open(base)
			return base.Settings.Err()
		})
	if err != nil {
		t.Fatal(err)
	}
	return index
}

// partition returns indexes that no other test uses, for vectors of four numbers.
func partition(t *testing.T) knowledge.Partition {
	t.Helper()
	area := wire.Area("a" + strings.ReplaceAll(string(wire.NewID()), "-", ""))
	return knowledge.Partition{Area: area, Generation: 1, Model: "test/axes-1", Dimensions: 4}
}

// put puts the passages of an object into the index, each on an axis of its own, and returns them.
func put(t *testing.T, index *vectors.Index, in knowledge.Partition, texts ...string) []knowledge.Entry {
	t.Helper()
	object, source := wire.NewID(), wire.NewID()
	made := make([]knowledge.Entry, len(texts))
	for number, text := range texts {
		passage, err := knowledge.Passage{
			Object: object, Revision: 3, Position: number, Start: number * 100, End: number*100 + len(text), Page: 2,
			Path: "Rules / Section", Text: text, Language: "en",
		}.Identified()
		if err != nil {
			t.Fatal(err)
		}
		made[number] = knowledge.Entry{
			Passage: passage, Source: source,
			Described: knowledge.Description{Title: "Handbook", Link: "https://files.example.org/handbook"},
		}
	}
	if err := index.Put(servicetest.Run(t), in, made, axes[:len(made)]); err != nil {
		t.Fatal(err)
	}
	return made
}

// search returns the texts of what is nearest to the first three axes, in this order.
func search(
	t *testing.T, index *vectors.Index, in knowledge.Partition, wanted knowledge.Question,
) (texts []string) {
	t.Helper()
	wanted.Vector = []float32{3, 2, 1, 0}
	if wanted.Limit == 0 {
		wanted.Limit = 10
	}
	found, err := index.Search(servicetest.Run(t), in, wanted)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range found {
		texts = append(texts, entry.Passage.Text)
	}
	return texts
}

func TestTheNearestPassageComesFirst(t *testing.T) {
	index, in, other := open(t), partition(t), partition(t)
	made := put(t, index, in, "trains", "buses", "trams")
	put(t, index, other, "Trains of another area.")
	if found := search(t, index, in, knowledge.Question{}); !slices.Equal(found, []string{"trains", "buses", "trams"}) {
		t.Errorf("found %q", found)
	}
	if found := search(t, index, in, knowledge.Question{Limit: 2}); len(found) != 2 {
		t.Errorf("the limit is not kept: %q", found)
	}
	found, err := index.Search(servicetest.Run(t), in, knowledge.Question{Vector: axes[1], Limit: 1})
	if err != nil || len(found) != 1 || found[0] != made[1] {
		t.Errorf("the entry %+v comes back as %+v, %v", made[1], found, err)
	}
}

func TestASearchCanBeNarrowed(t *testing.T) {
	index, in := open(t), partition(t)
	first, second := put(t, index, in, "trains"), put(t, index, in, "trains")
	statement := knowledge.Statement{ID: wire.NewID(), Space: "handbook", Language: "en"}
	said := []knowledge.Entry{statement.Entry("Trains are fun.")}
	if err := index.Put(servicetest.Run(t), in, said, axes[:1]); err != nil {
		t.Fatal(err)
	}
	handbook, one := []string{"handbook"}, []wire.ID{first[0].Source}
	for name, expected := range map[string]struct {
		wanted knowledge.Question
		count  int
	}{
		"no limits":        {knowledge.Question{}, 3},
		"one source":       {knowledge.Question{Sources: one}, 1},
		"both sources":     {knowledge.Question{Sources: []wire.ID{first[0].Source, second[0].Source}}, 2},
		"no source":        {knowledge.Question{Sources: []wire.ID{}}, 0},
		"one space":        {knowledge.Question{Spaces: handbook}, 1},
		"another space":    {knowledge.Question{Spaces: []string{"team"}}, 0},
		"source and space": {knowledge.Question{Sources: one, Spaces: handbook}, 2},
		"one language":     {knowledge.Question{Languages: []string{"en"}}, 3},
		"another language": {knowledge.Question{Languages: []string{"de"}}, 0},
	} {
		if found := search(t, index, in, expected.wanted); len(found) != expected.count {
			t.Errorf("with %s: %q", name, found)
		}
	}
}

func TestAVectorIsKnownWithTitleAndLink(t *testing.T) {
	index, in := open(t), partition(t)
	made := put(t, index, in, "trains", "buses")
	described, err := made[0].Described.Hash()
	if err != nil {
		t.Fatal(err)
	}
	wanted := []wire.ID{made[0].Passage.ID, wire.NewID()}
	known, err := index.Known(servicetest.Run(t), in, wanted, described)
	if err != nil || len(known) != 1 || !known[wanted[0]] {
		t.Errorf("known are %v, %v", known, err)
	}
	for name, places := range map[string]struct {
		in        knowledge.Partition
		described wire.Hash
	}{"another title": {in, wire.SHA256(nil)}, "an empty partition": {partition(t), described}} {
		known, err := index.Known(servicetest.Run(t), places.in, wanted, places.described)
		if err != nil || len(known) != 0 {
			t.Errorf("%s: known are %v, %v", name, known, err)
		}
	}
}

func TestOnlyWhatIsKeptStays(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	made := put(t, index, in, "trains", "buses", "trams")
	put(t, index, in, "of another object")
	object := made[0].Passage.Object
	if err := index.Keep(ctx, in, object, []wire.ID{made[1].Passage.ID, wire.NewID()}); err != nil {
		t.Fatal(err)
	}
	found := search(t, index, in, knowledge.Question{})
	if !slices.Equal(found, []string{"of another object", "buses"}) {
		t.Errorf("left are %q", found)
	}
	for _, empty := range []knowledge.Partition{in, in, partition(t)} {
		if err := index.Keep(ctx, empty, object, nil); err != nil {
			t.Fatal(err)
		}
	}
	found = search(t, index, in, knowledge.Question{})
	if !slices.Equal(found, []string{"of another object"}) {
		t.Errorf("left are %q", found)
	}
}

func TestTheIndexNamesEverythingItHolds(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	var expected, held []wire.ID
	for range 3 {
		expected = append(expected, put(t, index, in, "trains", "buses")[0].Passage.Object)
	}
	from, steps := wire.ID(""), 0
	for from != "" || steps == 0 {
		found, next, err := index.Objects(ctx, in, from, 4)
		if steps++; err != nil || steps > 2 {
			t.Fatalf("step %d: %v, then %q, %v", steps, found, next, err)
		}
		held, from = append(held, found...), next
	}
	slices.Sort(expected)
	slices.Sort(held)
	if held = slices.Compact(held); steps != 2 || !slices.Equal(held, expected) {
		t.Errorf("after %d steps the index holds %v, expected %v", steps, held, expected)
	}
	if none, next, err := index.Objects(ctx, partition(t), "", 4); err != nil || len(none) > 0 || next != "" {
		t.Errorf("an index that is not there holds %v, then %q, %v", none, next, err)
	}
}

func TestVectorsThatDoNotFit(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	made := put(t, index, in, "trains")
	for name, given := range map[string][][]float32{"too short": {{1, 0}}, "too many": axes, "none": nil} {
		err := index.Put(ctx, in, made, given)
		if found, known := problem.As(err); !known || found.Code != "k09.internal.bad_response" {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "trains") {
			t.Errorf("the error shows content: %v", err)
		}
	}
}

func TestAnIndexThatIsAway(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	made := put(t, index, in, "trains")
	passage := made[0].Passage
	knowledgetest.Outage(t, knowledgetest.Vectors, func() {
		_, searched := index.Search(ctx, in, knowledge.Question{Vector: axes[0], Limit: 1})
		_, known := index.Known(ctx, in, []wire.ID{passage.ID}, wire.SHA256(nil))
		for name, err := range map[string]error{
			"search": searched, "known": known, "put": index.Put(ctx, in, made, axes[:1]),
			"keep": index.Keep(ctx, in, passage.Object, nil),
		} {
			if found, known := problem.As(err); !known || found.Code != "k09.unavailable.provider" {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
	knowledgetest.Await(t, "the index", func() bool {
		found, err := index.Search(ctx, in, knowledge.Question{Vector: axes[0], Limit: 1})
		return err == nil && len(found) == 1
	})
}
