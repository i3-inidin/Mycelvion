package postgres_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Adopted implements postgres.Journal.
func (s *stage) Adopted(_ context.Context, _ pgx.Tx, adopted rulebook.Document) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adopted = append(s.adopted, adopted)
	return s.broken
}

// document returns a version of a rule in force, for an area or for all.
func (s *stage) document(id string, version int, area wire.Area) rulebook.Document {
	content := rulebook.Content{
		ID: id, Area: area, Tier: rulebook.TierDefault, Type: rulebook.Condition, Title: "No \"free\" lunch",
		ReasonCode: "lunch", Owner: "s-office", ActionTypes: []string{"mail.send"}, Rego: "package rule\n",
		Tests: []rulebook.Test{{Name: "speaks", Expected: true, Input: jsontext.Value(`{"mode":"write"}`)}},
	}
	hash, err := content.Hash()
	if err != nil {
		s.t.Fatal(err)
	}
	return rulebook.Document{
		Content: content, Version: version, Hash: hash, State: rulebook.Active, Changed: s.now(),
		Signature: jose.SignatureSet{Signatures: []jose.SetSignature{
			{Protected: "one", Signature: "first"}, {Protected: "other", Signature: "second"},
		}},
	}
}

// adopt lets an instance of the unit store documents.
func (s *stage) adopt(instance int, fresh ...rulebook.Document) {
	s.t.Helper()
	if err := postgres.NewRules(s.instances[instance]).Adopt(s.t.Context(), fresh); err != nil {
		s.t.Error(err)
	}
}

// listed compares the documents that the second instance finds.
func (s *stage) listed(find func(*postgres.Rules) ([]rulebook.Document, error), wanted ...rulebook.Document) {
	s.t.Helper()
	found, err := find(postgres.NewRules(s.instances[1]))
	if err != nil {
		s.t.Fatal(err)
	}
	var texts [2]string
	for index, documents := range [][]rulebook.Document{found, wanted} {
		for number := range documents {
			documents[number].Changed = documents[number].Changed.UTC()
		}
		text, err := json.Marshal(documents)
		if err != nil {
			s.t.Fatal(err)
		}
		texts[index] = string(text)
	}
	if texts[0] != texts[1] {
		s.t.Errorf("%s\ninstead of\n%s", texts[0], texts[1])
	}
}

// active returns the documents in force.
func active(t *testing.T) func(*postgres.Rules) ([]rulebook.Document, error) {
	return func(rules *postgres.Rules) ([]rulebook.Document, error) { return rules.Active(t.Context()) }
}

// of returns the documents that an area sees.
func of(t *testing.T, area wire.Area) func(*postgres.Rules) ([]rulebook.Document, error) {
	return func(rules *postgres.Rules) ([]rulebook.Document, error) { return rules.Of(t.Context(), area) }
}

func TestAVersionOfARuleComesIntoForceOnce(t *testing.T) {
	s := open(t)
	first := s.document("default.lunch", 1, "")
	together(8, func(index int) { s.adopt(index%2, first) })
	s.listed(active(t), first)
	if len(s.adopted) != 1 {
		t.Errorf("the chain hears of it %d times", len(s.adopted))
	}

	s.wait(time.Second)
	second := s.document("default.lunch", 2, "")
	together(8, func(index int) { s.adopt(index%2, second) })
	// An instance of the older program that comes late changes nothing.
	s.adopt(0, first)
	s.listed(active(t), second)
	first.State, first.Changed = rulebook.Superseded, second.Changed
	s.listed(of(t, "sales"), second, first)
	if len(s.adopted) != 2 {
		t.Errorf("the chain hears of both %d times", len(s.adopted))
	}
}

func TestAnAreaSeesItsOwnRulesAndThoseOfTheProduct(t *testing.T) {
	s := open(t)
	product, sales, finance := s.document("default.lunch", 1, ""), s.document("sales.lunch", 1, "sales"),
		s.document("finance.lunch", 1, "finance")
	s.adopt(0, product, sales, finance)
	s.listed(of(t, "sales"), product, sales)
	s.listed(active(t), product, finance, sales)
}

func TestARuleKeepsTheEntryAboutIt(t *testing.T) {
	s := open(t)
	made := s.document("default.lunch", 1, "")
	s.breaks(errors.New("no entry can be made"))
	if err := postgres.NewRules(s.instances[0]).Adopt(t.Context(), []rulebook.Document{made}); err == nil {
		t.Error("a rule is in force that nobody can prove")
	}
	s.listed(active(t))
	s.breaks(nil)
	s.adopt(0, made)
	made.Evidence = entry(7)
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		return postgres.Notes{}.Rule(t.Context(), tx, made.ID, made.Version, made.Evidence)
	})
	if err != nil {
		t.Fatal(err)
	}
	s.listed(active(t), made)
}
