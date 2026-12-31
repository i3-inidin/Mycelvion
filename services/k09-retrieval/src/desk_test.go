// A desk at which people write and review statements: a shelf with knowledge spaces beside it.

package main

import (
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/api"
)

const (
	colleague = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp43")
	learning  = "learn"
)

// statementEntry has the fields of the evidence type k09.statement.
type statementEntry struct {
	Statement wire.ID          `json:"statement"`
	Change    string           `json:"change"`
	Status    knowledge.Status `json:"status"`
	Origin    string           `json:"origin"`
	Text      wire.Hash        `json:"text_hash"`
	Sources   []string         `json:"sources"`
}

// statementEvent is what the event about a statement says.
type statementEvent struct {
	Statement wire.ID           `json:"statement"`
	Status    knowledge.Status  `json:"status"`
	Owners    []wire.Pseudonym  `json:"owners"`
	Replaces  wire.ID           `json:"replaces"`
	Evidence  *wire.EvidenceRef `json:"evidence"`
}

// desk is a shelf with the knowledge space handbook, and somebody who hears about its statements. The
// employee and the colleague are among its readers and writers, the administrator is not.
func desk(t *testing.T) *shelf {
	t.Helper()
	return deskWith(t, func(around *stage) {
		around.events = knowledgetest.Listen(t, around.Installation, "k09", api.Events, "mycelvion.k09.statements")
		maps.Copy(around.settings, around.events.Settings)
	})
}

// deskWith is a desk with something else around the unit than somebody who hears about its statements.
func deskWith(t *testing.T, more func(around *stage)) *shelf {
	t.Helper()
	made := furnishWith(t, more)
	for _, id := range []string{"handbook", "team"} {
		err := made.records.SaveSpace(t.Context(), knowledge.Space{
			ID: id, Area: area, Name: id, DataClass: "internal", Writers: []string{"editors"},
			Readers: []string{"staff"}, Evidence: somewhere,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		named := func(member, who string) bool {
			all, _ := asked.Resource.Attributes[member].([]any)
			return slices.Contains(all, any(who))
		}
		inside := asked.Subject != administrator
		switch asked.Action {
		case "read":
			return named("reader_persons", string(asked.Subject)) || inside && named("readers", "staff")
		case "write":
			return inside && named("writers", "editors")
		}
		return false
	})
	return made
}

// shared lets the colleague read an item as well.
func shared(_ *knowledge.Object, rights *knowledge.Rights) {
	rights.Persons = append(rights.Persons, colleague)
}

// writer returns the calls of a person who may write about the knowledge of the area.
func (s *shelf) writer(person wire.Pseudonym) *caller {
	s.t.Helper()
	return s.with(callctx.Token{Subject: person, Area: area, Scope: "read:knowledge write:knowledge"})
}

// saying is a new statement for the handbook, with some members of its own.
func saying(text string, own map[string]any, sources ...wire.ID) client.Input {
	body := map[string]any{"space": "handbook", "text": text, "sources": sources}
	maps.Copy(body, own)
	return client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: body}
}

// replacingIt lets a new statement take the place of another one.
func replacingIt(old wire.ID) map[string]any {
	return map[string]any{"relations": []knowledge.Relation{{Kind: knowledge.Replaces, Statement: old}}}
}

// reviewing is the decision of a second person about a statement.
func reviewing(statement wire.ID, status knowledge.Status, why string) client.Input {
	return client.Input{
		Path: map[string]string{"statement": string(statement)},
		Body: map[string]any{"status": status, "justification": why},
	}
}

// changes returns what the evidence chain says about statements, as change and status of each.
func (s *shelf) changes() (all []string) {
	s.t.Helper()
	for _, entry := range s.Chain.Entries("k09.statement") {
		fields := decode[statementEntry](s.t, entry.Fields)
		all = append(all, fields.Change+" "+string(fields.Status))
	}
	return all
}

// hears checks the next event: it is about this statement, names its owner, and the one whose place it took.
func (s *shelf) hears(statement wire.ID, status knowledge.Status, owner wire.Pseudonym, replaced wire.ID) {
	s.t.Helper()
	var event statementEvent
	s.expect("k09.statement.changed", &event)
	if event.Statement != statement || event.Status != status || event.Replaces != replaced ||
		!slices.Equal(event.Owners, []wire.Pseudonym{owner}) || event.Evidence == nil {
		s.t.Errorf("event %+v, expected %s, %s, of %s, in the place of %q", event, statement, status, owner, replaced)
	}
}
