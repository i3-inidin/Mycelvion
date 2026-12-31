// Tests of questions and citations over the contract, with the real programs (K09 LLD 4).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// refuses checks the reason with which the unit refuses a call.
func (c *caller) refuses(purpose, operation string, input client.Input, code string) {
	c.stage.t.Helper()
	switch refused := c.call(purpose, operation, input, nil); {
	case refused == nil:
		c.stage.t.Errorf("%s is answered, expected %s", operation, code)
	case refused.Code != code:
		c.stage.t.Errorf("%s is refused with %s, %s, expected %s", operation, refused.Code, refused.Detail, code)
	}
}

func TestAPersonFindsOnlyWhatTheyMayRead(t *testing.T) {
	stage := furnish(t)
	_, passage := stage.put("Trips are free.", nil)
	stage.put("Trips of the board are paid.", func(_ *knowledge.Object, rights *knowledge.Rights) {
		rights.Persons = []wire.Pseudonym{administrator}
	})
	for _, person := range []wire.Pseudonym{employee, administrator} {
		found := stage.ask(person, "trips")
		if len(found.Evidence) != 1 || (found.Evidence[0].Passage == passage) != (person == employee) {
			t.Errorf("%s found %+v", person, found.Evidence)
		}
	}
	// Whoever may read nothing gets the same answer as whoever asks for something that is not there.
	person := stage.as("p-01h2xcejqtf2nbrexx3vqjhp49", area)
	denied, _ := person.fetch(question, "retrieve", asking("trips", nil), nil)
	nothing, _ := person.fetch(question, "retrieve", asking("submarines", nil), nil)
	if denied == nil || nothing == nil || string(denied.Body) != string(nothing.Body) {
		t.Errorf("denied: %+v, nothing there: %+v", denied, nothing)
	}
}

func TestWhatIsFoundLeadsToItsSource(t *testing.T) {
	stage := furnish(t)
	object, passage := stage.put("Trips are free.", nil)
	found := stage.ask(employee, "trips")
	if len(found.Evidence) != 1 || found.Completeness != retrieval.Complete || found.Searched != "fulltext" {
		t.Fatalf("the answer is %+v", found)
	}
	only := found.Evidence[0]
	if only.Passage != passage || only.Text != "Trips are free." || only.Title != "Travel rules" ||
		only.Source.Link != "https://files.example.org/travel" || only.Anchor.Object != object {
		t.Errorf("found %+v", only)
	}
	entry := stage.Chain.Only(t, "f.retrieval.evidence")
	proven := decode[struct {
		Evidence string    `json:"evidence"`
		Words    wire.Hash `json:"query_hash"`
	}](t, entry.Fields)
	if entry.Principal != employee || entry.Purpose != question ||
		proven.Evidence != string(object)+"/"+string(passage)+"@1" || proven.Words != wire.SHA256([]byte("trips")) {
		t.Errorf("proven is %+v, %+v", entry, proven)
	}
}

func TestWhoLosesARightLosesItAtOnce(t *testing.T) {
	stage := furnish(t)
	person, readers := stage.as(employee, area), []wire.Pseudonym{employee, administrator}
	taken, first := stage.put("Trips are free.", nil)
	stale, second := stage.put("Trips are long.", nil)
	restricted, third := stage.put("Trips are few.", func(object *knowledge.Object, _ *knowledge.Rights) {
		object.Label = "Highly Confidential"
	})
	if found := stage.ask(employee, "trips"); len(found.Evidence) != 2 {
		t.Fatalf("found %+v", found.Evidence)
	}
	stage.change(taken, knowledge.NewRights(nil, readers[1:], ""))
	stage.change(stale, knowledge.Rights{Stale: true})
	if found := stage.ask(employee, "trips"); len(found.Evidence) != 0 || found.Completeness != retrieval.Complete {
		t.Errorf("after the change: %+v", found)
	}
	for object, passage := range map[wire.ID]wire.ID{taken: first, stale: second, restricted: third} {
		person.refuses(question, "getPassage", cited(passage), "k09.invalid.not_found")
		person.refuses(question, "getOriginal", original(object), "k09.invalid.not_found")
	}
	// The source says again who may read the second item.
	stage.change(stale, knowledge.NewRights(nil, readers, ""))
	if found := stage.ask(employee, "trips"); len(found.Evidence) != 1 || found.Evidence[0].Passage != second {
		t.Errorf("found %+v", found.Evidence)
	}
}

