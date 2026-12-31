// Tests of the search by meaning with the real index and a stand-in for the model gateway K10.

package main

import (
	"maps"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// compared is a shelf whose items have vectors.
type compared struct {
	*shelf
	models *knowledgetest.Models
}

// compare runs the unit with everything that the search by meaning needs.
func compare(t *testing.T) compared {
	t.Helper()
	var made compared
	made.shelf = furnishWith(t, func(around *stage) {
		made.models = knowledgetest.StartModels(t, around.Kernel)
		maps.Copy(around.settings, made.models.Settings)
		maps.Copy(around.settings, knowledgetest.StartVectors(t, around.Installation))
	})
	return made
}

// put keeps a text that the employee may read, with its vector.
func (c compared) put(text string, change func(object *knowledge.Object, rights *knowledge.Rights)) wire.ID {
	c.t.Helper()
	ctx := servicetest.Run(c.t)
	_, passage := c.shelf.put(text, change)
	in, err := c.records.ChooseModel(ctx, knowledge.Partition{
		Area: area, Generation: 1, Model: knowledgetest.Model, Dimensions: knowledgetest.Dimensions,
	})
	if err != nil {
		c.t.Fatal(err)
	}
	entry, err := c.index.Get(ctx, in, passage)
	if err != nil || entry == nil {
		c.t.Fatalf("the entry is %+v, %v", entry, err)
	}
	err = c.vectors.Put(ctx, in, []knowledge.Entry{*entry}, [][]float32{knowledgetest.VectorOf(text)})
	if err != nil {
		c.t.Fatal(err)
	}
	return passage
}

func TestAPassageIsFoundByItsMeaning(t *testing.T) {
	stage := compare(t)
	passage := stage.put("Trips are free.", nil)
	stage.put("Trips of the board are paid.", func(_ *knowledge.Object, rights *knowledge.Rights) {
		rights.Persons = []wire.Pseudonym{administrator}
	})
	found := stage.ask(employee, "gratis journeys")
	if len(found.Evidence) != 1 || found.Evidence[0].Passage != passage || found.Searched != "hybrid" ||
		found.Completeness != retrieval.Complete || found.Evidence[0].Text != "Trips are free." {
		t.Errorf("the answer is %+v", found)
	}
	asked := stage.models.Asked()
	if len(asked) != 1 || asked[0].Call.Token.Subject != employee || asked[0].Call.Token.Area != area ||
		asked[0].Call.Purpose != question || asked[0].Class != "confidential" || asked[0].Model != knowledgetest.Model {
		t.Errorf("the gateway was asked %+v", asked)
	}
}

func TestAnAnswerSaysWhichIndexIsMissing(t *testing.T) {
	stage := compare(t)
	stage.put("Trips are free.", nil)
	expect := func(what, searched string, completeness retrieval.Completeness) {
		t.Helper()
		found := stage.ask(employee, "trips")
		if len(found.Evidence) != 1 || found.Searched != searched || found.Completeness != completeness {
			t.Errorf("without %s: %+v", what, found)
		}
	}
	stage.models.Refuse("confidential")
	expect("a model", "fulltext", retrieval.Complete)
	stage.models.Refuse()
	stage.models.Fail("unavailable.provider")
	expect("the gateway", "fulltext", retrieval.Complete)
	stage.models.Fail("")
	knowledgetest.Outage(t, knowledgetest.Vectors, func() { expect("vectors", "fulltext", retrieval.Complete) })
	knowledgetest.Outage(t, knowledgetest.Search, func() { expect("full text", "vector", retrieval.Partial) })
	knowledgetest.Await(t, "both indexes", func() bool { return stage.ask(employee, "trips").Searched == "hybrid" })
}
