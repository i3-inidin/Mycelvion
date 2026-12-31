// Tests of statements: who gets one, what they get of it, and what a new one can rest on.

package retrieval_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// library are the statements of an area with its knowledge spaces.
type library struct {
	spaces     []knowledge.Space
	statements map[wire.ID]knowledge.Statement
}

func (s *standIns) Watermark(context.Context) (int64, error) { return s.deletions, nil }

func (l *library) Spaces(context.Context, wire.Area) ([]knowledge.Space, error) { return l.spaces, nil }

func (l *library) Statements(_ context.Context, ids []wire.ID) (map[wire.ID]knowledge.Statement, error) {
	found := map[wire.ID]knowledge.Statement{}
	for _, id := range ids {
		if statement, known := l.statements[id]; known {
			found[id] = statement
		}
	}
	return found, nil
}

// Open returns the text that seal has sealed for the same place.
func (l *library) Open(_ context.Context, sealed keys.Sealed, place string) ([]byte, error) {
	text, fits := strings.CutPrefix(string(sealed.Data), place+":")
	if !fits {
		return nil, errors.New("this is sealed for another place")
	}
	return []byte(text), nil
}

// seal stands for the sealing of a text.
func seal(text, place string) keys.Sealed {
	return keys.Sealed{Data: []byte(place + ":" + text)}
}

func (s *standIns) Marks(_ context.Context, objects []wire.ID) (map[wire.ID]knowledge.Mark, error) {
	found := map[wire.ID]knowledge.Mark{}
	for _, each := range s.papers {
		if each.object != nil && slices.Contains(objects, each.object.ID) {
			found[each.object.ID] = knowledge.Mark{
				Source: each.object.Source, Label: each.object.Label, Origin: knowledge.Origin{
					Container: each.object.Container, ExternalAuthor: each.object.ExternalAuthor,
				},
			}
		}
	}
	return found, nil
}

// say adds a statement of the clerk to the space handbook, and to the index. It rests on the given papers.
func (s *standIns) say(text string, on ...*paper) knowledge.Statement {
	if s.statements == nil {
		s.statements = map[wire.ID]knowledge.Statement{}
		s.spaces = []knowledge.Space{
			{ID: "team", Area: area, DataClass: "internal"},
			{ID: "handbook", Area: area, DataClass: "internal", Readers: []string{"staff"}},
		}
	}
	made := knowledge.Statement{
		ID: wire.NewID(), Area: area, Space: "handbook", Status: knowledge.Proposal, Author: clerk,
		Owners: []wire.Pseudonym{clerk}, Hash: wire.SHA256([]byte(text)), Created: time.Now(),
	}
	for _, each := range on {
		made.Sources = append(made.Sources, knowledge.Support{
			Passage: each.known.Passage.ID, Object: each.object.ID, Revision: 1,
		})
	}
	made.Text = seal(text, made.TextPlace())
	s.statements[made.ID] = made
	entry := made.Entry(text)
	s.papers = append(s.papers, &paper{revision: &knowledge.Revision{Object: made.ID}, entry: &entry})
	return made
}

// deny lets K03 deny a statement.
func (s *standIns) deny(statement knowledge.Statement) {
	s.denied = append(s.denied, &paper{revision: &knowledge.Revision{Object: statement.ID}})
}

