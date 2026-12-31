// The vectors of passages. They are work of its own, so that an item is found by its words while the model
// gateway is away.

package derivation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// together is how many passages the model gets at once.
	together = 64
	// reserve is the time that one more request can take. An item that is longer than one turn goes on
	// where it stopped, after the work that waited meanwhile.
	reserve = 3 * time.Minute
)

// shown is an item with its passages in force, as the metadata have them at one moment.
type shown struct {
	*subject
	source   *knowledge.Source
	in       knowledge.Partition
	passages []knowledge.KnownPassage
	// complete says whether the passages have everything of the original.
	complete bool
}

// embed gives the passages of a revision their vectors. A vector only leads to a passage that is in force
// already, so searches may find it before the proof about all of them is written.
func (s *Service) embed(ctx context.Context, job knowledge.Job) error {
	before, err := s.shown(ctx, job)
	if err != nil || before == nil || (len(before.passages) == 0 && before.in.Model == "") {
		return err
	}
	if len(before.passages) > 0 {
		if before.in, err = s.model(ctx, before.in); err != nil {
			return err
		}
	}
	for part := range slices.Chunk(before.passages, together) {
		if end, _ := ctx.Deadline(); time.Until(end) < reserve {
			return &postponed{reason: s.Problems.New("unavailable.deadline")}
		}
		if current, err := s.fill(ctx, before, part); err != nil || !current {
			return err
		}
	}
	return s.Records.Write(ctx, func(ctx context.Context) error {
		if err := s.Records.Hold(ctx, before.object.Source, before.object.Name); err != nil {
			return err
		}
		return s.settle(ctx, job, before)
	})
}

// settle removes the vectors that lead nowhere and notes what the others were made from, unless something
// has changed meanwhile. The item is held, so nobody gives it other passages at the same time.
func (s *Service) settle(ctx context.Context, job knowledge.Job, before *shown) error {
	current, err := s.Records.Current(ctx, before.in, before.object.ID)
	if err != nil {
		return err
	}
	if err := s.Vectors.Keep(ctx, before.in, before.object.ID, known(current)); err != nil {
		return err
	}
	now, err := s.shown(ctx, job)
	if err != nil || !before.same(now) {
		return err
	}
	var made *knowledge.Derivative
	if len(now.passages) > 0 {
		made = &knowledge.Derivative{
			ID: wire.NewID(), Kind: knowledge.VectorIndex, Partition: before.in, Generator: before.in.Model,
			Inputs: []knowledge.Input{now.input()}, Complete: now.complete,
		}
		if err := s.prove(ctx, made); err != nil {
			return err
		}
	}
	return s.Records.SaveVectors(ctx, before.in, now.object.ID, made)
}

// shown returns the item of a job with its passages, or nil when nobody needs their vectors any more.
func (s *Service) shown(ctx context.Context, job knowledge.Job) (found *shown, err error) {
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		of, err := s.subject(ctx, job)
		if err != nil || of == nil {
			return err
		}
		source, err := s.Records.Source(ctx, of.object.Source)
		if err != nil || source == nil {
			return err
		}
		in, err := s.Records.Partition(ctx, of.object.Area)
		if err != nil {
			return err
		}
		passages, err := s.Records.Current(ctx, in, job.Object)
		if err != nil {
			return err
		}
		made, err := s.Records.Derivatives(ctx, job.Object)
		if err != nil {
			return err
		}
		found = &shown{subject: of, source: source, in: in, passages: passages}
		found.complete = slices.ContainsFunc(made, func(each knowledge.Derivative) bool {
			return each.Kind == knowledge.FulltextIndex && each.Partition.Generation == in.Generation &&
				slices.Contains(each.Inputs, of.input()) && each.Complete
		})
		return nil
	})
	return found, err
}

// same reports whether the item still has these passages, and people see the same of it.
func (s *shown) same(now *shown) bool {
	return now != nil && s.object.Described == now.object.Described &&
		slices.Equal(known(s.passages), known(now.passages))
}

// fill gives those of some passages a vector that have none. It returns false when the full-text index has
// another title for them than the metadata: then a derivation is still to come, which orders the vectors
// anew.
func (s *Service) fill(ctx context.Context, of *shown, passages []knowledge.KnownPassage) (bool, error) {
	there, err := s.Vectors.Known(ctx, of.in, known(passages), of.object.Described)
	if err != nil {
		return false, err
	}
	missing := slices.DeleteFunc(slices.Clone(passages), func(each knowledge.KnownPassage) bool {
		return there[each.Passage.ID]
	})
	if len(missing) == 0 {
		return true, nil
	}
	found, err := s.Index.Entries(ctx, of.in, known(missing))
	if err != nil {
		return false, err
	}
	entries, texts := make([]knowledge.Entry, len(missing)), make([]string, len(missing))
	for index, each := range missing {
		entry := found[each.Passage.ID]
		if hash, err := entry.Passage.Hash(); err != nil || hash != each.Hash {
			err = errors.Join(err, errors.New("the full-text index has not the text of a passage"))
			return false, s.Problems.New("internal.bad_response", problem.WithCause(err))
		}
		if described, err := entry.Described.Hash(); err != nil || described != of.object.Described {
			return false, err
		}
		entries[index], texts[index] = entry, said(entry)
	}
	class, err := s.classOf(of)
	if err != nil {
		return false, err
	}
	made, err := s.ask(ctx, of.in, class, texts)
	if err != nil {
		return false, err
	}
	return true, s.Vectors.Put(ctx, of.in, entries, made.Each)
}

// said returns what the model reads of a passage: also the title of its item and its place in it, because
// a passage alone seldom says what it is about.
func said(entry knowledge.Entry) string {
	parts := []string{entry.Described.Title, entry.Passage.Path, entry.Passage.Text}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), "\n")
}

// known returns the IDs of passages.
func known(passages []knowledge.KnownPassage) []wire.ID {
	found := make([]wire.ID, len(passages))
	for index, each := range passages {
		found[index] = each.Passage.ID
	}
	return found
}
