// Statements as evidence: which of them a question finds, and what a reader gets to weigh them (4.2, 4.3).

package retrieval

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// together is how many resources K03 decides about in one call.
const together = 1000

// counts reports whether a statement is in force and worth as much as the question wants. One whose
// validity has not begun says nothing yet. One whose validity has ended is found, because a reader sees
// when that was.
func (s *search) counts(statement *knowledge.Statement) bool {
	return !statement.Erased() && statement.Status.InForce() && statement.Status.Reaches(s.question.MinStatus) &&
		!statement.ValidFrom.After(s.now)
}

// stands reports whether a statement from the index counts and has the text that was written.
func (s *search) stands(ctx context.Context, found *hit) bool {
	said := found.said
	if said == nil || !s.counts(&said.Statement) {
		return false
	}
	if wire.SHA256([]byte(found.entry.Passage.Text)) != said.Hash {
		s.forged(ctx, said.ID)
		return false
	}
	return true
}

// relate adds their relations to the statements, as far as they lead to statements that the person may read
// as well. These can be in other knowledge spaces than those that somebody asked about.
func (s *Service) relate(ctx context.Context, reader Reader, among []release) error {
	var others []wire.ID
	for _, each := range among {
		if each.said != nil {
			for _, relation := range each.said.Relations {
				others = append(others, relation.Statement)
			}
		}
	}
	if len(others) == 0 {
		return nil
	}
	var related map[wire.ID]*said
	err := s.Records.Read(ctx, func(ctx context.Context) error {
		reached, err := s.stock(ctx, reader, nil)
		if err != nil {
			return err
		}
		related, err = s.statements(ctx, reached, others)
		return err
	})
	if err != nil {
		return err
	}
	allowed := map[wire.ID]string{}
	for some := range slices.Chunk(slices.Collect(maps.Values(related)), together) {
		decided, err := decide(ctx, s.Rights, some)
		if err != nil {
			return err
		}
		maps.Copy(allowed, decided.rules)
	}
	for index := range among {
		if each := &among[index]; each.said != nil {
			each.relations = visible(each.said.Relations, allowed)
		}
	}
	return nil
}

// visible returns the relations to statements that K03 allows, given the rule for each of them.
func visible(all []knowledge.Relation, allowed map[wire.ID]string) []knowledge.Relation {
	return slices.DeleteFunc(slices.Clone(all), func(relation knowledge.Relation) bool {
		_, seen := allowed[relation.Statement]
		return !seen
	})
}

// quoted returns what the person gets of a statement that is evidence.
func (r release) quoted(place wire.EvidenceRef) Evidence {
	statement, itself := &r.said.Statement, r.said.Itself()
	worth := &Worth{
		ID: statement.ID, Status: statement.Status, Origin: statement.Origin(), Created: wire.At(statement.Created),
		ValidFrom: moment(statement.ValidFrom), ValidUntil: moment(statement.ValidUntil), Relations: r.relations,
	}
	if statement.Review != nil {
		worth.Review = &Reviewer{By: statement.Review.By, At: wire.At(statement.Review.At)}
	}
	return Evidence{
		Passage: itself.Passage, Text: r.entry.Passage.Text,
		Anchor:   Anchor{Object: itself.Object, Revision: itself.Revision, End: r.entry.Passage.End},
		Source:   Origin{Standard: ownStandard, Trust: r.said.trust},
		Modified: worth.Created, Language: statement.Language, Route: fromIndex, DataClass: r.said.class.ID,
		RightsCheck: fromIndex, Statement: worth, Score: r.score, Evidence: place,
	}
}

// quote returns a statement as evidence again, for a citation that somebody follows later. It comes with
// the status that it has now, also when it has ended, so that nobody goes on relying on it. The text is the
// sealed one, because the indexes lose a statement with its end.
func (s *Service) quote(ctx context.Context, came time.Time, reader Reader, id wire.ID) (*Evidence, error) {
	reading, err := s.Statement(ctx, reader, id)
	if err != nil {
		return nil, s.Late(ctx, came, err)
	}
	text, unopened := s.text(ctx, &reading.Statement)
	now, err := s.left(ctx, nil, []wire.ID{id})
	if err != nil {
		return nil, err
	}
	statement, there := now.statements[id]
	switch {
	case !there || statement.Erased():
		return nil, s.unseen(ctx, came)
	case unopened != nil:
		return nil, unopened
	}
	reading.Statement = statement
	out := release{
		hit:       &hit{lead: lead{entry: statement.Entry(text)}, said: reading.said},
		relations: visible(statement.Relations, reading.allowed.rules),
	}
	proven, err := s.prove(ctx, []release{out}, proof{decided: reading.allowed, now: time.Now()})
	if err != nil {
		return nil, err
	}
	return &proven[0], nil
}
