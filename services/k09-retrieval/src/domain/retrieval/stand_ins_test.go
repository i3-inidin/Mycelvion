// Stand-ins for everything that the answers need. They keep their state in memory.

package retrieval_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

const (
	area  = wire.Area("sales")
	clerk = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")

	// classes are the data classes as K03 ships them.
	classes = `{"version": "1", "data_classes": [
		{"id": "public", "rank": 0, "max_rights_age": "PT24H", "live_check": "never"},
		{"id": "internal", "rank": 1, "max_rights_age": "PT4H", "live_check": "never"},
		{"id": "confidential", "rank": 2, "max_rights_age": "PT1H", "live_check": "when_available"},
		{"id": "restricted", "rank": 3, "max_rights_age": "PT15M", "live_check": "required"},
		{"id": "personal-special", "rank": 4, "live_check": "live_only"}
	], "label_mapping": {"default_without_label": "confidential"}}`
)

var problems = problem.Shared("k09")

// paper is an item with one passage, and what the index has of it.
type paper struct {
	object   *knowledge.Object
	rights   knowledge.Rights
	revision *knowledge.Revision
	known    *knowledge.KnownPassage
	entry    *knowledge.Entry
}

// standIns are the knowledge of an area and everybody who looks after it.
type standIns struct {
	sources    []*knowledge.Source
	syncs      map[wire.ID]knowledge.Sync
	papers     []*paper
	generation int
	deletions  int64

	// model is that of the vectors, if the area has any. byWords and byMeaning are what the indexes find, the
	// best first; without byWords the full-text index finds everything.
	model              string
	byWords, byMeaning []*paper

	// denied are the objects that K03 denies, and meanwhile happens while it decides.
	denied    []*paper
	meanwhile func()
	// takes says how long a step takes, and faults has the errors of those that fail.
	takes  map[string]time.Duration
	faults map[string]error

	// wanted is what the index was asked, asked what K03 was asked, proven what K13 got, and opened says
	// how many descriptions were opened.
	wanted *knowledge.Question
	asked  []decision.Resource
	proven []evidence.Entry
	opened int
	// compared is what the index of the vectors was asked, and embedded what the model gateway got.
	compared *knowledge.Question
	embedded []string
}

// meaning is the index of the vectors.
type meaning struct{ *standIns }

// newArea returns an area without sources, whose last deletion had the number 7.
func newArea() *standIns {
	return &standIns{
		syncs: map[wire.ID]knowledge.Sync{}, generation: 1, deletions: 7, meanwhile: func() {},
		takes: map[string]time.Duration{}, faults: map[string]error{},
	}
}

// service returns the service with the stand-ins around it.
func (s *standIns) service() *retrieval.Service {
	return &retrieval.Service{
		Records: s, Index: s, Vectors: meaning{s}, Models: s, Originals: s, Rights: s, Chain: s, Classes: s,
		Problems: problems, Log: slog.New(slog.DiscardHandler),
	}
}

// addSource adds a source that has delivered everything, and that nobody asks live.
func (s *standIns) addSource(standard string) *knowledge.Source {
	made := &knowledge.Source{
		ID: wire.NewID(), Area: area, Name: standard, Standard: standard, Mode: knowledge.TakenOver,
		Settings: knowledge.Settings{DataClassDefault: "internal", Writers: knowledge.Curated},
	}
	s.sources = append(s.sources, made)
	s.syncs[made.ID] = knowledge.Sync{LastFullSync: wire.Now(), Reported: time.Now()}
	return made
}

// add adds an internal item with one passage. The index finds the items in the order of their adding.
func (s *standIns) add(t *testing.T, to *knowledge.Source, text string) *paper {
	t.Helper()
	described := knowledge.Description{Title: "About " + text, Link: "https://files.example.org/" + text}
	object := wire.NewID()
	passage, err := knowledge.Passage{
		Object: object, Revision: 1, End: len(text), Page: 2, Path: "Rules", Text: text, Language: "en",
	}.Identified()
	if err != nil {
		t.Fatal(err)
	}
	name, err := described.Hash()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := passage.Hash()
	if err != nil {
		t.Fatal(err)
	}
	known := passage
	known.Text, known.Path = "", ""
	made := &paper{
		object: &knowledge.Object{
			ID: object, Source: to.ID, Area: area, DataClass: "internal", Revision: 1, Rights: 1,
			Described: name, Confirmed: time.Now(),
		},
		rights: knowledge.Rights{
			Version: 1, Groups: []string{"staff"}, Persons: []wire.Pseudonym{clerk}, Owner: clerk,
		},
		revision: &knowledge.Revision{
			Object: object, Number: 1, Content: wire.SHA256([]byte(text)), MediaType: "text/plain",
		},
		known: &knowledge.KnownPassage{
			Passage: known, Hash: hash, Current: true, Modified: time.Now(), MediaType: "text/plain",
		},
		entry: &knowledge.Entry{Passage: passage, Described: described, Source: to.ID},
	}
	s.papers = append(s.papers, made)
	return made
}

// step lets the time of a step pass and returns its fault.
func (s *standIns) step(ctx context.Context, name string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.takes[name]):
		return s.faults[name]
	}
}

func (s *standIns) Read(ctx context.Context, work func(ctx context.Context) error) error {
	return work(ctx)
}

