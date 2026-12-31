// The work itself: making passages of an original, and removing what is left of a deleted object.

package derivation

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// subject is the item that a derivation is about.
type subject struct {
	object   *knowledge.Object
	revision *knowledge.Revision
}

// entry has the fields of the evidence type w.derivative.
type entry struct {
	Original   string                   `json:"original"`
	Inputs     []string                 `json:"inputs"`
	Derivative wire.ID                  `json:"derivative"`
	Kind       knowledge.DerivativeKind `json:"kind"`
	Generator  string                   `json:"generator"`
}

// derive makes passages of a revision and puts them into the index. Searches find the passages before
// them until the new ones are proven and in force; what the metadata do not know, nobody releases.
func (s *Service) derive(ctx context.Context, job knowledge.Job) error {
	before, err := s.subject(ctx, job)
	if err != nil || before == nil {
		return err
	}
	in, err := s.Records.Begin(ctx, before.object.Area)
	if err != nil {
		return err
	}
	text, passages, err := s.passages(ctx, before)
	if err != nil {
		return err
	}
	if len(passages) > 0 {
		if err := s.put(ctx, in, before, passages); err != nil {
			return err
		}
	}
	var now *subject
	err = s.Records.Write(ctx, func(ctx context.Context) error {
		if err := s.Records.Hold(ctx, before.object.Source, before.object.Name); err != nil {
			return err
		}
		if now, err = s.subject(ctx, job); err != nil || !before.same(now) {
			return err
		}
		return s.save(ctx, in, before.input(), text, passages)
	})
	if err != nil {
		return err
	}
	if now == nil && len(passages) > 0 {
		return s.Index.Retire(ctx, in, ids(passages))
	}
	return s.hide(ctx, in, before.object.ID)
}

// remove takes a deleted object, or a statement that has ended, out of the indexes, and the object out of
// the store for originals. A generation without a model has no vectors.
func (s *Service) remove(ctx context.Context, object wire.ID) error {
	left, err := s.Records.Remains(ctx, object)
	if err != nil {
		return err
	}
	for _, partition := range left.Partitions {
		if err := s.Index.Remove(ctx, partition, object); err != nil {
			return err
		}
		if partition.Model == "" {
			continue
		}
		if err := s.Vectors.Keep(ctx, partition, object, nil); err != nil {
			return err
		}
	}
	for _, place := range left.Places {
		if err := s.Originals.Remove(ctx, place); err != nil {
			return err
		}
	}
	return s.Records.Removed(ctx, object)
}

// subject returns what a derivation is about, or nil when nobody needs its result any more: the object
// is deleted, or it has another revision with a derivation of its own.
func (s *Service) subject(ctx context.Context, job knowledge.Job) (found *subject, err error) {
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		object, err := s.Records.Item(ctx, job.Object)
		if err != nil || object == nil || object.Revision != job.Revision {
			return err
		}
		revision, err := s.Records.Revision(ctx, object.ID, object.Revision)
		if err == nil && revision != nil {
			found = &subject{object, revision}
		}
		return err
	})
	return found, err
}

// input returns the revision as the input of a derivative.
func (s *subject) input() knowledge.Input {
	return knowledge.Input{Object: s.object.ID, Revision: s.revision.Number}
}

// same reports whether nothing has changed that the index holds. Otherwise the change has ordered the
// derivation again.
func (s *subject) same(now *subject) bool {
	return now != nil && s.object.Described == now.object.Described &&
		s.revision.MediaType == now.revision.MediaType && s.revision.Language == now.revision.Language
}

// passages reads the text of a revision and divides it. An item without text has none.
func (s *Service) passages(ctx context.Context, of *subject) (*Text, []knowledge.Passage, error) {
	if !knowledge.HasText(of.revision.MediaType) {
		return nil, nil, nil
	}
	content, err := s.Originals.Content(ctx, of.revision)
	if err != nil {
		return nil, nil, err
	}
	text, err := s.Texts.Read(ctx, content, of.revision.MediaType)
	if err != nil {
		return nil, nil, err
	}
	passages, err := text.Cut(of.input(), of.revision.Language)
	return text, passages, err
}

// put puts passages into the index, with what people see of their item.
func (s *Service) put(
	ctx context.Context, in knowledge.Partition, of *subject, passages []knowledge.Passage,
) error {
	described, err := s.Originals.Description(ctx, of.revision)
	if err != nil {
		return err
	}
	entries := make([]knowledge.Entry, len(passages))
	for index, passage := range passages {
		entries[index] = knowledge.Entry{Passage: passage, Described: described, Source: of.object.Source}
	}
	return s.Index.Put(ctx, in, entries)
}

// save makes passages the current ones of an object, as a part of the current change and with their proof
// before it (I-03). Their vectors are work of its own; when there are no passages, it removes the old ones.
func (s *Service) save(
	ctx context.Context, in knowledge.Partition, of knowledge.Input, text *Text, passages []knowledge.Passage,
) error {
	var made *knowledge.Derivative
	if len(passages) > 0 {
		made = &knowledge.Derivative{
			ID: wire.NewID(), Kind: knowledge.FulltextIndex, Partition: in, Generator: text.Generator,
			Inputs: []knowledge.Input{of}, Complete: text.Complete,
		}
		if err := s.prove(ctx, made); err != nil {
			return err
		}
	}
	if err := s.Records.SaveText(ctx, in, of, made, passages); err != nil {
		return err
	}
	return s.Records.Order(ctx, knowledge.Embed, of.Object, of.Revision)
}

// prove writes the entry about a derivative of one revision, and notes its place.
func (s *Service) prove(ctx context.Context, made *knowledge.Derivative) (err error) {
	of := made.Inputs[0].Ref()
	made.Evidence, err = s.Chain.Write(ctx, evidence.Entry{
		Type: "w.derivative", Fields: entry{of, []string{of}, made.ID, made.Kind, made.Generator},
	})
	return err
}

// hide takes the passages out of the searches that others have replaced. Whoever cites one still gets it.
func (s *Service) hide(ctx context.Context, in knowledge.Partition, object wire.ID) error {
	replaced, err := s.Records.Replaced(ctx, in, object)
	if err != nil || len(replaced) == 0 {
		return err
	}
	if err := s.Index.Retire(ctx, in, replaced); err != nil {
		return err
	}
	return s.Records.Retire(ctx, in, object, replaced)
}

// ids returns the IDs of passages.
func ids(passages []knowledge.Passage) []wire.ID {
	found := make([]wire.ID, len(passages))
	for index, passage := range passages {
		found[index] = passage.ID
	}
	return found
}
