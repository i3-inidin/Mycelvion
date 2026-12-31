// Single passages and originals, for citations that somebody follows later (4.3).

package retrieval

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// errLost is the cause when the metadata know a passage that its index does not have.
var errLost = errors.New("a passage that the metadata know is not in the index, or has another text there")

// Passage returns a passage again, also one of an earlier revision, or a statement. What does not exist and
// what the person may not read look the same.
func (s *Service) Passage(ctx context.Context, reader Reader, id wire.ID) (*Evidence, error) {
	came := time.Now()
	var in knowledge.Partition
	var found hit
	var revision *knowledge.Revision
	err := s.Records.Read(ctx, func(ctx context.Context) error {
		reached, err := s.stock(ctx, reader, nil)
		if err != nil {
			return err
		}
		in = reached.in
		known, err := s.Records.Passages(ctx, in, []wire.ID{id})
		if err != nil {
			return err
		}
		found.known = known[id]
		found.item, revision, err = s.item(ctx, reached, found.known.Passage.Object, found.known.Passage.Revision)
		return err
	})
	if err != nil {
		return nil, err
	}
	if found.known.Passage.ID == "" {
		return s.quote(ctx, came, reader, id)
	}
	out := release{hit: &found}
	allowed, err := s.open(ctx, came, found.item, func(ctx context.Context) (err error) {
		out.described, err = s.read(ctx, in, &found, revision)
		return err
	})
	if err != nil {
		return nil, err
	}
	proven, err := s.prove(ctx, []release{out}, proof{decided: allowed, generation: in.Generation, now: time.Now()})
	if err != nil {
		return nil, err
	}
	return &proven[0], nil
}

// Original returns the content of a revision. What does not exist and what the person may not read look
// the same.
func (s *Service) Original(ctx context.Context, reader Reader, object wire.ID, number int) (*Original, error) {
	came := time.Now()
	var wanted *item
	var revision *knowledge.Revision
	err := s.Records.Read(ctx, func(ctx context.Context) error {
		reached, err := s.stock(ctx, reader, nil)
		if err != nil {
			return err
		}
		wanted, revision, err = s.item(ctx, reached, object, number)
		return err
	})
	if err != nil {
		return nil, err
	}
	made := &Original{}
	allowed, err := s.open(ctx, came, wanted, func(ctx context.Context) (err error) {
		made.Content, err = s.Originals.Content(ctx, revision)
		return err
	})
	if err != nil {
		return nil, err
	}
	made.Hash, made.MediaType = revision.Content, revision.MediaType
	what := knowledge.Input{Object: object, Revision: number}.Ref()
	entry := proof{decided: allowed, now: time.Now()}.entry(what, wanted)
	if _, err = s.Chain.WriteAll(ctx, []evidence.Entry{entry}); err != nil {
		return nil, err
	}
	return made, nil
}

// item returns an object that the reader can reach together with one of its revisions, or nil.
func (s *Service) item(
	ctx context.Context, from *stock, object wire.ID, number int,
) (*item, *knowledge.Revision, error) {
	if object == "" {
		return nil, nil, nil
	}
	items, err := s.items(ctx, from, []wire.ID{object})
	if err != nil || items[object] == nil {
		return nil, nil, err
	}
	revision, err := s.Records.Revision(ctx, object, number)
	if err != nil || revision == nil {
		return nil, nil, err
	}
	return items[object], revision, nil
}

// open takes one item through everything between its look-up and its proof: the decision, the fetching of
// its content, and the last look at the deletions. An item that is nil does not exist.
func (s *Service) open(
	ctx context.Context, came time.Time, wanted *item, fetch func(ctx context.Context) error,
) (*decided, error) {
	if wanted == nil {
		return nil, s.unseen(ctx, came)
	}
	allowed, err := decide(ctx, s.Rights, []*item{wanted})
	switch {
	case err != nil:
		return nil, err
	case !allowed.allows(wanted):
		return nil, s.unseen(ctx, came)
	case !wanted.current(time.Now()) && wanted.source.AsksLive():
		return nil, s.Problems.New("unavailable.not_built", problem.WithDetail("the source must confirm the right"))
	case !wanted.current(time.Now()):
		return nil, s.unseen(ctx, came)
	}
	fetched := fetch(ctx)
	now, err := s.left(ctx, []wire.ID{wanted.ID}, nil)
	if err != nil {
		return nil, err
	}
	if _, there := now.items[wanted.ID]; !there {
		return nil, s.unseen(ctx, came)
	}
	return allowed, fetched
}

// read fetches the text of a passage from the index, and returns the title and link of its revision. The
// index has those of the time when it got the passage; unless they are the current ones of the object,
// only the sealed ones of the revision are sure to be right.
func (s *Service) read(
	ctx context.Context, in knowledge.Partition, wanted *hit, revision *knowledge.Revision,
) (knowledge.Description, error) {
	entry, err := s.Index.Get(ctx, in, wanted.known.Passage.ID)
	if err != nil {
		return knowledge.Description{}, err
	}
	if entry == nil || !s.genuine(ctx, *entry, wanted.known) {
		return knowledge.Description{}, s.Problems.New("internal.bad_response", problem.WithCause(errLost))
	}
	wanted.entry = *entry
	hash, err := entry.Described.Hash()
	if err == nil && hash == wanted.item.Described && revision.Number == wanted.item.Revision {
		return entry.Described, nil
	}
	return s.Originals.Description(ctx, revision)
}

// unseen answers for what does not exist or must not be read, at a time that does not say which.
func (s *Service) unseen(ctx context.Context, came time.Time) error {
	return s.Late(ctx, came, s.Problems.New("invalid.not_found"))
}

// Late holds an error back until the next full half second after a question came, if it says that something
// does not exist. So nobody can tell by the time whether it does.
func (s *Service) Late(ctx context.Context, came time.Time, err error) error {
	if !s.Problems.From(err).HasReason("invalid.not_found") {
		return err
	}
	if stopped := wait(ctx, came); stopped != nil {
		return stopped
	}
	return err
}