func (s *standIns) Partition(_ context.Context, of wire.Area) (knowledge.Partition, error) {
	return knowledge.Partition{Area: of, Generation: s.generation, Model: s.model}, nil
}

func (s *standIns) Sources(ctx context.Context, _ wire.Area) (all []knowledge.Source, err error) {
	for _, each := range s.sources {
		all = append(all, *each)
	}
	return all, s.step(ctx, "sources")
}

func (s *standIns) Syncs(context.Context, wire.Area) (map[wire.ID]knowledge.Sync, error) {
	return s.syncs, nil
}

func (s *standIns) Passages(
	_ context.Context, _ knowledge.Partition, ids []wire.ID,
) (map[wire.ID]knowledge.KnownPassage, error) {
	found := map[wire.ID]knowledge.KnownPassage{}
	for _, each := range s.papers {
		if each.known != nil && slices.Contains(ids, each.known.Passage.ID) {
			found[each.known.Passage.ID] = *each.known
		}
	}
	return found, nil
}

func (s *standIns) Items(_ context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error) {
	found := map[wire.ID]knowledge.Object{}
	for _, each := range s.papers {
		if each.object != nil && slices.Contains(ids, each.object.ID) {
			found[each.object.ID] = *each.object
		}
	}
	return found, nil
}

func (s *standIns) LastRights(_ context.Context, objects []wire.ID) (map[wire.ID]knowledge.Rights, error) {
	found := map[wire.ID]knowledge.Rights{}
	for _, each := range s.papers {
		if slices.Contains(objects, each.revision.Object) {
			found[each.revision.Object] = each.rights
		}
	}
	return found, nil
}

func (s *standIns) Revision(_ context.Context, object wire.ID, number int) (*knowledge.Revision, error) {
	for _, each := range s.papers {
		if each.revision.Object == object && each.revision.Number == number {
			return each.revision, nil
		}
	}
	return nil, nil
}

func (s *standIns) LastDeletion(context.Context) (int64, error) { return s.deletions, nil }

func (s *standIns) Search(
	ctx context.Context, _ knowledge.Partition, wanted knowledge.Question,
) (found []knowledge.Entry, err error) {
	s.wanted = &wanted
	named := s.byWords
	if named == nil {
		named = s.papers
	}
	return entriesOf(named, wanted.Sources), s.step(ctx, "search")
}

func (m meaning) Search(
	ctx context.Context, _ knowledge.Partition, wanted knowledge.Question,
) (found []knowledge.Entry, err error) {
	m.compared = &wanted
	return entriesOf(m.byMeaning, wanted.Sources), m.step(ctx, "compare")
}

func (s *standIns) Embed(ctx context.Context, model, class string, texts []string) (*knowledge.Vectors, error) {
	s.embedded = append(s.embedded, append([]string{model, class}, texts...)...)
	return &knowledge.Vectors{Model: model, Each: [][]float32{{1, 2}}}, s.step(ctx, "embed")
}

// entriesOf returns what an index has of papers from some sources.
func entriesOf(papers []*paper, sources []wire.ID) (found []knowledge.Entry) {
	for _, each := range papers {
		if each.entry != nil && slices.Contains(sources, each.entry.Source) {
			found = append(found, *each.entry)
		}
	}
	return found
}

func (s *standIns) Get(ctx context.Context, _ knowledge.Partition, passage wire.ID) (*knowledge.Entry, error) {
	for _, each := range s.papers {
		if each.entry != nil && each.entry.Passage.ID == passage {
			return each.entry, s.step(ctx, "get")
		}
	}
	return nil, s.step(ctx, "get")
}

func (s *standIns) Content(ctx context.Context, revision *knowledge.Revision) ([]byte, error) {
	return []byte("the content of " + revision.MediaType), s.step(ctx, "content")
}

func (s *standIns) Description(ctx context.Context, _ *knowledge.Revision) (knowledge.Description, error) {
	s.opened++
	return knowledge.Description{Title: "As it was", Link: "https://files.example.org/old"}, s.step(ctx, "open")
}

func (s *standIns) DecideAll(
	ctx context.Context, action string, resources []decision.Resource,
) (decision.Batch, error) {
	batch := decision.Batch{ID: wire.NewID(), PolicyVersion: "policy-3"}
	s.asked = append(s.asked, resources...)
	for _, resource := range resources {
		denied := action != "read" || slices.ContainsFunc(s.denied, func(each *paper) bool {
			return resource.ID == string(each.revision.Object)
		})
		batch.Results, batch.Rules = append(batch.Results, !denied), append(batch.Rules, []string{"readers"})
	}
	s.meanwhile()
	return batch, s.step(ctx, "decide")
}

func (s *standIns) WriteAll(ctx context.Context, entries []evidence.Entry) (places []wire.EvidenceRef, err error) {
	for _, entry := range entries {
		s.proven = append(s.proven, entry)
		places = append(places, wire.EvidenceRef{Sequence: uint64(len(s.proven)), Hash: wire.SHA256(nil)})
	}
	return places, s.step(ctx, "prove")
}

func (s *standIns) Catalogue() (*catalogue.Catalogue, error) {
	if err := s.faults["classes"]; err != nil {
		return nil, err
	}
	return catalogue.Read([]byte(classes))
}
