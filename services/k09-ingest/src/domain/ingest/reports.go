// What else a connector reports: items that the source has deleted, and how far the synchronisation is.

package ingest

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Delete deletes an item that is gone in its source. When it is deleted already, the answer is that
// deletion.
func (s *Service) Delete(
	ctx context.Context, connector string, source wire.ID, name string,
) (deletion *knowledge.Deletion, err error) {
	err = s.Records.Write(ctx, func(ctx context.Context) error {
		if _, err := s.source(ctx, connector, source); err != nil {
			return err
		}
		if err := s.Records.Hold(ctx, source, name); err != nil {
			return err
		}
		object, err := s.Records.Object(ctx, source, name)
		if err != nil {
			return err
		}
		if object != nil {
			cause := knowledge.Cause{Reason: knowledge.DeletedInSource}
			deleted, err := s.Deletions.Delete(ctx, []wire.ID{object.ID}, cause)
			if err == nil {
				deletion = &deleted[0]
			}
			return err
		}
		if deletion, err = s.Records.DeletionOf(ctx, source, name); err == nil && deletion == nil {
			err = s.Problems.New("invalid.not_found")
		}
		return err
	})
	return deletion, err
}

// Progress returns what the connector of a source reported last.
func (s *Service) Progress(ctx context.Context, connector string, source wire.ID) (sync knowledge.Sync, err error) {
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		if _, err := s.source(ctx, connector, source); err != nil {
			return err
		}
		sync, err = s.Records.Sync(ctx, source)
		return err
	})
	return sync, err
}

// Report keeps how far the synchronisation of a source is, and tells the other components when the state
// of the source changes with it.
func (s *Service) Report(ctx context.Context, connector string, id wire.ID, report knowledge.Sync) error {
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return err
	}
	return s.Records.Write(ctx, func(ctx context.Context) error {
		source, err := s.source(ctx, connector, id)
		if err != nil {
			return err
		}
		before, err := s.Records.Sync(ctx, id)
		if err != nil {
			return err
		}
		now := time.Now()
		report.Reported = now
		// As with the rights of an item, a clock that is ahead must not make rights last longer.
		if report.CompleteUntil.After(now) {
			report.CompleteUntil = wire.At(now)
		}
		if err := s.Records.SaveSync(ctx, id, report); err != nil {
			return err
		}
		class, _ := source.DefaultClass(classes)
		limit := source.MaxAge(class)
		state := source.StateAt(now, report, limit)
		if state == source.StateAt(now, before, limit) {
			return nil
		}
		return s.Journal.Announce(ctx, "k09.source.state", map[string]any{"source": id, "state": state})
	})
}
