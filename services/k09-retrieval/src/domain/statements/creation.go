// New statements (2.2).

package statements

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/statement"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// New is what a person wants to say. The JSON names are those of k09.retrieval.v1.
type New struct {
	Space    string `json:"space"`
	Text     string `json:"text"`
	Language string `json:"language"`
	// Sources are the passages that it rests on.
	Sources []wire.ID `json:"sources"`
	// Owners are responsible for it; without them the person is.
	Owners     []wire.Pseudonym     `json:"owners"`
	ValidFrom  wire.Timestamp       `json:"valid_from"`
	ValidUntil wire.Timestamp       `json:"valid_until"`
	Relations  []knowledge.Relation `json:"relations"`
	// Scope are the groups that may read it; without it the readers of the space do.
	Scope []string `json:"scope"`
}

// Create adds a statement as a part of the current change, and returns it without its text. That one the
// author knows, and nothing keeps it in the clear.
func (s *Service) Create(ctx context.Context, by Author, wanted New) (*retrieval.Statement, error) {
	if wrong := wanted.wrong(); wrong != "" {
		return nil, s.Problems.New("invalid.request", problem.WithDetail(wrong))
	}
	space, err := s.writable(ctx, by, wanted.Space)
	if err != nil {
		return nil, err
	}
	grounds, err := s.Readings.Grounds(ctx, by.Reader, wanted.Sources, wanted.related())
	if err != nil {
		return nil, err
	}
	if err := s.fits(grounds.Class, space); err != nil {
		return nil, err
	}
	made := knowledge.Statement{
		ID: wire.NewID(), Area: by.Area, Space: space.ID, Status: knowledge.Proposal, Author: by.Person,
		Owners: wanted.Owners, Scope: wanted.Scope, Language: wanted.Language, ValidFrom: wanted.ValidFrom.Time,
		ValidUntil: wanted.ValidUntil.Time, Sources: grounds.Sources, Relations: wanted.Relations,
		Hash: wire.SHA256([]byte(wanted.Text)), Created: wire.Now().Time,
	}
	if len(made.Owners) == 0 {
		made.Owners = []wire.Pseudonym{by.Person}
	}
	old, err := s.hold(ctx, &made, grounds)
	if err != nil {
		return nil, err
	}
	if made.Text, err = s.Texts.Seal(ctx, []byte(wanted.Text), made.TextPlace()); err != nil {
		return nil, err
	}
	saved, err := s.Changes.Carry(ctx,
		replacing(statement.Step{Change: statement.Created, Statement: made}, old)...)
	if err != nil {
		return nil, err
	}
	return retrieval.Describe(&saved[0], grounds.Class.ID), nil
}

// wrong returns what is wrong with a wish that has the form of the contract, or nothing.
func (n *New) wrong() string {
	replaced := 0
	for _, relation := range n.Relations {
		if relation.Kind == knowledge.Replaces {
			replaced++
		}
	}
	noPerson := func(owner wire.Pseudonym) bool { return !owner.IsPerson() }
	switch {
	case slices.ContainsFunc(n.Owners, noPerson):
		return "owners: only people can be responsible for a statement"
	case !n.ValidFrom.IsZero() && !n.ValidUntil.IsZero() && !n.ValidFrom.Before(n.ValidUntil.Time):
		return "valid_until: it is not after valid_from"
	case replaced > 1:
		return "relations: a statement replaces at most one other"
	}
	return ""
}

// related returns the statements it has a relation to, each once.
func (n *New) related() (ids []wire.ID) {
	for _, relation := range n.Relations {
		if !slices.Contains(ids, relation.Statement) {
			ids = append(ids, relation.Statement)
		}
	}
	return ids
}

// fits returns an error when a statement would have a higher class than its space allows.
func (s *Service) fits(class catalogue.Class, space *knowledge.Space) error {
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return err
	}
	if limit, named := classes.Class(space.DataClass); !named || class.Rank > limit.Rank {
		return s.Problems.New("invalid.data_class",
			problem.WithDetail("the sources are "+class.ID+", the space takes "+space.DataClass))
	}
	return nil
}

// hold makes sure that nobody deletes a source before the statement is there, and returns the statement
// that it is to replace. That one is empty when it replaces none.
func (s *Service) hold(
	ctx context.Context, made *knowledge.Statement, grounds *retrieval.Grounds,
) (old knowledge.Statement, err error) {
	var objects []wire.ID
	for _, source := range made.Sources {
		objects = append(objects, source.Object)
	}
	left, err := s.Records.HoldItems(ctx, objects)
	if err != nil {
		return old, err
	}
	for _, object := range objects {
		if _, there := left[object]; !there {
			return old, s.Problems.New("invalid.not_found")
		}
	}
	id := made.Replaced()
	if id == "" {
		return old, nil
	}
	if grounds.Related[id].Space != made.Space {
		return old, s.Problems.New("invalid.request",
			problem.WithDetail("relations: a statement replaces only one of its own space"))
	}
	held, err := s.Records.HoldStatements(ctx, []wire.ID{id})
	return held[id], err
}
