// The way out: the decision of K03, the last look at the deletions, and the evidence for everything that
// leaves (4.1).

package retrieval

import (
	"context"
	"fmt"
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

// left returns which of the items are still not deleted, and the number of the last deletion.
func (s *Service) left(ctx context.Context, items []*item) (there map[wire.ID]bool, last int64, err error) {
	ids := make([]wire.ID, len(items))
	for index, each := range items {
		ids[index] = each.ID
	}
	there = map[wire.ID]bool{}
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		if last, err = s.Records.Watermark(ctx); err != nil || len(ids) == 0 {
			return err
		}
		objects, err := s.Records.Items(ctx, ids)
		for id := range objects {
			there[id] = true
		}
		return err
	})
	return there, last, err
}

// genuine reports whether text and path of a passage are those that the metadata have the hash of. Only a
// defect or a stranger in the index can make them differ.
func (s *Service) genuine(ctx context.Context, entry knowledge.Entry, known knowledge.KnownPassage) bool {
	hash, err := entry.Passage.Hash()
	if err == nil && hash == known.Hash {
		return true
	}
	s.Log.ErrorContext(ctx, "the index has another text than the metadata", slog.String("id", string(known.Passage.ID)))
	return false
}

// release is a passage on its way out, with the title and link of its revision.
type release struct {
	*hit
	described knowledge.Description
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
		passage := each.known.Passage
		entries[index] = by.entry(fmt.Sprintf("%s/%s@%d", passage.Object, passage.ID, passage.Revision), each.item)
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
