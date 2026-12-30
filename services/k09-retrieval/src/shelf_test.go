// A stage with knowledge on it. The programs that keep it are the real ones; what is in them was put there
// with the libraries that the other unit of K09 uses after a delivery.

package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/fulltext"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/originals"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/vectors"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

const question = "answer-question"

// somewhere is the place of entries that the tests did not write.
var somewhere = wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("entry"))}

// shelf is the running unit with a source, whose items the tests put on it.
type shelf struct {
	*stage
	records *records.Database
	index   *fulltext.Index
	vectors *vectors.Index
	keeper  *originals.Keeper
	source  knowledge.Source
}

// furnish runs the unit with its programs and a source without items. K03 allows the reading to the
// persons whom the rights of an item name. Nothing gets a vector.
func furnish(t *testing.T) *shelf {
	t.Helper()
	return furnishWith(t, func(*stage) {})
}

// furnishWith is furnish with something more around the unit.
func furnishWith(t *testing.T, more func(around *stage)) *shelf {
	t.Helper()
	made := &shelf{stage: prepare(t), source: knowledge.Source{
		ID: wire.NewID(), Area: area, Name: "files", Standard: "graph", Connector: "k09-connector-files", IDM: "main",
		Mode: knowledge.TakenOver, MappingVersion: 1, Evidence: somewhere,
		Settings: knowledge.Settings{
			Labels: "microsoft-purview", DataClassDefault: "internal", Writers: knowledge.Curated,
		},
	}}
	maps.Copy(made.settings, knowledgetest.StartOriginals(t, made.Installation))
	maps.Copy(made.settings, knowledgetest.StartSearch(t, made.Installation))
	more(made.stage)
	steps, err := records.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := storetest.OpenWith(t, made.Installation, made.settings, steps)
	if err != nil {
		t.Fatal(err)
	}
	catalogue := servicetest.Catalogue(t, "k09")
	made.records = records.New(opened, catalogue)
	sealing := keys.NewService(made.Client("k09-ingest", keys.Provider(made.Vault.Address), nil), catalogue)
	_, err = unittest.Run(t, made.Installation, "k09-ingest", made.settings,
		func(_ context.Context, base *unit.Base) error {
			made.index, made.vectors = fulltext.Open(base), vectors.Open(base)
			made.keeper = originals.NewKeeper(sealing, originals.Open(base), catalogue)
			return base.Settings.Err()
		})
	if err := errors.Join(err, made.records.SaveSource(t.Context(), made.source),
		made.records.SaveSync(t.Context(), made.source.ID, knowledge.Sync{LastFullSync: wire.Now()})); err != nil {
		t.Fatal(err)
	}
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		readers, _ := asked.Resource.Attributes["reader_persons"].([]any)
		return asked.Action == "read" && slices.Contains(readers, any(string(asked.Subject)))
	})
	made.run()
	return made
}

// put keeps a text that the employee may read, and returns its object and its passage. An empty text has
// no passage.
func (s *shelf) put(
	text string, change func(object *knowledge.Object, rights *knowledge.Rights),
) (object, passage wire.ID) {
	s.t.Helper()
	described := knowledge.Description{Title: "Travel rules", Link: "https://files.example.org/travel"}
	name, err := described.Hash()
	if err != nil {
		s.t.Fatal(err)
	}
	item := knowledge.Object{
		ID: wire.NewID(), Source: s.source.ID, Area: area, Name: string(wire.NewID()), Revision: 1, Rights: 1,
		Described: name, Confirmed: time.Now(), Evidence: somewhere,
	}
	rights := knowledge.NewRights(nil, []wire.Pseudonym{employee}, "")
	rights.Version, rights.Evidence = 1, somewhere
	if change != nil {
		change(&item, &rights)
	}
	revision := knowledge.Revision{
		Object: item.ID, Number: 1, Content: wire.SHA256([]byte(text)), Size: len(text), MediaType: "text/plain",
		Modified: time.Now(), Evidence: somewhere,
	}
	ctx := servicetest.Run(s.t)
	if err := s.keeper.Keep(ctx, area, &revision, []byte(text), described); err != nil {
		s.t.Fatal(err)
	}
	var passages []knowledge.Passage
	if text != "" {
		only, err := knowledge.Passage{Object: item.ID, Revision: 1, End: len(text), Text: text}.Identified()
		if err != nil {
			s.t.Fatal(err)
		}
		passages, passage = append(passages, only), only.ID
	}
	in := knowledge.Partition{}
	err = s.records.Write(ctx, func(ctx context.Context) (err error) {
		if in, err = s.records.Begin(ctx, area); err != nil {
			return err
		}
		return errors.Join(s.records.SaveObject(ctx, item), s.records.SaveRevision(ctx, revision),
			s.records.SaveRights(ctx, item.ID, rights),
			s.records.SaveText(ctx, in, knowledge.Input{Object: item.ID, Revision: 1}, nil, passages))
	})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, each := range passages {
		entry := knowledge.Entry{Passage: each, Described: described, Source: s.source.ID}
		if err := s.index.Put(ctx, in, []knowledge.Entry{entry}); err != nil {
			s.t.Fatal(err)
		}
	}
	return item.ID, passage
}

// change saves new rights of an object, as the other unit does when its source reports them.
func (s *shelf) change(object wire.ID, rights knowledge.Rights) {
	s.t.Helper()
	item, err := s.records.Item(s.t.Context(), object)
	if err != nil || item == nil {
		s.t.Fatalf("object %s: %+v, %v", object, item, err)
	}
	item.Rights++
	rights.Version, rights.Evidence = item.Rights, somewhere
	err = errors.Join(s.records.SaveRights(s.t.Context(), object, rights), s.records.SaveObject(s.t.Context(), *item))
	if err != nil {
		s.t.Fatal(err)
	}
}

// ask asks a question for a person and returns the answer.
func (s *shelf) ask(person wire.Pseudonym, words string) *retrieval.Result {
	s.t.Helper()
	answer := &retrieval.Result{}
	s.as(person, area).must(question, "retrieve", asking(words, nil), answer)
	return answer
}

// asking is a question with some members of its own.
func asking(words string, own map[string]any) client.Input {
	body := map[string]any{"query": words}
	maps.Copy(body, own)
	return client.Input{Body: body}
}

// original names an original of the first revision.
func original(object wire.ID) client.Input {
	return client.Input{Path: map[string]string{"object": string(object), "revision": "1"}}
}

// cited names a passage.
func cited(passage wire.ID) client.Input {
	return client.Input{Path: map[string]string{"passage": string(passage)}}
}
