// Package erasure erases what K17 has decided about, and says before whose data that would take (K09 LLD
// 3.4). K03 is not asked again: K17 is the only caller, and it has checked the right of the person who
// decides.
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
	// HoldItems makes the current change the only one of these objects until it ends, and returns those that
	// are not deleted.
	HoldItems(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error)
	// Deleted returns the deletions of those of the objects that are deleted.
	Deleted(ctx context.Context, objects []wire.ID) ([]knowledge.Deletion, error)
	// Concerned returns the people to whom something belongs that goes with each of these objects. What is
	// deleted, or what nobody knows, is missing.
	Concerned(ctx context.Context, objects []wire.ID) (map[wire.ID][]wire.Pseudonym, error)
}

// Deletions deletes objects.
type Deletions interface {
	Delete(ctx context.Context, objects []wire.ID, cause knowledge.Cause) ([]knowledge.Deletion, error)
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

// Order is what K17 wants to have erased: objects of an area, and the request with the entry about the decision.
type Order struct {
	Area     wire.Area
	Objects  []wire.ID
	Request  wire.ID
	Decision wire.EvidenceRef
}

// Erase erases the objects of an order, all or none, as a part of the current change.
func (s *Service) Erase(ctx context.Context, order Order) (*Result, error) {
	wanted, areas, err := s.within(ctx, order.Area, order.Objects)
	if err != nil {
		return nil, err
	}
	there, err := s.Records.HoldItems(ctx, wanted)
	if err != nil {
		return nil, err
	}
	result := &Result{}
	if result.Erased, err = s.Records.Deleted(ctx, wanted); err != nil {
		return nil, err
	}
	var left []wire.ID
	for _, object := range wanted {
		if _, known := areas[object]; !known {
			result.Unknown = append(result.Unknown, object)
		} else if _, is := there[object]; is {
			left = append(left, object)
		}
	}
	if len(left) > 0 {
		now, err := s.Deletions.Delete(ctx, left, knowledge.Cause{
			Reason: knowledge.Erasure, Request: order.Request, Decision: order.Decision,
		})
		if err != nil {
			return nil, err
		}
		result.Erased = append(result.Erased, now...)
	}
	return result, nil
}

// Concerned returns for each object of an area that is there the people whose data its erasure takes, and
// the objects that are gone or were never there. It changes nothing.
func (s *Service) Concerned(
	ctx context.Context, area wire.Area, objects []wire.ID,
) (persons map[wire.ID][]wire.Pseudonym, gone []wire.ID, err error) {
	wanted, _, err := s.within(ctx, area, objects)
	if err != nil {
		return nil, nil, err
	}
	if persons, err = s.Records.Concerned(ctx, wanted); err != nil {
		return nil, nil, err
	}
	for _, object := range wanted {
		if _, there := persons[object]; !there {
			gone = append(gone, object)
		}
	}
	return persons, gone, nil
}

// within returns the objects, each once, with the areas of those that K09 knows. One of another area
// refuses them all: K17 counts an unknown object as erased, and this one is there.
func (s *Service) within(
	ctx context.Context, area wire.Area, objects []wire.ID,
) (wanted []wire.ID, areas map[wire.ID]wire.Area, err error) {
	wanted = slices.Compact(slices.Sorted(slices.Values(objects)))
	if areas, err = s.Records.Areas(ctx, wanted); err != nil {
		return nil, nil, err
	}
	for _, each := range areas {
		if each != area {
			return nil, nil, s.Problems.New("forbidden.denied",
				problem.WithCause(errors.New("an object belongs to another area")))
		}
	}
	return wanted, areas, nil
}
