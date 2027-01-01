// Package comparison compares the indexes with the metadata (K09 LLD 3.4). What an index holds of an object or a
// statement that is not there any more, nobody finds or gets; but as long as it is there, a deletion is not
// complete. The comparison orders its removal, which the workers of the derivation carry out.
package comparison

import (
	"context"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// purpose is that of every call: nothing stays that was deleted (I-09).
	purpose = "system.deletions"
	// limit bounds the time for one generation. Nobody else gets it before the lease is over.
	limit = 5 * time.Hour
	lease = 6 * time.Hour
	// every lies between two comparisons of a generation, retry before the next attempt at one that failed.
	every = 24 * time.Hour
	retry = 10 * time.Minute
	// idle is the pause when no generation is due.
	idle = 5 * time.Second
	// returning bounds the time to say when the next comparison is due, also when the unit ends.
	returning = 5 * time.Second
	// share is how much is read of an index at once.
	share = 1000
)

// Records keeps the metadata.
type Records interface {
	// TakeComparison gives out a generation that is due and that nobody else gets for a time, or nil.
	// EndComparison says when it is due again.
	TakeComparison(ctx context.Context, lease time.Duration) (*knowledge.Partition, error)
	EndComparison(ctx context.Context, of knowledge.Partition, pause time.Duration) error
	// RemoveStrays orders the removal of what belongs to nothing that is there, and returns how much it was.
	RemoveStrays(ctx context.Context, ids []wire.ID) (int, error)
}

// Index is one of the two indexes.
type Index interface {
	// Objects returns some of the objects and statements that the index holds something of, from a place on, and
	// the place of the next ones, which is empty at the end.
	Objects(
		ctx context.Context, in knowledge.Partition, from wire.ID, limit int,
	) (found []wire.ID, next wire.ID, err error)
}

// Gate says whether a halt covers a call.
type Gate interface {
	Check(call callctx.Call) *problem.Problem
}

// Service compares.
type Service struct {
	Records  Records
	Words    Index
	Vectors  Index
	Gate     Gate
	Problems *problem.Catalogue
	Log      *slog.Logger
	// Strays counts the objects and statements whose removal a comparison had to order.
	Strays func(count int)
}

// Run compares one generation after the other when it is due, until the context ends.
func (s *Service) Run(ctx context.Context) error {
	for {
		if s.next(ctx) {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(idle):
		}
	}
}

// next compares a generation that is due, and reports whether it did so to the end.
func (s *Service) next(ctx context.Context) bool {
	call := callctx.NewCall(purpose)
	call.Deadline = time.Now().Add(limit)
	if s.Gate.Check(call) != nil {
		return false
	}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	of, err := s.Records.TakeComparison(ctx, lease)
	if err != nil || of == nil {
		s.failed(ctx, "no generation can be compared", err)
		return false
	}
	strays, err := s.compare(ctx, call, *of)
	pause := every
	if err != nil {
		pause = retry
		s.failed(ctx, "the comparison of the indexes did not end", err)
	}
	s.tell(ctx, *of, strays)
	bounded, end := context.WithTimeout(context.WithoutCancel(ctx), returning)
	defer end()
	if last := s.Records.EndComparison(bounded, *of, pause); last != nil {
		s.failed(ctx, "the next comparison waits for the end of the lease", last)
		return false
	}
	return err == nil
}

// tell says how much of an index belonged to nothing.
func (s *Service) tell(ctx context.Context, of knowledge.Partition, strays int) {
	if strays == 0 {
		return
	}
	s.Strays(strays)
	s.Log.WarnContext(ctx, "texts of an index belong to nothing and are removed",
		"area", string(of.Area), "generation", of.Generation, "count", strays)
}

// compare orders the removal of everything in both indexes of a generation that belongs to nothing, and returns how
// much it was. A generation without a model has no vectors.
func (s *Service) compare(ctx context.Context, call callctx.Call, of knowledge.Partition) (strays int, err error) {
	indexes := []Index{s.Words}
	if of.Model != "" {
		indexes = append(indexes, s.Vectors)
	}
	for _, index := range indexes {
		more, err := s.through(ctx, call, of, index)
		strays += more
		if err != nil {
			return strays, err
		}
	}
	return strays, nil
}

// through goes through one index. A halt ends it at the next step.
func (s *Service) through(
	ctx context.Context, call callctx.Call, of knowledge.Partition, index Index,
) (strays int, err error) {
	from := wire.ID("")
	for {
		if halted := s.Gate.Check(call); halted != nil {
			return strays, halted
		}
		found, next, err := index.Objects(ctx, of, from, share)
		if err != nil {
			return strays, err
		}
		more, err := s.Records.RemoveStrays(ctx, found)
		if err != nil {
			return strays, err
		}
		strays += more
		if next == "" {
			return strays, nil
		}
		from = next
	}
}

// failed notes an error in the log, unless the unit ends.
func (s *Service) failed(ctx context.Context, what string, reason error) {
	if reason != nil && ctx.Err() == nil {
		s.Log.WarnContext(ctx, what, "code", s.Problems.From(reason).Code, "error", reason)
	}
}
