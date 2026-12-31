// Tests of the full-text index with a real OpenSearch: what is found, what no longer is, and what
// happens when the program does not work.

package fulltext_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/fulltext"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/program"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	german     = "Die Kosten der Reisen werden innerhalb von drei Wochen erstattet."
	english    = "Employees booking their trains early save money."
	identifier = "The contract KD-4711/a ends in March."
)

func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }

// open returns the index of a unit.
func open(t *testing.T) *fulltext.Index {
	t.Helper()
	index, _ := openBoth(t)
	return index
}

// openBoth returns the index of a unit, and the program that keeps it.
func openBoth(t *testing.T) (index *fulltext.Index, behind *program.Program) {
	t.Helper()
	installation := servicetest.New(t)
	_, err := unittest.Run(t, installation, "k09-ingest", knowledgetest.StartSearch(t, installation),
		func(_ context.Context, base *unit.Base) error {
			index, behind = fulltext.Open(base), program.Open(base, "k09-search")
			return base.Settings.Err()
		})
	if err != nil {
		t.Fatal(err)
	}
	return index, behind
}

// said returns the entry of a statement in the knowledge space handbook.
func said(text string) knowledge.Entry {
	statement := knowledge.Statement{ID: wire.NewID(), Space: "handbook", Language: "en"}
	return statement.Entry(text)
}

// partition returns indexes that no other test uses.
func partition(t *testing.T) knowledge.Partition {
	t.Helper()
	return knowledge.Partition{Area: wire.Area("a" + strings.ReplaceAll(string(wire.NewID()), "-", "")), Generation: 1}
}

// entries returns the entries of an object with these texts.
func entries(t *testing.T, texts ...string) []knowledge.Entry {
	t.Helper()
	object, source := wire.NewID(), wire.NewID()
	made := make([]knowledge.Entry, len(texts))
	for index, text := range texts {
		passage, err := knowledge.Passage{
			Object: object, Revision: 3, Position: index, Start: index * 100, End: index*100 + len(text), Page: 2,
			Path: "Rules / Section", Text: text, Language: "en",
		}.Identified()
		if err != nil {
			t.Fatal(err)
		}
		made[index] = knowledge.Entry{
			Passage: passage, Source: source,
			Described: knowledge.Description{Title: "Handbook", Link: "https://files.example.org/handbook"},
		}
	}
	return made
}

// put puts entries into the index.
func put(t *testing.T, index *fulltext.Index, in knowledge.Partition, made []knowledge.Entry) {
	t.Helper()
	if err := index.Put(servicetest.Run(t), in, made); err != nil {
		t.Fatal(err)
	}
}

