// The way out: the decision of K03, the last look at the deletions, and the evidence for everything that
// leaves (4.1).

package retrieval

import (
	"context"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// read is the action that K03 decides about.
	read = "read"
	// fromIndex is the route of everything here, and also how the right to read it was checked.
	fromIndex = "index"
	// beat is the time between two moments at which an answer without evidence can leave.
	beat = 500 * time.Millisecond
)

// readable is what a person gets only if K03 allows it: an item, or a statement.
type readable interface {
	id() wire.ID
	// document returns it as K03 decides about it.
	document() decision.Resource
	// rightsVersion returns the version of the rights that K03 decided with, or 0 when they have none.
	rightsVersion() int
	// age returns how long ago somebody last confirmed these rights.
	age(now time.Time) time.Duration
}

// decided is what K03 said about some of them.
type decided struct {
	batch decision.Batch
	// rules has the rule for each that the person may read.
	rules map[wire.ID]string
}

// allows reports whether K03 allows the reading.
func (d *decided) allows(wanted readable) bool {
	_, allowed := d.rules[wanted.id()]
	return allowed
}

// decide asks K03 what of all this the person may read, at once and by the same policies (I-04).
func decide[T readable](ctx context.Context, rights Rights, wanted []T) (*decided, error) {
	made := &decided{rules: map[wire.ID]string{}}
	if len(wanted) == 0 {
		return made, nil
	}
	documents := make([]decision.Resource, len(wanted))
	for index, each := range wanted {
		documents[index] = each.document()
	}
	batch, err := rights.DecideAll(ctx, read, documents)
	if err != nil {
		return nil, err
	}
	made.batch = batch
	for index, each := range wanted {
		if !batch.Results[index] {
			continue
		}
		made.rules[each.id()] = ""
		if index < len(batch.Rules) && len(batch.Rules[index]) > 0 {
			made.rules[each.id()] = batch.Rules[index][0]
		}
	}
	return made, nil
}

// left is what the metadata still have at the last look, just before something leaves.
type left struct {
	items      map[wire.ID]knowledge.Object
	statements map[wire.ID]knowledge.Statement
	// watermark is the number of the last deletion.
	watermark int64
}

// left looks once more at objects and statements.
func (s *Service) left(ctx context.Context, objects, statements []wire.ID) (now left, err error) {
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		if now.watermark, err = s.Records.Watermark(ctx); err != nil {
			return err
		}
		if len(objects) > 0 {
			if now.items, err = s.Records.Items(ctx, objects); err != nil {
				return err
			}
		}
		if len(statements) > 0 {
			now.statements, err = s.Records.Statements(ctx, statements)
		}
		return err
	})
	return now, err
}

// last returns which of the passages are still there, with the number of the last deletion. A statement
// leaves with the status that it has now, and not at all when it has ended or lost its worth meanwhile.
func (s *search) last(ctx context.Context, allowed []release) (there []release, watermark int64, err error) {
	var objects, told []wire.ID
	for _, each := range allowed {
		if each.said != nil {
			told = append(told, each.said.ID)
		} else {
			objects = append(objects, each.item.ID)
		}
	}
	now, err := s.left(ctx, objects, told)
	if err != nil {
		return nil, 0, err
	}
	for _, each := range allowed {
		if each.said == nil {
			if _, known := now.items[each.item.ID]; known {
				there = append(there, each)
			}
			continue
		}
		if statement, known := now.statements[each.said.ID]; known && s.counts(&statement) {
			each.said.Statement = statement
			there = append(there, each)
		}
	}
	return there, now.watermark, nil
}

// genuine reports whether text and path of a passage are those that the metadata have the hash of. Only a
// defect or a stranger in the index can make them differ.
func (s *Service) genuine(ctx context.Context, entry knowledge.Entry, known knowledge.KnownPassage) bool {
	hash, err := entry.Passage.Hash()
	if err == nil && hash == known.Hash {
		return true
	}
	s.forged(ctx, known.Passage.ID)
	return false
}