func TestWhatWasCitedIsThereAgain(t *testing.T) {
	stage := furnish(t)
	person := stage.as(employee, area)
	object, passage := stage.put("Trips are free.", nil)
	empty, _ := stage.put("", nil)
	var again retrieval.Evidence
	person.must(question, "getPassage", cited(passage), &again)
	if again.Text != "Trips are free." || again.Title != "Travel rules" || again.Anchor.Object != object {
		t.Errorf("the passage is %+v", again)
	}
	for id, content := range map[wire.ID]string{object: "Trips are free.", empty: ""} {
		output, refused := person.fetch(question, "getOriginal", original(id), nil)
		if refused != nil {
			t.Fatalf("original of %q: %v", content, refused)
		}
		hash, mediaType := output.Header.Get("Digest"), output.Header.Get("Mycelvion-Media-Type")
		if string(output.Body) != content || hash != string(wire.SHA256([]byte(content))) || mediaType != "text/plain" {
			t.Errorf("original %q with %v, expected %q", output.Body, output.Header, content)
		}
	}
	if count := len(stage.Chain.Entries("f.retrieval.evidence")); count != 3 {
		t.Errorf("%d entries about what was given out", count)
	}
	person.refuses(question, "getPassage", cited(wire.NewID()), "k09.invalid.not_found")
	person.refuses("learn", "getOriginal", original(object), "k09.forbidden.denied")
}

func TestATokenLeadsOnlyWhereItsScopeSays(t *testing.T) {
	stage := furnish(t)
	space := knowledge.Space{
		ID: "handbook", Area: area, Name: "Handbook", DataClass: "internal", Writers: []string{"editors"},
		Readers: []string{}, Evidence: somewhere,
	}
	if err := stage.records.SaveSpace(t.Context(), space); err != nil {
		t.Fatal(err)
	}
	stage.source.Space = "handbook"
	if err := stage.records.SaveSource(t.Context(), stage.source); err != nil {
		t.Fatal(err)
	}
	_, passage := stage.put("Trips are free.", nil)
	as := func(scope string) *caller {
		return stage.with(callctx.Token{Subject: employee, Area: area, Scope: scope})
	}
	for scope, count := range map[string]int{
		"read:knowledge": 1, "write:space/team read:space/handbook": 1, "read:space/team": 0,
	} {
		var found retrieval.Result
		as(scope).must(question, "retrieve", asking("trips", nil), &found)
		if len(found.Evidence) != count {
			t.Errorf("with %s: found %+v", scope, found.Evidence)
		}
	}
	as("read:space/team").refuses(question, "getPassage", cited(passage), "k09.invalid.not_found")
	inHandbook := asking("trips", map[string]any{"spaces": []string{"handbook"}})
	as("read:space/team").refuses(question, "retrieve", inHandbook, "k09.forbidden.denied")
	as("write:knowledge").refuses(question, "retrieve", asking("trips", nil), "k09.forbidden.denied")
	agent := callctx.Token{
		Subject: employee, Area: area, Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"},
		Delegation: wire.NewID(), Autonomy: "supervised",
		Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	}
	stage.with(agent).refuses(question, "retrieve", asking("trips", nil), "k09.unavailable.not_built")
}

func TestReactionsWhenSomethingIsAway(t *testing.T) {
	stage := furnish(t)
	person := stage.as(employee, area)
	object, passage := stage.put("Trips are free.", nil)
	knowledgetest.Outage(t, knowledgetest.Search, func() {
		found := stage.ask(employee, "trips")
		if found.Completeness != retrieval.Unavailable || found.Searched != "" || len(found.Evidence) != 0 {
			t.Errorf("without the index: %+v", found)
		}
		person.refuses(question, "getPassage", cited(passage), "k09.unavailable.provider")
	})
	knowledgetest.Await(t, "the index", func() bool { return len(stage.ask(employee, "trips").Evidence) == 1 })
	knowledgetest.Outage(t, knowledgetest.Originals, func() {
		person.refuses(question, "getOriginal", original(object), "k09.unavailable.provider")
	})
	for name, each := range map[string]struct {
		fail func(reason string)
		code string
	}{
		"K03": {stage.Rules.Fail, "k09.halted.provider"},
		"K13": {stage.Chain.Fail, "k09.halted.evidence"},
	} {
		t.Log("without", name)
		each.fail("halted.provider")
		person.refuses(question, "retrieve", asking("trips", nil), each.code)
		person.refuses(question, "getPassage", cited(passage), each.code)
		person.refuses(question, "getOriginal", original(object), each.code)
		each.fail("")
	}
	stage.Vault.Fail("halted.provider")
	person.refuses(question, "getOriginal", original(object), "k09.halted.keys")
}
