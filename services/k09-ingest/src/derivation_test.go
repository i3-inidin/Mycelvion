// Tests of the work after a delivery, with the real programs: what was delivered is found by its words,
// and after a deletion nothing of it is left (K09 LLD 3.1 and 3.4).

package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/fulltext"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/vectors"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// lookup are the indexes as the unit sees them that answers questions.
type lookup struct {
	*stage
	index   *fulltext.Index
	vectors *vectors.Index
}

// derived has the fields of w.derivative.
type derived struct {
	Original   string   `json:"original"`
	Inputs     []string `json:"inputs"`
	Derivative wire.ID  `json:"derivative"`
	Kind       string   `json:"kind"`
	Generator  string   `json:"generator"`
}

// derive runs the unit with its workers.
func derive(t *testing.T) lookup {
	t.Helper()
	made := lookup{stage: start(t, wish{derives: true, subjects: []string{"mycelvion.k09.derivatives"}})}
	settings := knowledgetest.StartSearch(t, made.Installation)
	maps.Copy(settings, knowledgetest.StartVectors(t, made.Installation))
	_, err := unittest.Run(t, made.Installation, "k09", settings, func(_ context.Context, base *unit.Base) error {
		made.index, made.vectors = fulltext.Open(base), vectors.Open(base)
		return base.Settings.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// search returns what the index finds of the source of this test.
func (l lookup) search(words string) ([]knowledge.Entry, error) {
	return l.index.Search(servicetest.Run(l.t), knowledge.Partition{Area: area, Generation: 1},
		knowledge.Question{Words: words, Sources: []wire.ID{l.source.ID}, Limit: 10})
}

// finds waits until words lead to these texts and nothing else.
func (l lookup) finds(words string, texts ...string) []knowledge.Entry {
	l.t.Helper()
	var entries []knowledge.Entry
	knowledgetest.Await(l.t, words+" in the index", func() bool {
		found, err := l.search(words)
		entries = found
		return err == nil && slices.EqualFunc(found, texts, func(entry knowledge.Entry, text string) bool {
			return entry.Passage.Text == text
		})
	})
	return entries
}

// idle waits until nothing is left to do but what was given up.
func (l lookup) idle(givenUp int) {
	l.t.Helper()
	knowledgetest.Await(l.t, "the workers", func() bool {
		left, err := l.records.Pending(l.t.Context())
		return err == nil && left[knowledge.Derive] == knowledge.Pending{GivenUp: givenUp} &&
			left[knowledge.Embed] == knowledge.Pending{} && left[knowledge.Publish] == knowledge.Pending{} &&
			left[knowledge.Remove] == knowledge.Pending{}
	})
}

// made returns the valid derivatives of an object of a kind.
func (l lookup) made(object wire.ID, kind knowledge.DerivativeKind) (found []knowledge.Derivative) {
	l.t.Helper()
	all, err := l.records.Derivatives(l.t.Context(), object)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, each := range all {
		if each.Kind == kind {
			found = append(found, each)
		}
	}
	return found
}

func TestWhatWasDeliveredIsFound(t *testing.T) {
	stage := derive(t)
	taken := stage.must("Trips are free.", map[string]any{"language": "en"})
	found := stage.finds("trip", "Trips are free.")[0]
	expected := knowledge.Entry{
		Passage: knowledge.Passage{
			ID: found.Passage.ID, Object: taken.Object, Revision: 1, End: 15, Text: "Trips are free.", Language: "en",
		},
		Described: knowledge.Description{Title: "Travel rules", Link: "https://files.example.org/travel"},
		Source:    stage.source.ID,
	}
	if found != expected {
		t.Errorf("the index has %+v", found)
	}
	stage.idle(0)
	made := stage.made(taken.Object, knowledge.FulltextIndex)
	if len(made) != 1 || !made[0].Complete || !strings.HasPrefix(made[0].Generator, "tika/4") {
		t.Fatalf("derivatives %+v", made)
	}
	proven, input := decode[derived](t, stage.Chain.Entries("w.derivative")[0].Fields), string(taken.Object)+"@1"
	if proven.Original != input || !slices.Equal(proven.Inputs, []string{input}) || proven.Kind != "fulltext" ||
		proven.Derivative != made[0].ID || proven.Generator != made[0].Generator {
		t.Errorf("proven %+v", proven)
	}
}

func TestOnlyTheCurrentStateIsFound(t *testing.T) {
	stage := derive(t)
	taken := stage.must("Trips are free.", nil)
	first := stage.finds("trips", "Trips are free.")[0].Passage.ID
	stage.must("Trips cost money.", nil)
	stage.finds("trips", "Trips cost money.")
	stage.must("Trips cost money.", map[string]any{"title": "Journeys"})
	stage.finds("journeys", "Trips cost money.")
	stage.finds("travel")
	stage.idle(0)
	// Whoever cites the first state still gets it.
	cited, err := stage.index.Get(servicetest.Run(t), knowledge.Partition{Area: area, Generation: 1}, first)
	if err != nil || cited == nil || cited.Passage.Text != "Trips are free." || cited.Passage.Object != taken.Object {
		t.Errorf("the first state is %+v, %v", cited, err)
	}
	// An item without text takes the place of one with text.
	stage.must("Trips cost money.", map[string]any{"media_type": "image/png"})
	stage.finds("trips")
	stage.idle(0)
}

func TestNothingIsLeftOfADeletedItem(t *testing.T) {
	stage := derive(t)
	taken := stage.must("Trips are free.", nil)
	passages := []wire.ID{stage.finds("trips", "Trips are free.")[0].Passage.ID}
	// A text is in the index before its derivation has ended. Another delivery until then would take its place,
	// and there would be no derivative of the first text.
	stage.idle(0)
	stage.must("Trips cost money.", nil)
	passages = append(passages, stage.finds("trips", "Trips cost money.")[0].Passage.ID)
	stage.idle(0)
	// Both texts can still be cited, but only the current one has vectors.
	made, err := stage.records.Derivatives(t.Context(), taken.Object)
	if err != nil || len(made) != 3 || len(stage.made(taken.Object, knowledge.VectorIndex)) != 1 {
		t.Fatalf("derivatives %+v, %v", made, err)
	}
	if _, refused := stage.delete(connector); refused != nil {
		t.Fatal(refused)
	}
	stage.finds("trips")
	stage.idle(0)
	for _, passage := range passages {
		entry, err := stage.index.Get(servicetest.Run(t), knowledge.Partition{Area: area, Generation: 1}, passage)
		if err != nil || entry != nil {
			t.Errorf("the index still has %+v, %v", entry, err)
		}
	}
	if left, err := stage.records.Remains(t.Context(), taken.Object); err != nil || len(left.Places) != 0 {
		t.Errorf("%+v is left, %v", left, err)
	}
	proven := decode[struct {
		Derivatives []wire.ID `json:"derivatives"`
	}](t, stage.Chain.Only(t, "w.deletion").Fields)
	if !slices.Equal(proven.Derivatives, []wire.ID{made[0].ID, made[1].ID, made[2].ID}) {
		t.Errorf("proven are %v, made were %+v", proven.Derivatives, made)
	}
	for _, derivative := range made {
		var event struct {
			Derivative wire.ID `json:"derivative"`
			Cause      wire.ID `json:"cause"`
		}
		stage.events.Expect(t, "k09.derivative.invalidated", &event)
		if event.Derivative != derivative.ID || event.Cause != taken.Object {
			t.Errorf("event %+v", event)
		}
	}
}

func TestABrokenItemStopsNobody(t *testing.T) {
	stage := derive(t)
	stage.must("%PDF-1.4\n1 0 obj", map[string]any{"media_type": "application/pdf", "external_id": "broken.pdf"})
	stage.must("Trips are free.", nil)
	stage.finds("trips", "Trips are free.")
	stage.idle(1)
	if code := stage.unit.Log.Attribute(t, "work given up", "code"); code != "unreadable" {
		t.Errorf("the reason is %s", code)
	}
}

func TestWorkWaitsForAProgramThatIsAway(t *testing.T) {
	stage := derive(t)
	waits := func() (count int) {
		for _, message := range stage.unit.Log.Messages() {
			if message == "work waits" {
				count++
			}
		}
		return count
	}
	for name, words := range map[string]string{knowledgetest.Extraction: "buses", knowledgetest.Search: "trams"} {
		before := waits()
		knowledgetest.Outage(t, name, func() {
			stage.must("The "+words+" are free.", nil)
			knowledgetest.Await(t, "a worker without "+name, func() bool { return waits() > before })
		})
		stage.finds(words, "The "+words+" are free.")
		stage.idle(0)
	}
	if code := stage.unit.Log.Attribute(t, "work waits", "code"); code != "k09.unavailable.provider" {
		t.Errorf("the reason is %s", code)
	}
}
