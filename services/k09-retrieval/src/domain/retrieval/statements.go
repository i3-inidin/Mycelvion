// Statements: who may read one, and what they get of it (2.2).

package retrieval

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ownStandard is the standard of what K09 keeps itself.
const ownStandard = "statement"

// errChanged is the cause when the text of a statement is not the one that was written.
var errChanged = errors.New("the text of the statement has another hash than its metadata")

// said is a statement with everything that decides who may read it.
type said struct {
	knowledge.Statement
	space knowledge.Space
	class catalogue.Class
}

// statements returns those of the statements that the reader can reach at all.
func (s *Service) statements(ctx context.Context, from *stock, ids []wire.ID) (map[wire.ID]*said, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	known, err := s.Records.Statements(ctx, ids)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(known, func(_ wire.ID, each knowledge.Statement) bool {
		return each.Area != from.in.Area || !from.leadsInto(each.Space) || each.Erased()
	})
	var objects []wire.ID
	for _, each := range known {
		for _, source := range each.Sources {
			objects = append(objects, source.Object)
		}
	}
	marks, err := s.Records.Marks(ctx, objects)
	if err != nil {
		return nil, err
	}
	spaces, err := s.Records.Spaces(ctx, from.in.Area)
	if err != nil {
		return nil, err
	}
	found := map[wire.ID]*said{}
	for id, each := range known {
		if made := from.placed(each, spaces, marks); made != nil {
			found[id] = made
			continue
		}
		s.Log.WarnContext(ctx, "statement rests on more than its space may have", slog.String("id", string(id)))
	}
	return found, nil
}

// placed returns a statement with its space and its data class: the highest that its sources have now.
// It returns nothing when the space may not have that class, or nobody may keep it.
func (s *stock) placed(
	statement knowledge.Statement, spaces []knowledge.Space, marks map[wire.ID]knowledge.Mark,
) *said {
	made := &said{Statement: statement}
	for index, each := range statement.Sources {
		mark := marks[each.Object]
		from, there := s.all[mark.Source]
		if !there {
			return nil
		}
		class, named := from.ClassOf(mark.Label, s.classes)
		if !named || class.LiveCheck == catalogue.LiveOnly {
			return nil
		}
		if index == 0 || class.Rank > made.class.Rank {
			made.class = class
		}
	}
	at := slices.IndexFunc(spaces, func(space knowledge.Space) bool { return space.ID == statement.Space })
	if at < 0 {
		return nil
	}
	made.space = spaces[at]
	limit, named := s.classes.Class(made.space.DataClass)
	if !named || made.class.Rank > limit.Rank {
		return nil
	}
	return made
}

// id returns the statement.
func (s *said) id() wire.ID { return s.ID }

// document returns the statement as K03 decides about it: by its class like every document, and by the
// readers that it has itself. Nobody may read it only because they have written it.
func (s *said) document() decision.Resource {
	readers := s.Scope
	if readers == nil {
		readers = s.space.Readers
	}
	return decision.Resource{Type: "Document", ID: string(s.ID), Attributes: map[string]any{
		"area": s.Area, "data_class": s.class.ID, "source": ownStandard, "space": s.Space, "readers": readers,
		"reader_persons": s.Owners,
	}}
}

// rightsVersion returns 0. The readers of a statement are a part of it and of its space, and K09 has no
// older state of them.
func (s *said) rightsVersion() int { return 0 }

// age returns 0: no source has to confirm the readers of a statement.
func (s *said) age(time.Time) time.Duration { return 0 }

// Reading is a statement that a person may read, with the decision about it.
type Reading struct {
	*said

	allowed *decided
	// related are the statements it has a relation to, as far as the person can reach them.
	related map[wire.ID]*said
}

// Statement returns a statement if the person may read it. What does not exist and what they may not read
// look the same.
func (s *Service) Statement(ctx context.Context, reader Reader, id wire.ID) (*Reading, error) {
	made := &Reading{}
	err := s.Records.Read(ctx, func(ctx context.Context) error {
		reached, err := s.stock(ctx, reader, nil)
		if err != nil {
			return err
		}
		found, err := s.statements(ctx, reached, []wire.ID{id})
		if err != nil || found[id] == nil {
			return err
		}
		made.said = found[id]
		var others []wire.ID
		for _, relation := range made.Relations {
			others = append(others, relation.Statement)
		}
		made.related, err = s.statements(ctx, reached, others)
		return err
	})
	if err != nil {
		return nil, err
	}
	if made.said == nil {
		return nil, s.Problems.New("invalid.not_found")
	}
	wanted := slices.AppendSeq([]*said{made.said}, maps.Values(made.related))
	if made.allowed, err = decide(ctx, s.Rights, wanted); err != nil {
		return nil, err
	}
	if !made.allowed.allows(made.said) {
		return nil, s.Problems.New("invalid.not_found")
	}
	return made, nil
}

// Show gives a statement out that the person may read, as it is now, and proves that they got it (I-03).
// They see only its relations to statements that they may read as well.
func (s *Service) Show(ctx context.Context, reading *Reading, now knowledge.Statement) (*Statement, error) {
	made := Describe(&now, reading.class.ID)
	made.Relations = slices.DeleteFunc(slices.Clone(now.Relations), func(relation knowledge.Relation) bool {
		other, reached := reading.related[relation.Statement]
		return !reached || !reading.allowed.allows(other)
	})
	text, err := s.Texts.Open(ctx, now.Text, now.TextPlace())
	if err != nil {
		return nil, err
	}
	if made.Text = string(text); wire.SHA256(text) != now.Hash {
		return nil, s.Problems.New("internal.bad_response", problem.WithCause(errChanged))
	}
	if now.Review != nil {
		reason, err := s.Texts.Open(ctx, now.Review.Justification, now.ReasonPlace())
		if err != nil {
			return nil, err
		}
		made.Review = &Review{By: now.Review.By, At: wire.At(now.Review.At), Justification: string(reason)}
	}
	itself := knowledge.Support{Passage: now.ID, Object: now.ID, Revision: 1}
	entry := proof{decided: reading.allowed, now: time.Now()}.entry(itself.Ref(), reading)
	if _, err := s.Chain.WriteAll(ctx, []evidence.Entry{entry}); err != nil {
		return nil, err
	}
	return made, nil
}

// Describe returns a statement as people get it, still without its text and its review.
func Describe(of *knowledge.Statement, class string) *Statement {
	made := &Statement{
		ID: of.ID, Area: of.Area, Space: of.Space, Status: of.Status, Origin: of.Origin(), Language: of.Language,
		Owners: of.Owners, Relations: of.Relations, Scope: of.Scope, DataClass: class, Created: wire.At(of.Created),
		Evidence: of.Evidence,
	}
	for _, source := range of.Sources {
		made.Sources = append(made.Sources, source.Passage)
	}
	if !of.ValidFrom.IsZero() {
		made.ValidFrom = wire.At(of.ValidFrom)
	}
	if !of.ValidUntil.IsZero() {
		made.ValidUntil = wire.At(of.ValidUntil)
	}
	return made
}
