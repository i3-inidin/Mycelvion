// Package erasure erases what K17 has decided about (K09 LLD 3.4). K03 is not asked again: K17 is the only
// caller, and it has checked the right of the person who decided.
package erasure

import (
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Records is what the metadata know about objects.
type Records interface {
	// Areas returns the area of each of these objects, also of one that is deleted. What nobody knows is
	// missing.
	Areas(ctx context.Context, objects []wire.ID) (map[wire.ID]wire.Area, error)
	// Items returns those of the objects that are not deleted.
	Items(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error)
	// Hold makes the current change the only one of an item until it ends.
	Hold(ctx context.Context, source wire.ID, name string) error
	// Deleted returns the deletions of those of the objects that are deleted.
	Deleted(ctx context.Context, objects []wire.ID) ([]knowledge.Deletion, error)
}

// Deletions deletes objects.
type Deletions interface {
	Delete(
		ctx context.Context, objects []wire.ID, reason knowledge.Reason, request wire.ID,
	) ([]knowledge.Deletion, error)
}

// Service erases objects.
type Service struct {
	Records   Records
	Deletions Deletions
	Problems  *problem.Catalogue
}

// Result is what became of the objects.
type Result struct {
	// Erased has the deletion of every object that K09 knows, also of one that was deleted before.
	Erased []knowledge.Deletion
	// Unknown are the objects that K09 does not hold and never deleted.
	Unknown []wire.ID
}

// Erase erases objects of an area, all or none, as a part of the current change. Request is the one that
// K17 decided about.
func (s *Service) Erase(
	ctx context.Context, area wire.Area, objects []wire.ID, request wire.ID,
) (*Result, error) {
	wanted := slices.Compact(slices.Sorted(slices.Values(objects)))
	areas, err := s.Records.Areas(ctx, wanted)
	if err != nil {
		return nil, err
	}
	for _, each := range areas {
		if each != area {
			return nil, s.Problems.New("forbidden.denied",
				problem.WithCause(errors.New("an object belongs to another area")))
		}
	}
	if err := s.hold(ctx, wanted); err != nil {
		return nil, err
	}
	result := &Result{}
	if result.Erased, err = s.Records.Deleted(ctx, wanted); err != nil {
		return nil, err
	}
	var left []wire.ID
	for _, object := range wanted {
		gone := slices.ContainsFunc(result.Erased, func(deletion knowledge.Deletion) bool {
			return deletion.Object == object
		})
		if _, known := areas[object]; known && !gone {
			left = append(left, object)
		} else if !gone {
			result.Unknown = append(result.Unknown, object)
		}
	}
	if len(left) > 0 {
		now, err := s.Deletions.Delete(ctx, left, knowledge.Erasure, request)
		if err != nil {
			return nil, err
		}
		result.Erased = append(result.Erased, now...)
	}
	return result, nil
}

// hold makes the current change the only one of these objects. Everybody takes several of them in the same
// order, so nobody waits for somebody who waits in turn.
func (s *Service) hold(ctx context.Context, objects []wire.ID) error {
	items, err := s.Records.Items(ctx, objects)
	if err != nil {
		return err
	}
	for _, object := range objects {
		item, there := items[object]
		if !there {
			continue
		}
		if err := s.Records.Hold(ctx, item.Source, item.Name); err != nil {
			return err
		}
	}
	return nil
}
