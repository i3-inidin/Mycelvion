// Statements in the indexes. Each is a passage of its own (K09 LLD 2.2), so there is nothing to derive.

package derivation

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// spoken is a statement with what decides its data class, as the metadata have it at one moment.
type spoken struct {
	knowledge.Statement
	marks   map[wire.ID]knowledge.Mark
	sources map[wire.ID]knowledge.Source
}

// publish puts a statement into both indexes. Its words lead to it even while no model may have it. When it
// ends meanwhile, its removal waits for this work.
func (s *Service) publish(ctx context.Context, job knowledge.Job) error {
	of, err := s.spoken(ctx, job.Object)
	if err != nil || of == nil {
		return err
	}
	in, err := s.Records.Begin(ctx, of.Area)
	if err != nil {
		return err
	}
	text, err := s.Sealed.Open(ctx, of.Text, of.TextPlace())
	if err != nil {
		return err
	}
	entries := []knowledge.Entry{of.Entry(string(text))}
	if err := s.Index.Put(ctx, in, entries); err != nil {
		return err
	}
	if in, err = s.model(ctx, in); err != nil {
		return err
	}
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return err
	}
	class, known := of.ClassOf(classes, of.marks, of.sources)
	if !known {
		return &postponed{pause: nextTurn, reason: s.Problems.New("invalid.label")}
	}
	made, err := s.ask(ctx, in, class.ID, []string{said(entries[0])})
	if err != nil {
		return err
	}
	return s.Vectors.Put(ctx, in, entries, made.Each)
}

// spoken returns the statement of a job, or nil when it has ended.
func (s *Service) spoken(ctx context.Context, id wire.ID) (found *spoken, err error) {
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		all, err := s.Records.Statements(ctx, []wire.ID{id})
		if err != nil || !all[id].Status.InForce() {
			return err
		}
		of := &spoken{Statement: all[id], sources: map[wire.ID]knowledge.Source{}}
		objects := make([]wire.ID, len(of.Sources))
		for index, each := range of.Sources {
			objects[index] = each.Object
		}
		if of.marks, err = s.Records.Marks(ctx, objects); err != nil {
			return err
		}
		sources, err := s.Records.Sources(ctx, of.Area)
		for _, each := range sources {
			of.sources[each.ID] = each
		}
		found = of
		return err
	})
	return found, err
}