// search returns the texts that are found.
func search(
	t *testing.T, index *fulltext.Index, in knowledge.Partition, wanted knowledge.Question,
) (texts []string) {
	t.Helper()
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

func TestPassagesAreFoundByTheirWords(t *testing.T) {
	index, in, other := open(t), partition(t), partition(t)
	made := entries(t, german, english, identifier)
	put(t, index, in, made)
	put(t, index, other, entries(t, "Trains of another area."))
	for words, expected := range map[string][]string{
		"erstattete Reise": {german}, "book train": {english}, "kd-4711/A": {identifier},
		"nothing of this kind": nil, "(": nil,
	} {
		if found := search(t, index, in, knowledge.Question{Words: words}); !slices.Equal(found, expected) {
			t.Errorf("%q finds %q", words, found)
		}
	}
	if found := search(t, index, in, knowledge.Question{Words: "handbook"}); len(found) != 3 {
		t.Errorf("the title finds %q", found)
	}
	if found := search(t, index, in, knowledge.Question{Words: "handbook", Limit: 2}); len(found) != 2 {
		t.Errorf("the limit is not kept: %q", found)
	}
	found, err := index.Search(servicetest.Run(t), in, knowledge.Question{Words: "trains", Limit: 1})
	if err != nil || len(found) != 1 || found[0] != made[1] {
		t.Errorf("the entry %+v comes back as %+v, %v", made[1], found, err)
	}
}

func TestASearchCanBeNarrowed(t *testing.T) {
	index, in := open(t), partition(t)
	first, second := entries(t, english), entries(t, english)
	second[0].Passage.Language = ""
	put(t, index, in, slices.Concat(first, second, []knowledge.Entry{said("Trains are fun.")}))
	handbook, one := []string{"handbook"}, []wire.ID{first[0].Source}
	for name, expected := range map[string]struct {
		wanted knowledge.Question
		count  int
	}{
		"no limits":         {knowledge.Question{}, 3},
		"one source":        {knowledge.Question{Sources: one}, 1},
		"no source":         {knowledge.Question{Sources: []wire.ID{}}, 0},
		"one space":         {knowledge.Question{Spaces: handbook}, 1},
		"another space":     {knowledge.Question{Spaces: []string{"team"}}, 0},
		"source and space":  {knowledge.Question{Sources: one, Spaces: handbook}, 2},
		"one language":      {knowledge.Question{Languages: []string{"en"}}, 2},
		"another language":  {knowledge.Question{Languages: []string{"de"}}, 0},
		"source, languages": {knowledge.Question{Sources: []wire.ID{second[0].Source}, Languages: []string{"en"}}, 0},
	} {
		expected.wanted.Words = "trains"
		if found := search(t, index, in, expected.wanted); len(found) != expected.count {
			t.Errorf("with %s: %q", name, found)
		}
	}
}

func TestAnOlderIndexLearnsNewMembers(t *testing.T) {
	definition, err := os.ReadFile("index.json")
	if err != nil {
		t.Fatal(err)
	}
	older := bytes.Replace(definition, []byte(`"space": { "type": "keyword" },`), nil, 1)
	if len(older) == len(definition) {
		t.Fatal("the definition has no member space")
	}
	index, behind := openBoth(t)
	in := partition(t)
	answer, err := behind.Call(servicetest.Run(t), program.Request{
		Method: http.MethodPut, Path: "/k09." + string(in.Area) + ".1", Body: older, Time: time.Minute,
		Header: map[string]string{"Content-Type": "application/json"},
	})
	if err != nil || answer.Status != http.StatusOK {
		t.Fatalf("the older index: %+v, %v", answer, err)
	}
	made := said("Trains are fun.")
	put(t, index, in, []knowledge.Entry{made})
	found, err := index.Get(servicetest.Run(t), in, made.Passage.ID)
	if err != nil || found == nil || *found != made {
		t.Errorf("the statement %+v comes back as %+v, %v", made, found, err)
	}
}

func TestReplacedPassagesAreOnlyFoundByTheirID(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	made := entries(t, english, identifier)
	put(t, index, in, made)
	retired, unknown := made[0].Passage.ID, wire.NewID()
	if err := index.Retire(ctx, in, []wire.ID{retired, unknown}); err != nil {
		t.Fatal(err)
	}
	found := search(t, index, in, knowledge.Question{Words: "handbook"})
	if !slices.Equal(found, []string{identifier}) {
		t.Errorf("found %q", found)
	}
	if entry, err := index.Get(ctx, in, retired); err != nil || entry == nil || *entry != made[0] {
		t.Errorf("the replaced passage is %+v, %v", entry, err)
	}
	if entry, err := index.Get(ctx, in, unknown); err != nil || entry != nil {
		t.Errorf("a passage that is not there is %+v, %v", entry, err)
	}
	several, err := index.Entries(ctx, in, []wire.ID{made[1].Passage.ID, retired, unknown})
	if err != nil || len(several) != 2 || several[retired] != made[0] || several[made[1].Passage.ID] != made[1] {
		t.Errorf("several at once are %+v, %v", several, err)
	}
	put(t, index, in, made)
	if found := search(t, index, in, knowledge.Question{Words: "handbook"}); len(found) != 2 {
		t.Errorf("after another change %q is found", found)
	}
}

func TestNothingOfARemovedObjectIsLeft(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	// More than one request takes, so that all of them count.
	texts := make([]string, 1100)
	for number := range texts {
		texts[number] = fmt.Sprintf("Sentence %d about trains.", number)
	}
	made, others := entries(t, texts...), entries(t, english)
	put(t, index, in, made)
	put(t, index, in, others)
	if err := index.Retire(ctx, in, []wire.ID{made[0].Passage.ID}); err != nil {
		t.Fatal(err)
	}
	if found := search(t, index, in, knowledge.Question{Words: "trains", Limit: 2000}); len(found) != 1100 {
		t.Errorf("%d passages are found", len(found))
	}
	for _, empty := range []knowledge.Partition{in, in, partition(t)} {
		if err := index.Remove(ctx, empty, made[0].Passage.Object); err != nil {
			t.Fatal(err)
		}
	}
	if found := search(t, index, in, knowledge.Question{Words: "trains", Limit: 2000}); !slices.Equal(
		found, []string{english}) {
		t.Errorf("%d passages are left", len(found))
	}
	for _, removed := range []int{0, 1, 1099} {
		if entry, err := index.Get(ctx, in, made[removed].Passage.ID); err != nil || entry != nil {
			t.Errorf("passage %d is %+v, %v", removed, entry, err)
		}
	}
}

func TestWhatTheIndexDoesNotTake(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	made := entries(t, english)
	made[0].Passage.Revision = 1 << 40
	err := index.Put(ctx, in, made)
	if found, known := problem.As(err); !known || found.Code != "k09.internal.bad_response" {
		t.Errorf("a revision out of range is answered with %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "trains") {
		t.Errorf("the error shows content: %v", err)
	}
}

func TestAnIndexThatIsAway(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	made := entries(t, english)
	put(t, index, in, made)
	knowledgetest.Outage(t, knowledgetest.Search, func() {
		_, searched := index.Search(ctx, in, knowledge.Question{Words: "trains", Limit: 1})
		_, got := index.Get(ctx, in, made[0].Passage.ID)
		_, several := index.Entries(ctx, in, []wire.ID{made[0].Passage.ID})
		for name, err := range map[string]error{
			"search": searched, "get": got, "several": several, "put": index.Put(ctx, in, made),
			"remove": index.Remove(ctx, in, made[0].Passage.Object),
		} {
			if found, known := problem.As(err); !known || found.Code != "k09.unavailable.provider" {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
	knowledgetest.Await(t, "the index", func() bool {
		found, err := index.Search(ctx, in, knowledge.Question{Words: "trains", Limit: 1})
		return err == nil && len(found) == 1
	})
}
