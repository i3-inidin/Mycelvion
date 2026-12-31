// Tests of statements as evidence: which of them a question finds, what a reader gets of them, and what
// happens when one ends meanwhile.

package retrieval_test

import (
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// told returns an area with an item and a statement about it.
func told(t *testing.T) (*standIns, knowledge.Statement) {
	t.Helper()
	stage := newArea()
	return stage, stage.say("Trips are good.", stage.add(t, stage.addSource("graph"), "Trips are free."))
}

func TestAStatementIsEvidenceOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, made := told(t)
		made.Status, made.Language, made.ValidUntil = knowledge.Reviewed, "en", made.Created.Add(time.Hour)
		made.Review = &knowledge.Review{By: "p-2", At: made.Created, Justification: seal("Yes.", made.ReasonPlace())}
		stage.statements[made.ID] = made
		// One whose validity has ended is found: the reader sees when that was.
		time.Sleep(2 * time.Hour)
		result := stage.ask(t, nil)
		if !slices.Equal(texts(result), []string{"Trips are free.", "Trips are good."}) ||
			result.Completeness != retrieval.Complete ||
			!slices.Equal(stage.wanted.Spaces, []string{"handbook", "team"}) {
			t.Fatalf("%s: found %v in %v", result.Completeness, texts(result), stage.wanted.Spaces)
		}
		expected := retrieval.Evidence{
			Passage: made.ID, Text: "Trips are good.", Anchor: retrieval.Anchor{Object: made.ID, Revision: 1, End: 15},
			Source:   retrieval.Origin{Standard: "statement", Trust: "internal"},
			Modified: wire.At(made.Created), Language: "en", Route: "index", DataClass: "internal",
			RightsCheck: "index", Score: 1.0 / 62, Evidence: result.Evidence[1].Evidence,
			Statement: &retrieval.Worth{
				ID: made.ID, Status: knowledge.Reviewed, Origin: "human", Created: wire.At(made.Created),
				ValidUntil: wire.At(made.ValidUntil),
				Review:     &retrieval.Reviewer{By: "p-2", At: wire.At(made.Created)},
			},
		}
		if !reflect.DeepEqual(result.Evidence[1], expected) {
			t.Errorf("the statement is\n%+v\nexpected\n%+v", result.Evidence[1], expected)
		}
		text, err := json.Marshal(result.Evidence[1])
		if err != nil || strings.Contains(string(text), "rights_version") || strings.Contains(string(text), "Yes.") ||
			!strings.Contains(string(text), `"source":{"standard":"statement"`) {
			t.Errorf("it is given out as %s, %v", text, err)
		}
		proven, err := json.Marshal(stage.proven[1].Fields)
		if err != nil || len(stage.proven) != 2 ||
			!strings.Contains(string(proven), string(made.ID)+"/"+string(made.ID)+"@1") {
			t.Errorf("proven are %+v, %s, %v", stage.proven, proven, err)
		}
	})
}

func TestWhichStatementsAQuestionFinds(t *testing.T) {
	type change = func(stage *standIns, made *knowledge.Statement, question *retrieval.Question)
	status := func(is, least knowledge.Status) change {
		return func(_ *standIns, made *knowledge.Statement, question *retrieval.Question) {
			made.Status, question.MinStatus = is, least
		}
	}
	for name, each := range map[string]struct {
		change change
		found  bool
	}{
		"a proposal":              {status(knowledge.Proposal, ""), true},
		"one that is good enough": {status(knowledge.Reviewed, knowledge.Reviewed), true},
		"a better one":            {status(knowledge.Authoritative, knowledge.Proven), true},
		"one that is worth less":  {status(knowledge.Proven, knowledge.Reviewed), false},
		"an invalid one":          {status(knowledge.Invalid, ""), false},
		"a rejected one":          {status(knowledge.Rejected, ""), false},
		"one for later": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Question) {
			made.ValidFrom = time.Now().Add(time.Hour)
		}, false},
		"an erased one": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Question) {
			made.Text = keys.Sealed{}
		}, false},
		"one of another area": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Question) {
			made.Area = "legal"
		}, false},
		"a denied one": {func(stage *standIns, made *knowledge.Statement, _ *retrieval.Question) {
			stage.deny(*made)
		}, false},
		"with another text in the index": {func(stage *standIns, _ *knowledge.Statement, _ *retrieval.Question) {
			stage.papers[1].entry.Passage.Text = "Trips are bad."
		}, false},
		"above its space": {func(stage *standIns, _ *knowledge.Statement, _ *retrieval.Question) {
			stage.sources[0].DataClassDefault = "confidential"
		}, false},
		"in the wanted space": {func(_ *standIns, _ *knowledge.Statement, question *retrieval.Question) {
			question.Spaces = []string{"handbook"}
		}, true},
		"in another space": {func(_ *standIns, _ *knowledge.Statement, question *retrieval.Question) {
			question.Spaces = []string{"team"}
		}, false},
		"in another space than the index says": {
			func(_ *standIns, made *knowledge.Statement, question *retrieval.Question) {
				made.Space, question.Spaces = "team", []string{"handbook"}
			}, false,
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage, made := told(t)
			result := stage.ask(t, func(question *retrieval.Question) {
				// The item is never found, although K03 would allow it.
				question.OnlyStatements = true
				each.change(stage, &made, question)
				stage.statements[made.ID] = made
			})
			if (len(result.Evidence) == 1) != each.found || len(stage.proven) != len(result.Evidence) ||
				len(result.Evidence) == 1 && result.Evidence[0].Passage != made.ID {
				t.Errorf("%s: found %v, proven %+v", name, texts(result), stage.proven)
			}
			if stage.wanted.Sources == nil || len(stage.wanted.Sources) != 0 ||
				result.Completeness != retrieval.Complete {
				t.Errorf("%s: %s, looked in %v", name, result.Completeness, stage.wanted.Sources)
			}
		})
	}
}

