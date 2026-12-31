// Tests of what a question finds, in which order, and with which proof.

package retrieval_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

var everybody = retrieval.Reader{Area: area}

// ask asks a question that has to be answered.
func (s *standIns) ask(t *testing.T, change func(question *retrieval.Question)) *retrieval.Result {
	t.Helper()
	question := retrieval.NewQuestion()
	question.Words = "trips"
	if change != nil {
		change(&question)
	}
	result, err := s.service().Search(t.Context(), everybody, question)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// texts returns the texts of an answer in their order.
func texts(result *retrieval.Result) []string {
	found := []string{}
	for _, each := range result.Evidence {
		found = append(found, each.Text)
	}
	return found
}

func TestAPassageComesWithEverythingThatLeadsBackToIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		source := stage.addSource("graph")
		found := stage.add(t, source, "Trips are free.")
		time.Sleep(90 * time.Second)
		result := stage.ask(t, nil)
		if len(result.Evidence) != 1 {
			t.Fatalf("found %v", texts(result))
		}
		passage, origin := found.entry.Passage, retrieval.Origin{
			ID: source.ID, Standard: "graph", Link: found.entry.Described.Link, Trust: "internal",
		}
		expected := &retrieval.Result{
			Snapshot:     retrieval.Snapshot{Generation: 1, Watermark: 7, Policy: "policy-3"},
			Completeness: retrieval.Complete, Searched: "fulltext",
			Evidence: []retrieval.Evidence{{
				Passage: passage.ID, Text: "Trips are free.", Title: "About Trips are free.", Language: "en",
				Anchor:   retrieval.Anchor{Object: passage.Object, Revision: 1, End: 15, Page: 2, Path: "Rules"},
				Source:   origin,
				Modified: wire.At(found.known.Modified), Route: "index", DataClass: "internal", RightsVersion: 1,
				RightsCheck: "index", Score: 1.0 / 61, Evidence: result.Evidence[0].Evidence,
			}},
		}
		if !reflect.DeepEqual(result, expected) {
			t.Errorf("the answer is\n%+v\nexpected\n%+v", result, expected)
		}
		if len(stage.proven) != 1 || stage.proven[0].Type != "f.retrieval.evidence" {
			t.Fatalf("proven is %+v", stage.proven)
		}
		var proven map[string]any
		if text, err := json.Marshal(stage.proven[0].Fields); err != nil || json.Unmarshal(text, &proven) != nil {
			t.Fatalf("%s, %v", text, err)
		}
		batch, _ := proven["batch"].(string)
		if _, err := wire.ParseID(batch); err != nil {
			t.Errorf("the batch is %s", batch)
		}
		if fields := map[string]any{
			"evidence": string(passage.Object) + "/" + string(passage.ID) + "@1", "decision": "allowed",
			"rule": "readers", "route": "index", "query_hash": string(wire.SHA256([]byte("trips"))), "batch": batch,
			"rights_version": 1.0, "rights_check": "index", "rights_age_s": 90.0, "index_generation": 1.0,
		}; !reflect.DeepEqual(proven, fields) {
			t.Errorf("proven is\n%v\nexpected\n%v", proven, fields)
		}
	})
}

func TestOnlyWhatIsInForceIsFound(t *testing.T) {
	for name, change := range map[string]func(stage *standIns, lost *paper){
		"unknown to the metadata":  func(_ *standIns, lost *paper) { lost.known = nil },
		"replaced":                 func(_ *standIns, lost *paper) { lost.known.Current = false },
		"of an old revision":       func(_ *standIns, lost *paper) { lost.object.Revision = 2 },
		"with another text":        func(_ *standIns, lost *paper) { lost.entry.Passage.Text = "Trips cost money." },
		"with an old title":        func(_ *standIns, lost *paper) { lost.object.Described = wire.SHA256(nil) },
		"deleted":                  func(_ *standIns, lost *paper) { lost.object = nil },
		"of a stopped source":      func(stage *standIns, _ *paper) { stage.sources[1].Stopped = true },
		"of another area":          func(_ *standIns, lost *paper) { lost.object.Area = "finance" },
		"of an unknown data class": func(_ *standIns, lost *paper) { lost.object.Label = "Secretive" },
		"denied":                   func(stage *standIns, lost *paper) { stage.denied = append(stage.denied, lost) },
		"that nobody may keep": func(stage *standIns, _ *paper) {
			stage.sources[1].DataClassDefault = "personal-special"
		},
		"deleted during the decision": func(stage *standIns, lost *paper) {
			stage.meanwhile = func() { lost.object = nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stage := newArea()
				stage.add(t, stage.addSource("graph"), "Trips are free.")
				lost := stage.add(t, stage.addSource("git"), "Trips are long.")
				change(stage, lost)
				result := stage.ask(t, nil)
				if !slices.Equal(texts(result), []string{"Trips are free."}) || len(stage.proven) != 1 {
					t.Errorf("found %v, proven %+v", texts(result), stage.proven)
				}
				if result.Completeness != retrieval.Complete || result.Missing != nil {
					t.Errorf("the answer hints at something: %s, %v", result.Completeness, result.Missing)
				}
			})
		})
	}
}

func TestTheBestAllowedPassagesAreGivenOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		source := stage.addSource("graph")
		for _, text := range []string{"First.", "Second.", "Third.", "Fourth."} {
			stage.add(t, source, text)
		}
		// The passage of the last item is one more of the second.
		again := stage.papers[3]
		again.known.Passage.Object, again.object = stage.papers[1].object.ID, nil
		again.entry.Described = stage.papers[1].entry.Described
		stage.denied = stage.papers[:1]
		stage.meanwhile = func() { stage.deletions = 8 }
		result := stage.ask(t, func(question *retrieval.Question) { question.Limit = 2 })
		if !slices.Equal(texts(result), []string{"Second.", "Third."}) {
			t.Errorf("found %v", texts(result))
		}
		if result.Evidence[0].Score != 1.0/62 || result.Evidence[1].Score != 1.0/63 {
			t.Errorf("scores %v, %v", result.Evidence[0].Score, result.Evidence[1].Score)
		}
		if result.Snapshot.Watermark != 8 {
			t.Errorf("the answer knows the deletions until %d", result.Snapshot.Watermark)
		}
		if stage.wanted.Limit != 200 || len(stage.asked) != 3 {
			t.Errorf("the index was asked for %d passages, K03 about %d items", stage.wanted.Limit, len(stage.asked))
		}
		result = stage.ask(t, func(question *retrieval.Question) { question.Limit = 3 })
		if !slices.Equal(texts(result), []string{"Second.", "Third.", "Fourth."}) {
			t.Errorf("with a second passage of an item: found %v", texts(result))
		}
	})
}

func TestWhatK03LearnsAboutAnItem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		files, wiki := stage.addSource("graph"), stage.addSource("git")
		// The rights of the first item have changed; nobody has read the new ones yet.
		changed, mapped := stage.add(t, files, "Trips are free."), stage.add(t, wiki, "Trips are long.")
		changed.object.Rights = 2
		wiki.Mode, wiki.Mapping = knowledge.Mapped, map[string][]string{"rules": {"editors"}}
		wiki.MappingVersion, wiki.Space = 4, "handbook"
		mapped.object.Container, mapped.object.Rights, mapped.rights = "rules", 0, knowledge.Rights{}
		result := stage.ask(t, nil)
		document := func(of *paper, source *knowledge.Source, own map[string]any) decision.Resource {
			own["area"], own["data_class"], own["source"] = area, "internal", source.ID
			return decision.Resource{Type: "Document", ID: string(of.object.ID), Attributes: own}
		}
		if expected := []decision.Resource{
			document(changed, files, map[string]any{
				"readers": []string{"staff"}, "reader_persons": []wire.Pseudonym{clerk}, "owner": clerk,
			}),
			document(mapped, wiki, map[string]any{
				"readers": []string{"editors"}, "reader_persons": []wire.Pseudonym(nil), "space": "handbook",
			}),
		}; !reflect.DeepEqual(stage.asked, expected) {
			t.Errorf("K03 was asked\n%+v\nexpected\n%+v", stage.asked, expected)
		}
		if !slices.Equal(texts(result), []string{"Trips are long."}) || result.Evidence[0].RightsVersion != 4 {
			t.Errorf("the answer is %+v", result)
		}
	})
}

func TestTheSearchStaysWithinTheSpaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		handbook, files, team := stage.addSource("git"), stage.addSource("graph"), stage.addSource("imap")
		handbook.Space, team.Space = "handbook", "team"
		for name, each := range map[string]struct {
			token, question []string
			expected        []*knowledge.Source
		}{
			"everything":               {nil, nil, []*knowledge.Source{handbook, files, team}},
			"nothing named":            {nil, []string{}, []*knowledge.Source{handbook, files, team}},
			"one of a question":        {nil, []string{"team"}, []*knowledge.Source{team}},
			"those of a token":         {[]string{"handbook", "team"}, nil, []*knowledge.Source{handbook, team}},
			"one of those of a token":  {[]string{"handbook", "team"}, []string{"team"}, []*knowledge.Source{team}},
			"none that a token allows": {[]string{"handbook"}, []string{"team"}, nil},
		} {
			question := retrieval.NewQuestion()
			question.Words, question.Spaces, question.Languages = "trips", each.question, []string{}
			stage.wanted = nil
			reader := retrieval.Reader{Area: area, Spaces: each.token}
			if _, err := stage.service().Search(t.Context(), reader, question); err != nil {
				t.Fatal(err)
			}
			var asked, expected []wire.ID
			if stage.wanted != nil {
				asked = stage.wanted.Sources
			}
			for _, source := range each.expected {
				expected = append(expected, source.ID)
			}
			slices.Sort(expected)
			if !slices.Equal(asked, expected) {
				t.Errorf("%s: asked for %v, expected %v", name, asked, expected)
			}
			if stage.wanted != nil && stage.wanted.Languages != nil {
				t.Errorf("%s: an empty list of languages became a condition", name)
			}
		}
	})
}

func TestNoAnswerWithoutTheTrustKernel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		stage.add(t, stage.addSource("graph"), "Trips are free.")
		question := retrieval.NewQuestion()
		for _, step := range []string{"classes", "sources", "decide", "prove"} {
			away := errors.New(step)
			stage.faults = map[string]error{step: away}
			result, err := stage.service().Search(t.Context(), everybody, question)
			if !errors.Is(err, away) || result != nil {
				t.Errorf("without %s: %+v, %v", step, result, err)
			}
		}
		// Whoever does not wait any longer gets no answer that looks like one.
		stage.faults, stage.takes["search"] = nil, time.Second
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		if result, err := stage.service().Search(ctx, everybody, question); err == nil {
			t.Errorf("after the end of the call: %+v", result)
		}
	})
}
