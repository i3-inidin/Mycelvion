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
	trust knowledge.Trust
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
	found := map[wire.ID]*said{}
	for id, each := range known {
		if made := from.placed(each, marks); made != nil {
			found[id] = made
			continue
		}
		s.Log.WarnContext(ctx, "statement rests on more than its space may have", slog.String("id", string(id)))
	}
	return found, nil
}

// placed returns a statement with its space and its data class: the highest that its sources have now.
// It returns nothing when the space may not have that class, or nobody may keep it.
func (s *stock) placed(statement knowledge.Statement, marks map[wire.ID]knowledge.Mark) *said {
	class, known := statement.ClassOf(s.classes, marks, s.all)
	if !known {
		return nil
	}
	at := slices.IndexFunc(s.rooms, func(space knowledge.Space) bool { return space.ID == statement.Space })
	if at < 0 {
		return nil
	}
	limit, named := s.classes.Class(s.rooms[at].DataClass)
	if !named || class.Rank > limit.Rank {
		return nil
	}
	return &said{
		Statement: statement, space: s.rooms[at], class: class, trust: statement.TrustOf(marks, s.all, s.syncs),
	}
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
	made, err := s.tell(ctx, reading.said, now)
	if err != nil {
		return nil, err
	}
	made.Relations = visible(now.Relations, reading.allowed.rules)
	entry := proof{decided: reading.allowed, now: time.Now()}.entry(now.Itself().Ref(), reading)
	if _, err := s.Chain.WriteAll(ctx, []evidence.Entry{entry}); err != nil {
		return nil, err
	}
	return made, nil
}

// tell returns a statement as it is now with its text and its review, but with all its relations.
func (s *Service) tell(ctx context.Context, of *said, now knowledge.Statement) (*Statement, error) {
	made := Describe(&now, of.class.ID)
	var err error
	if made.Text, err = s.text(ctx, &now); err != nil {
		return nil, err
	}
	if now.Review != nil {
		reason, err := s.Texts.Open(ctx, now.Review.Justification, now.ReasonPlace())
		if err != nil {
			return nil, err
		}
		made.Review = &Review{By: now.Review.By, At: wire.At(now.Review.At), Justification: string(reason)}
	}
	return made, nil
}

// text opens the text of a statement.
func (s *Service) text(ctx context.Context, of *knowledge.Statement) (string, error) {
	text, err := s.Texts.Open(ctx, of.Text, of.TextPlace())
	if err != nil {
		return "", err
	}
	if wire.SHA256(text) != of.Hash {
		return "", s.Problems.New("internal.bad_response", problem.WithCause(errChanged))
	}
	return string(text), nil
}

// Describe returns a statement as people get it, still without its text and its review.
func Describe(of *knowledge.Statement, class string) *Statement {
	made := &Statement{
		ID: of.ID, Area: of.Area, Space: of.Space, Status: of.Status, Origin: of.Origin(), Language: of.Language,
		Owners: of.Owners, Relations: of.Relations, Scope: of.Scope, DataClass: class, Created: wire.At(of.Created),
		Evidence: of.Evidence, ValidFrom: moment(of.ValidFrom), ValidUntil: moment(of.ValidUntil),
	}
	for _, source := range of.Sources {
		made.Sources = append(made.Sources, source.Passage)
	}
	return made
}

// moment returns a time as people get it, or none when there is none.
func moment(at time.Time) wire.Timestamp {
	if at.IsZero() {
		return wire.Timestamp{}
	}
	return wire.At(at)
}