// forged notes in the log that a passage in the index is not the one that K09 has put there.
func (s *Service) forged(ctx context.Context, passage wire.ID) {
	s.Log.ErrorContext(ctx, "the index has another text than the metadata", slog.String("id", string(passage)))
}

// release is a passage on its way out.
type release struct {
	*hit
	// described are the title and link of its revision. A statement has none.
	described knowledge.Description
	// relations are those of a statement that the person may see.
	relations []knowledge.Relation
}

// ref returns the name of the passage in the evidence chain.
func (r release) ref() string {
	if r.said != nil {
		return r.said.Itself().Ref()
	}
	at := r.known.Passage
	return knowledge.Support{Passage: at.ID, Object: at.Object, Revision: at.Revision}.Ref()
}

// proof is what the entries about a release have in common.
type proof struct {
	decided *decided
	// words are those of the question. There are none when somebody follows a citation.
	words      string
	generation int
	now        time.Time
}

// entry has the fields of the evidence type f.retrieval.evidence.
type entry struct {
	Evidence      string    `json:"evidence"`
	Decision      string    `json:"decision"`
	Rule          string    `json:"rule,omitzero"`
	Route         string    `json:"route"`
	Query         wire.Hash `json:"query_hash,omitzero"`
	Batch         wire.ID   `json:"batch"`
	RightsVersion int       `json:"rights_version,omitzero"`
	RightsCheck   string    `json:"rights_check"`
	RightsAge     int64     `json:"rights_age_s"`
	Generation    int       `json:"index_generation,omitzero"`
}

// entry returns the entry about something that the person gets.
func (p proof) entry(what string, of readable) evidence.Entry {
	made := entry{
		Evidence: what, Decision: "allowed", Rule: p.decided.rules[of.id()], Route: fromIndex,
		Batch: p.decided.batch.ID, RightsVersion: of.rightsVersion(), RightsCheck: fromIndex,
		RightsAge: int64(of.age(p.now) / time.Second), Generation: p.generation,
	}
	if p.words != "" {
		made.Query = wire.SHA256([]byte(p.words))
	}
	return evidence.Entry{Type: "f.retrieval.evidence", Fields: made}
}

// prove writes an entry for every passage and returns them as evidence. Without its entry none of them
// leaves (I-03).
func (s *Service) prove(ctx context.Context, released []release, by proof) ([]Evidence, error) {
	if len(released) == 0 {
		return nil, nil
	}
	entries, made := make([]evidence.Entry, len(released)), make([]Evidence, len(released))
	for index, each := range released {
		entries[index] = by.entry(each.ref(), each.whole())
	}
	places, err := s.Chain.WriteAll(ctx, entries)
	if err != nil {
		return nil, err
	}
	for index, each := range released {
		made[index] = each.evidence(places[index])
	}
	return made, nil
}

// evidence returns what the person gets of a passage.
func (r release) evidence(place wire.EvidenceRef) Evidence {
	if r.said != nil {
		return r.quoted(place)
	}
	passage := r.known.Passage
	return Evidence{
		Passage: passage.ID, Text: r.entry.Passage.Text, Title: r.described.Title,
		Anchor: Anchor{
			Object: passage.Object, Revision: passage.Revision, Start: passage.Start, End: passage.End,
			Page: passage.Page, Path: r.entry.Passage.Path,
		},
		Source: Origin{
			ID: r.item.Source, Standard: r.item.source.Standard, Link: r.described.Link,
			Trust: r.item.trust(r.known.MediaType),
		},
		Modified: wire.At(r.known.Modified), Language: passage.Language, Route: fromIndex,
		DataClass: r.item.class.ID, RightsVersion: r.item.rightsVersion(), RightsCheck: fromIndex, Score: r.score,
		Evidence: place,
	}
}

// wait lets time pass until the next full half second after a question came. So nobody can tell by the
// time whether nothing was found or nothing was allowed.
func wait(ctx context.Context, came time.Time) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(beat - time.Since(came)%beat):
		return nil
	}
}