func TestATokenForOneSpaceFindsOnlyItsStatements(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, made := told(t)
		for space, count := range map[string]int{"handbook": 1, "team": 0} {
			reader, question := retrieval.Reader{Area: area, Spaces: []string{space}}, retrieval.NewQuestion()
			result, err := stage.service().Search(t.Context(), reader, question)
			if err != nil || len(result.Evidence) != count {
				t.Errorf("in %s: %+v, %v", space, result, err)
			}
			if _, err := stage.service().Passage(t.Context(), reader, made.ID); unseen(err) != (count == 0) {
				t.Errorf("cited in %s: %v", space, err)
			}
		}
	})
}

func TestWhatHappensToAStatementDuringTheDecision(t *testing.T) {
	for name, each := range map[string]struct {
		change func(made *knowledge.Statement)
		shown  []knowledge.Status
	}{
		"rejected": {func(made *knowledge.Statement) { made.Status = knowledge.Rejected }, nil},
		"replaced": {func(made *knowledge.Statement) { made.Status = knowledge.Invalid }, nil},
		"erased":   {func(made *knowledge.Statement) { made.Text = keys.Sealed{} }, nil},
		"reviewed": {
			func(made *knowledge.Statement) { made.Status = knowledge.Reviewed },
			[]knowledge.Status{knowledge.Reviewed},
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage, made := told(t)
			stage.meanwhile = func() {
				each.change(&made)
				stage.statements[made.ID] = made
			}
			result := stage.ask(t, func(question *retrieval.Question) { question.OnlyStatements = true })
			var shown []knowledge.Status
			for _, evidence := range result.Evidence {
				shown = append(shown, evidence.Statement.Status)
			}
			if !slices.Equal(shown, each.shown) || len(stage.proven) != len(shown) {
				t.Errorf("%s: shown are %v, proven %+v", name, shown, stage.proven)
			}
		})
	}
}

func TestEvidenceNamesOnlyRelationsThatThePersonMaySee(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, made := told(t)
		on := stage.papers[0]
		hidden, seen := stage.say("Nobody knows.", on), []knowledge.Relation{}
		stage.deny(hidden)
		for range 100 {
			seen = append(seen, knowledge.Relation{Kind: knowledge.Related, Statement: stage.say("Else.", on).ID})
		}
		stage.papers = stage.papers[:2]
		made.Relations = append([]knowledge.Relation{{Kind: knowledge.Contradicts, Statement: hidden.ID}}, seen...)
		stage.statements[made.ID] = made
		result := stage.ask(t, func(question *retrieval.Question) { question.OnlyStatements = true })
		if len(result.Evidence) != 1 || !slices.Equal(result.Evidence[0].Statement.Relations, seen) {
			t.Errorf("found %+v", result.Evidence)
		}
	})
}

func TestRelationsAreDecidedInPortions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, made := told(t)
		on, found := stage.papers[0], []knowledge.Statement{made}
		for range 11 {
			found = append(found, stage.say("Trips are good.", on))
		}
		// The index finds these twelve, and none of the others.
		stage.byWords = stage.papers[1:]
		for _, each := range found {
			for range 100 {
				other := knowledge.Relation{Kind: knowledge.Related, Statement: stage.say("Else.", on).ID}
				each.Relations = append(each.Relations, other)
			}
			stage.statements[each.ID] = each
		}
		result := stage.ask(t, func(question *retrieval.Question) { question.Limit = 12 })
		if len(result.Evidence) != 12 || len(stage.asked) != 12+1200 {
			t.Fatalf("found %d, K03 was asked about %d", len(result.Evidence), len(stage.asked))
		}
		for _, each := range result.Evidence {
			if len(each.Statement.Relations) != 100 {
				t.Errorf("%d relations", len(each.Statement.Relations))
			}
		}
	})
}

func TestStatementsAnswerLikeASource(t *testing.T) {
	const words, meaning = "search", "compare"
	for name, each := range map[string]struct {
		mode         retrieval.Mode
		away         []string
		completeness retrieval.Completeness
		missing      []string
	}{
		"both indexes":  {retrieval.Auto, nil, retrieval.Complete, nil},
		"only vectors":  {retrieval.Auto, []string{words}, retrieval.Partial, []string{"statement"}},
		"only words":    {retrieval.Auto, []string{meaning}, retrieval.Complete, nil},
		"no index":      {retrieval.Auto, []string{words, meaning}, retrieval.Unavailable, nil},
		"nobody to ask": {retrieval.OnlyLive, nil, retrieval.Complete, nil},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage, _ := told(t)
			stage.model, stage.byMeaning = "words/1", stage.papers
			for _, index := range each.away {
				stage.faults[index] = problems.New("unavailable.provider")
			}
			result := stage.ask(t, func(question *retrieval.Question) {
				question.OnlyStatements, question.Mode = true, each.mode
			})
			found := each.completeness != retrieval.Unavailable && each.mode != retrieval.OnlyLive
			if result.Completeness != each.completeness || !slices.Equal(result.Missing, each.missing) ||
				(len(result.Evidence) == 1) != found {
				t.Errorf("%s: %+v", name, result)
			}
		})
	}
}
