// Package derivation does the work that a change leaves (K09 LLD 3.1 and 3.4): it makes passages of the
// text of an original and puts them into the index, and it takes a deleted object out of every store. The
// work waits in the database, so nothing is lost when the unit ends or something that it needs is away.
package derivation

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrUnreadable says that the fault lies in the original: it is broken, protected or too large, and would
// be so at the next attempt as well.
var ErrUnreadable = errors.New("the original cannot be read")

// Records keeps the metadata and the work that waits. A search that finds nothing returns nil.
type Records interface {
	// Read runs work on one unchanging state, Write as one change.
	Read(ctx context.Context, work func(ctx context.Context) error) error
	Write(ctx context.Context, work func(ctx context.Context) error) error
	// Hold makes the current change the only one of an item until it ends.
	Hold(ctx context.Context, source wire.ID, name string) error

	// Take gives out work that nobody else gets for a time, Finish ends it and PutBack returns it.
	Take(ctx context.Context, lease time.Duration) (*knowledge.Job, error)
	Finish(ctx context.Context, job knowledge.Job) error
	PutBack(ctx context.Context, job knowledge.Job, setback knowledge.Setback) error
	Pending(ctx context.Context) (map[knowledge.Work]knowledge.Pending, error)

	Item(ctx context.Context, id wire.ID) (*knowledge.Object, error)
	Revision(ctx context.Context, object wire.ID, number int) (*knowledge.Revision, error)

	// Begin returns the indexes that an area uses.
	Begin(ctx context.Context, area wire.Area) (knowledge.Partition, error)
	SaveText(ctx context.Context, in knowledge.Partition, of knowledge.Input, made *knowledge.Derivative,
		passages []knowledge.Passage) error
	// Replaced returns the passages that searches find, although others took their place; Retire notes
	// that they no longer do.
	Replaced(ctx context.Context, in knowledge.Partition, object wire.ID) ([]wire.ID, error)
	Retire(ctx context.Context, in knowledge.Partition, object wire.ID, passages []wire.ID) error

	Remains(ctx context.Context, object wire.ID) (knowledge.Remains, error)
	Removed(ctx context.Context, object wire.ID) error
}

// Originals keeps the sealed contents.
type Originals interface {
	Content(ctx context.Context, revision *knowledge.Revision) ([]byte, error)
	Description(ctx context.Context, revision *knowledge.Revision) (knowledge.Description, error)
	Remove(ctx context.Context, place string) error
}

// Texts reads the text of a content.
type Texts interface {
	// Read returns ErrUnreadable when the content is at fault.
	Read(ctx context.Context, content []byte, mediaType string) (*Text, error)
}

// Index finds passages by their words.
type Index interface {
	Put(ctx context.Context, in knowledge.Partition, entries []knowledge.Entry) error
	Retire(ctx context.Context, in knowledge.Partition, passages []wire.ID) error
	Remove(ctx context.Context, from knowledge.Partition, object wire.ID) error
}

// Chain is the evidence chain.
type Chain interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Gate says whether a halt covers a call.
type Gate interface {
	Check(call callctx.Call) *problem.Problem
}

// Service does the work.
type Service struct {
	Records   Records
	Originals Originals
	Texts     Texts
	Index     Index
	Chain     Chain
	Gate      Gate
	Problems  *problem.Catalogue
	Log       *slog.Logger
	// Waiting and GivenUp hold how much work of every kind is left.
	Waiting, GivenUp telemetry.Gauge
}
