// Tests of the vectors with the real index and a stand-in for the model gateway K10 (K09 LLD 3.1).

package main

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/choice"
)

// near waits until these texts have vectors and nothing else of the source of this test has.
func (l lookup) near(words string, texts ...string) (entries []knowledge.Entry) {
	l.t.Helper()
	knowledgetest.Await(l.t, "vectors near to "+words, func() bool {
		found, err := l.vectors.Search(servicetest.Run(l.t), knowledge.Partition{Area: area, Generation: 1},
			knowledge.Question{Vector: knowledgetest.VectorOf(words), Sources: []wire.ID{l.source.ID}, Limit: 10})
		entries = found
		return err == nil && slices.EqualFunc(found, texts, func(entry knowledge.Entry, text string) bool {
			return entry.Passage.Text == text
		})
	})
	return entries
}

func TestWhatWasDeliveredHasVectors(t *testing.T) {
	stage := derive(t)
	taken := stage.must("Trips are free.", map[string]any{"sensitivity_label": "General"})
	stage.idle(0)
	stage.must("Buses cost money.", map[string]any{"external_id": "b", "sensitivity_label": "General"})
	stage.idle(0)
	stage.near("gratis journeys", "Trips are free.", "Buses cost money.")
	made := stage.made(taken.Object, knowledge.VectorIndex)
	if len(made) != 1 || made[0].Generator != knowledgetest.Model || !made[0].Complete {
		t.Fatalf("derivatives %+v", made)
	}
	proven := slices.ContainsFunc(stage.Chain.Entries("w.derivative"), func(each trusttest.Entry) bool {
		fields := decode[derived](t, each.Fields)
		return fields.Derivative == made[0].ID && fields.Kind == "vector" && fields.Generator == knowledgetest.Model &&
			fields.Original == string(taken.Object)+"@1"
	})
	if !proven {
		t.Error("the vectors have no entry in the evidence chain")
	}
	// The first question lets the gateway choose the model, for the class of content without a label.
	questions := stage.models.Asked()
	expect(t, questions[0], "confidential", "")
	for _, asked := range questions[1:] {
		expect(t, asked, "internal", knowledgetest.Model)
	}
}

// expect checks a question to the gateway. The unit asks for itself, in the area of the item and under a
// purpose that K03 decides about.
func expect(t *testing.T, asked knowledgetest.Asked, class, model string) {
	t.Helper()
	token := asked.Call.Token
	if token == nil || token.Subject != "s-k09" || token.Area != area || asked.Call.Purpose != "ingest" {
		t.Errorf("asked as %+v", asked.Call)
	}
	if asked.Class != class || asked.Model != model {
		t.Errorf("asked for the class %s and the model %q", asked.Class, asked.Model)
	}
}

func TestOnlyTheCurrentStateHasVectors(t *testing.T) {
	stage := derive(t)
	stage.must("Trips are free.", nil)
	stage.near("trips", "Trips are free.")
	stage.must("Trips cost money.", nil)
	stage.near("trips", "Trips cost money.")
	stage.must("Trips cost money.", map[string]any{"title": "Journeys"})
	stage.idle(0)
	if found := stage.near("trips", "Trips cost money.")[0]; found.Described.Title != "Journeys" {
		t.Errorf("the title is %q", found.Described.Title)
	}
	stage.must("Trips cost money.", map[string]any{"media_type": "image/png"})
	stage.near("trips")
	stage.must("Trips are free again.", nil)
	stage.near("trips", "Trips are free again.")
	// A vector is found before its work has ended, and the removal would wait for the whole time of that attempt.
	stage.idle(0)
	if _, refused := stage.delete(connector); refused != nil {
		t.Fatal(refused)
	}
	stage.near("trips")
	stage.idle(0)
}

func TestVectorsFollowWhenTheGatewayIsBack(t *testing.T) {
	stage := derive(t)
	stage.models.Fail("unavailable.provider")
	stage.must("Trips are free.", nil)
	stage.finds("trips", "Trips are free.")
	stage.models.Fail("")
	stage.near("trips", "Trips are free.")
	knowledgetest.Outage(t, knowledgetest.Vectors, func() {
		stage.must("Trips cost money.", nil)
		stage.finds("trips", "Trips cost money.")
	})
	stage.near("trips", "Trips cost money.")
	stage.idle(0)
}

func TestAClassWithoutAModelIsFoundByItsWords(t *testing.T) {
	stage := derive(t)
	stage.models.Refuse("internal")
	for _, name := range []string{"a", "b", "c"} {
		stage.must("Buses are free.", map[string]any{"external_id": name, "sensitivity_label": "General"})
	}
	stage.must("Trams are free.", nil)
	stage.near("free", "Trams are free.")
	stage.finds("buses", "Buses are free.", "Buses are free.", "Buses are free.")
	refusals := 0
	for _, asked := range stage.models.Asked() {
		if asked.Class == "internal" {
			refusals++
		}
	}
	// Every worker can ask before the first answer has come.
	if refusals == 0 || refusals > 2 {
		t.Errorf("the gateway was asked %d times", refusals)
	}
	knowledgetest.Await(t, "the work that was refused", func() bool {
		left, err := stage.records.Pending(t.Context())
		return err == nil && left[knowledge.Embed] == knowledge.Pending{Refused: 3}
	})
}

func TestAModelThatComesLaterGivesTheVectors(t *testing.T) {
	stage := derive(t)
	stage.models.Refuse("internal")
	stage.must("Buses are free.", map[string]any{"sensitivity_label": "General"})
	refused := func() bool {
		left, err := stage.records.Pending(t.Context())
		return err == nil && left[knowledge.Embed] == knowledge.Pending{Refused: 1}
	}
	knowledgetest.Await(t, "the work that was refused", refused)
	stage.models.Refuse()
	stage.finds("buses", "Buses are free.")
	if !refused() {
		t.Error("K09 has asked again without a reason")
	}
	stage.events.Tell(t, choice.Gateway, "k10.rules.changed", map[string]any{
		"area": area, "revision": 1, "evidence": stage.source.Evidence,
	})
	stage.near("buses", "Buses are free.")
	stage.idle(0)
}