func TestAStatementIsReadLikeADocument(t *testing.T) {
	stage := newArea()
	wiki, papers := stage.addSource("graph"), []*paper{}
	for _, text := range []string{"Trips are free.", "Trips are long."} {
		papers = append(papers, stage.add(t, wiki, text))
	}
	wiki.DataClassDefault, wiki.Stopped = "public", true
	made := stage.say("Trips are good.", papers...)
	made.Review = &knowledge.Review{By: "p-2", At: made.Created, Justification: seal("It is true.", made.ReasonPlace())}
	made.Status, made.ValidUntil = knowledge.Reviewed, made.Created.Add(time.Hour)
	stage.statements[made.ID] = made
	reading, err := stage.service().Statement(t.Context(), everybody, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	asked := []decision.Resource{{Type: "Document", ID: string(made.ID), Attributes: map[string]any{
		"area": area, "data_class": "public", "source": "statement", "space": "handbook",
		"readers": []string{"staff"}, "reader_persons": []wire.Pseudonym{clerk},
	}}}
	if !reflect.DeepEqual(stage.asked, asked) {
		t.Errorf("K03 was asked %+v", stage.asked)
	}
	shown, err := stage.service().Show(t.Context(), reading, reading.Statement)
	if err != nil {
		t.Fatal(err)
	}
	expected := retrieval.Describe(&made, "public")
	expected.Text, expected.Relations = "Trips are good.", shown.Relations
	expected.Review = &retrieval.Review{By: "p-2", At: wire.At(made.Created), Justification: "It is true."}
	if !reflect.DeepEqual(shown, expected) || len(shown.Sources) != 2 || len(shown.Relations) != 0 {
		t.Errorf("shown is %+v, expected %+v", shown, expected)
	}
	proven, err := json.Marshal(stage.proven[0].Fields)
	place := string(made.ID) + "/" + string(made.ID) + "@1"
	if err != nil || len(stage.proven) != 1 || !strings.Contains(string(proven), place) ||
		strings.Contains(string(proven), "rights_version") {
		t.Errorf("proven are %+v, %s, %v", stage.proven, proven, err)
	}
}

func TestAStatementThatSomebodyMustNotSeeDoesNotExist(t *testing.T) {
	for name, change := range map[string]func(stage *standIns, made *knowledge.Statement){
		"unknown":          func(_ *standIns, made *knowledge.Statement) { made.ID = wire.NewID() },
		"denied":           func(stage *standIns, made *knowledge.Statement) { stage.deny(*made) },
		"of another area":  func(_ *standIns, made *knowledge.Statement) { made.Area = "legal" },
		"in another space": func(_ *standIns, made *knowledge.Statement) { made.Space = "team" },
		"without its text": func(_ *standIns, made *knowledge.Statement) { made.Text = keys.Sealed{} },
		"on a higher class": func(stage *standIns, _ *knowledge.Statement) {
			stage.sources[0].DataClassDefault = "restricted"
		},
		"on an unknown label": func(stage *standIns, _ *knowledge.Statement) {
			stage.papers[0].object.Label = "Top secret"
		},
	} {
		stage := newArea()
		made := stage.say("Trips are good.", stage.add(t, stage.addSource("graph"), "Trips are free."))
		id := made.ID
		change(stage, &made)
		delete(stage.statements, id)
		stage.statements[made.ID] = made
		reader := retrieval.Reader{Area: area, Spaces: []string{"handbook"}}
		if reading, err := stage.service().Statement(t.Context(), reader, id); reading != nil || !unseen(err) {
			t.Errorf("%s: %+v, %v", name, reading, err)
		}
	}
}

func TestARelationToAHiddenStatementIsHidden(t *testing.T) {
	stage := newArea()
	source := stage.add(t, stage.addSource("graph"), "Trips are free.")
	open, hidden, made := stage.say("One", source), stage.say("Two", source), stage.say("Three", source)
	stage.deny(hidden)
	visible := knowledge.Relation{Kind: knowledge.Related, Statement: open.ID}
	made.Relations = []knowledge.Relation{
		{Kind: knowledge.Contradicts, Statement: hidden.ID}, visible,
		{Kind: knowledge.Supports, Statement: wire.NewID()},
	}
	stage.statements[made.ID] = made
	reading, err := stage.service().Statement(t.Context(), everybody, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	shown, err := stage.service().Show(t.Context(), reading, made)
	if err != nil || !slices.Equal(shown.Relations, []knowledge.Relation{visible}) {
		t.Errorf("shown is %+v, %v", shown, err)
	}
}

func TestNoStatementLeavesWithoutItsTextAndItsProof(t *testing.T) {
	stage := newArea()
	made := stage.say("Trips are good.", stage.add(t, stage.addSource("graph"), "Trips are free."))
	reading, err := stage.service().Statement(t.Context(), everybody, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(now knowledge.Statement, code string) {
		t.Helper()
		shown, err := stage.service().Show(t.Context(), reading, now)
		if shown != nil || err == nil || problems.From(err).Code != code {
			t.Errorf("shown is %+v, %v, expected %s", shown, err, code)
		}
	}
	changed, moved := made, made
	changed.Text, moved.Text = seal("Trips are bad.", made.TextPlace()), seal("Trips are good.", "elsewhere")
	refused(changed, "k09.internal.bad_response")
	refused(moved, "k09.internal.unexpected")
	stage.faults["prove"] = problems.New("halted.evidence")
	refused(made, "k09.halted.evidence")
}

func TestWhatANewStatementRestsOn(t *testing.T) {
	stage := newArea()
	first := stage.add(t, stage.addSource("graph"), "Trips are free.")
	higher := stage.addSource("git")
	higher.DataClassDefault = "confidential"
	second := stage.add(t, higher, "Trips are long.")
	// Somebody can still cite what a later revision has replaced.
	first.known.Current, first.object.Revision = false, 2
	other := stage.say("Trips are good.", first)
	passages := []wire.ID{second.known.Passage.ID, first.known.Passage.ID}
	grounds, err := stage.service().Grounds(t.Context(), everybody, passages, []wire.ID{other.ID})
	if err != nil {
		t.Fatal(err)
	}
	expected := []knowledge.Support{
		{Passage: passages[0], Object: second.object.ID, Revision: 1},
		{Passage: passages[1], Object: first.object.ID, Revision: 1},
	}
	if !slices.Equal(grounds.Sources, expected) || grounds.Class.ID != "confidential" ||
		grounds.Related[other.ID].Space != "handbook" || len(stage.asked) != 3 || len(stage.proven) != 0 {
		t.Errorf("grounds %+v, asked %+v, proven %+v", grounds, stage.asked, stage.proven)
	}
}

func TestNobodyBuildsOnWhatTheyMustNotRead(t *testing.T) {
	const hidden = "k09.invalid.not_found"
	for name, each := range map[string]struct {
		change func(stage *standIns, source *paper, other *knowledge.Statement)
		code   string
	}{
		"an unknown passage": {func(_ *standIns, source *paper, _ *knowledge.Statement) {
			source.known = &knowledge.KnownPassage{}
		}, hidden},
		"a passage that K03 denies": {func(stage *standIns, source *paper, _ *knowledge.Statement) {
			stage.denied = append(stage.denied, source)
		}, hidden},
		"a passage with changed rights": {func(_ *standIns, source *paper, _ *knowledge.Statement) {
			source.object.Rights = 2
		}, hidden},
		"a passage of a stopped source": {func(stage *standIns, _ *paper, _ *knowledge.Statement) {
			stage.sources[0].Stopped = true
		}, hidden},
		"a passage that its source must confirm": {func(stage *standIns, _ *paper, _ *knowledge.Statement) {
			stage.sources[0].DataClassDefault, stage.sources[0].Live = "restricted", true
			stage.spaces[1].DataClass = "restricted"
		}, "k09.unavailable.not_built"},
		"an unknown statement": {func(stage *standIns, _ *paper, other *knowledge.Statement) {
			delete(stage.statements, other.ID)
		}, hidden},
		"a statement that K03 denies": {func(stage *standIns, _ *paper, other *knowledge.Statement) {
			stage.deny(*other)
		}, hidden},
		"no decision": {func(stage *standIns, _ *paper, _ *knowledge.Statement) {
			stage.faults["decide"] = problems.New("halted.provider")
		}, "k09.halted.provider"},
	} {
		stage := newArea()
		source := stage.add(t, stage.addSource("graph"), "Trips are free.")
		other := stage.say("Trips are good.", source)
		passage := source.known.Passage.ID
		each.change(stage, source, &other)
		_, err := stage.service().Grounds(t.Context(), everybody, []wire.ID{passage}, []wire.ID{other.ID})
		if err == nil || problems.From(err).Code != each.code {
			t.Errorf("%s: %v, expected %s", name, err, each.code)
		}
	}
}
