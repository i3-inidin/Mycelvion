// Items: which ones K09 takes, and what has to be ready before the metadata change (LLD 3.1).

package ingest

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// errBacklog says why K09 takes no new content.
var errBacklog = errors.New("too much waits for its derivation")

// Item is an item as its connector delivers it, in the form of the contract (ItemMetadata).
type Item struct {
	Source    wire.ID `json:"source"`
	Name      string  `json:"external_id"`
	Container string  `json:"container"`
	MediaType string  `json:"media_type"`
	knowledge.Description
	Modified      wire.Timestamp `json:"modified"`
	SourceVersion string         `json:"source_version"`
	// Content is the hash of the content, if the connector knows it.
	Content  wire.Hash `json:"content_hash"`
	Label    string    `json:"sensitivity_label"`
	Language string    `json:"language"`
	// ExternalAuthor is nil when the connector cannot tell.
	ExternalAuthor *bool  `json:"external_author"`
	Rights         Rights `json:"rights"`
}

// Taken says what K09 has of an item after its delivery, in the form of the contract (IngestResult).
type Taken struct {
	Object    wire.ID `json:"object"`
	Revision  int     `json:"revision"`
	Rights    int     `json:"rights_version"`
	DataClass string  `json:"data_class"`
	// Indexed is false when K09 cannot read text of this format.
	Indexed  bool             `json:"indexed"`
	Unknown  int              `json:"unknown_persons"`
	Evidence wire.EvidenceRef `json:"evidence"`
	// New says that the content is a new revision.
	New bool `json:"-"`
}

// Take takes in an item. What takes time comes first; within then carries out the change as one
// transaction, together with whatever remembers the request, or does not when it was carried out before.
func (s *Service) Take(
	ctx context.Context, connector string, item Item, content []byte,
	within func(ctx context.Context, change func(ctx context.Context) (*Taken, error)) error,
) error {
	return s.repeat(func() error {
		next, err := s.prepare(ctx, connector, item, content)
		if err != nil {
			return err
		}
		carriedOut := false
		err = within(ctx, func(ctx context.Context) (*Taken, error) {
			taken, err := s.apply(ctx, connector, next)
			carriedOut = err == nil
			return taken, err
		})
		// When only the end of the transaction failed, nobody knows whether the original is needed.
		if next.isNew && !carriedOut {
			s.discard(ctx, next)
		}
		return err
	})
}

// prepare checks an item, finds its readers, and seals and stores what is new.
func (s *Service) prepare(ctx context.Context, connector string, item Item, content []byte) (*delivery, error) {
	next, hash := &delivery{}, wire.SHA256(content)
	err := s.Records.Read(ctx, func(ctx context.Context) (err error) {
		if next.before, err = s.state(ctx, connector, item.Source, item.Name); err != nil {
			return err
		}
		next.isNew = next.before.revision == nil || next.before.revision.Content != hash
		return s.admit(ctx, item, hash, next)
	})
	if err != nil {
		return nil, err
	}
	class, err := s.classOf(next.before.source, item.Label)
	if err != nil {
		return nil, err
	}
	if next.readers, err = s.readers(ctx, next.before.source, item.Rights); err != nil {
		return nil, err
	}
	next.object, next.revision = next.before.next(item, class, next.isNew)
	next.revision.Content, next.revision.Size = hash, len(content)
	if next.object.Described, err = item.Hash(); err != nil {
		return nil, err
	}
	switch old := next.before.object; {
	case next.isNew:
		err = s.Originals.Keep(ctx, next.object.Area, &next.revision, content, item.Description)
	case old.Described != next.object.Described:
		err = s.Originals.Describe(ctx, &next.revision, item.Description)
	}
	return next, err
}

// admit refuses an item that K09 does not take at the moment, or not at all.
func (s *Service) admit(ctx context.Context, item Item, content wire.Hash, next *delivery) error {
	source := next.before.source
	if source.Stopped || source.Mode == knowledge.LiveOnly {
		return s.Problems.New("conflict.source_state")
	}
	if item.Content != "" && item.Content != content {
		return s.invalid("content_hash: the content has another one")
	}
	if !next.isNew {
		return nil
	}
	erased, err := s.Records.Erased(ctx, source.ID, item.Name, content)
	if err != nil {
		return err
	}
	if erased {
		return s.Problems.New("conflict.erased")
	}
	waiting, err := s.Records.Backlog(ctx, s.Backlog)
	if err == nil && waiting >= s.Backlog {
		err = s.Problems.New("unavailable.overloaded", problem.WithCause(errBacklog))
	}
	return err
}

// classOf returns the data class of an item. A label nobody can translate is refused instead of guessed.
func (s *Service) classOf(source *knowledge.Source, label string) (string, error) {
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return "", err
	}
	class, known := source.ClassOf(label, classes)
	switch {
	case !known && label == "":
		return "", s.Problems.New("invalid.source",
			problem.WithDetail("data_class_default: the catalogue has no data class "+source.DataClassDefault))
	case !known:
		return "", s.Problems.New("invalid.label")
	case class.LiveCheck == catalogue.LiveOnly:
		return "", s.Problems.New("invalid.data_class")
	}
	return class.ID, nil
}
