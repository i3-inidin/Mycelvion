// Test of a statement in the real indexes: it gets there, and leaves them with a source of it.

package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// say saves a statement that rests on a passage and orders its publishing, as the other unit does.
func (l lookup) say(text string, on knowledge.Passage) wire.ID {
	l.t.Helper()
	made := knowledge.Statement{
		ID: wire.NewID(), Area: area, Space: "handbook", Status: knowledge.Proposal, Author: clerk,
		Owners: []wire.Pseudonym{clerk}, Hash: wire.SHA256([]byte(text)), Created: time.Now(),
		Sources:  []knowledge.Support{{Passage: on.ID, Object: on.Object, Revision: on.Revision}},
		Evidence: l.source.Evidence,
	}
	box := keys.NewService(l.Client("k09", keys.Provider(l.Vault.Address), nil), servicetest.Catalogue(l.t, "k09")).
		Box(knowledge.Sealing)
	var err error
	if made.Text, err = box.Seal(servicetest.Run(l.t), []byte(text), made.TextPlace()); err != nil {
		l.t.Fatal(err)
	}
	err = l.records.Write(l.t.Context(), func(ctx context.Context) error {
		space := knowledge.Space{
			ID: "handbook", Area: area, Name: "Handbook", DataClass: "internal", Evidence: made.Evidence,
		}
		return errors.Join(l.records.SaveSpace(ctx, space), l.records.SaveStatements(ctx, made),
			l.records.Order(ctx, knowledge.Publish, made.ID, 1))
	})
	if err != nil {
		l.t.Fatal(err)
	}
	return made.ID
}

// spoken waits until both indexes have exactly these statements of the space.
func (l lookup) spoken(expected ...wire.ID) {
	l.t.Helper()
	in, ctx := knowledge.Partition{Area: area, Generation: 1}, servicetest.Run(l.t)
	wanted := knowledge.Question{
		Words: "journeys", Vector: knowledgetest.VectorOf("journeys"), Spaces: []string{"handbook"}, Limit: 10,
	}
	same := func(entry knowledge.Entry, id wire.ID) bool { return entry.Passage.ID == id }
	knowledgetest.Await(l.t, "the statements in both indexes", func() bool {
		byWords, first := l.index.Search(ctx, in, wanted)
		byMeaning, second := l.vectors.Search(ctx, in, wanted)
		return errors.Join(first, second) == nil && slices.EqualFunc(byWords, expected, same) &&
			slices.EqualFunc(byMeaning, expected, same)
	})
}

func TestAStatementLeavesTheIndexesWithItsSource(t *testing.T) {
	stage := derive(t)
	stage.must("Trips are free.", nil)
	source := stage.finds("trips", "Trips are free.")[0].Passage
	stage.idle(0)
	stage.spoken(stage.say("Journeys cost nothing.", source))
	stage.idle(0)
	if _, refused := stage.delete(connector); refused != nil {
		t.Fatal(refused)
	}
	stage.spoken()
	stage.idle(0)
}
