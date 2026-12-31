// Package derivation does the work that a change leaves (K09 LLD 3.1 and 3.4): it makes passages of the
// text of an original and puts them into the full-text index, gives them their vectors, does the same with
// statements, and takes what is deleted or has ended out of every store. The work waits in the database, so
// nothing is lost when the unit ends or something that it needs is away.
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
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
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

	// Order adds work. Take gives out some of a kind that nobody else gets for a time, Finish ends it and
	// PutBack returns it.
	Order(ctx context.Context, work knowledge.Work, object wire.ID, revision int) error
	Take(ctx context.Context, work knowledge.Work, lease time.Duration) (*knowledge.Job, error)
	Finish(ctx context.Context, job knowledge.Job) error
	PutBack(ctx context.Context, job knowledge.Job, setback knowledge.Setback) error
	Pending(ctx context.Context) (map[knowledge.Work]knowledge.Pending, error)
	// Choice returns what is known about the models that K10 lets this unit use.
	Choice(ctx context.Context) (knowledge.Choice, error)

	Source(ctx context.Context, id wire.ID) (*knowledge.Source, error)
	Sources(ctx context.Context, area wire.Area) ([]knowledge.Source, error)
	Item(ctx context.Context, id wire.ID) (*knowledge.Object, error)
	Revision(ctx context.Context, object wire.ID, number int) (*knowledge.Revision, error)

	// Partition returns the indexes that an area uses. Begin gives it some when it has none yet.
	Partition(ctx context.Context, area wire.Area) (knowledge.Partition, error)
	Begin(ctx context.Context, area wire.Area) (knowledge.Partition, error)
	Derivatives(ctx context.Context, object wire.ID) ([]knowledge.Derivative, error)
	SaveText(ctx context.Context, in knowledge.Partition, of knowledge.Input, made *knowledge.Derivative,
		passages []knowledge.Passage) error
	// Replaced returns the passages that searches find, although others took their place; Retire notes
	// that they no longer do.
	Replaced(ctx context.Context, in knowledge.Partition, object wire.ID) ([]wire.ID, error)
	Retire(ctx context.Context, in knowledge.Partition, object wire.ID, passages []wire.ID) error

	// Current returns the passages of an object that are in force, in their order.
	Current(ctx context.Context, in knowledge.Partition, object wire.ID) ([]knowledge.KnownPassage, error)
	// ChooseModel gives indexes the model that they name, unless they have one, and returns them as they
	// are now.
	ChooseModel(ctx context.Context, in knowledge.Partition) (knowledge.Partition, error)
	SaveVectors(ctx context.Context, in knowledge.Partition, object wire.ID, made *knowledge.Derivative) error

	Statements(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Statement, error)
	// Marks returns what decides the data class of objects.
	Marks(ctx context.Context, objects []wire.ID) (map[wire.ID]knowledge.Mark, error)

	Remains(ctx context.Context, object wire.ID) (knowledge.Remains, error)
	Removed(ctx context.Context, object wire.ID) error
}

// Originals keeps the sealed contents.
type Originals interface {
	Content(ctx context.Context, revision *knowledge.Revision) ([]byte, error)
	Description(ctx context.Context, revision *knowledge.Revision) (knowledge.Description, error)
	Remove(ctx context.Context, place string) error
}

// Sealed opens what the metadata have only sealed.
type Sealed interface {
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Texts reads the text of a content.
type Texts interface {
	// Read returns ErrUnreadable when the content is at fault.
	Read(ctx context.Context, content []byte, mediaType string) (*Text, error)
}

// Index finds passages by their words.
type Index interface {
	Put(ctx context.Context, in knowledge.Partition, entries []knowledge.Entry) error
	// Entries returns the entries of passages. Those that the index does not have are missing.
	Entries(
		ctx context.Context, in knowledge.Partition, passages []wire.ID,
	) (map[wire.ID]knowledge.Entry, error)
	Retire(ctx context.Context, in knowledge.Partition, passages []wire.ID) error
	Remove(ctx context.Context, from knowledge.Partition, object wire.ID) error
}

// Vectors finds passages by what they mean.
type Vectors interface {
	Put(ctx context.Context, in knowledge.Partition, entries []knowledge.Entry, vectors [][]float32) error
	// Known returns those of the passages that have a vector made with this title and link.
	Known(
		ctx context.Context, in knowledge.Partition, passages []wire.ID, described wire.Hash,
	) (map[wire.ID]bool, error)
	// Keep deletes every vector of an object but those of these passages.
	Keep(ctx context.Context, in knowledge.Partition, object wire.ID, passages []wire.ID) error
}

// Models makes vectors of texts.
type Models interface {
	// Embed asks the model with this name, or without one any that may have texts of the class.
	Embed(ctx context.Context, model, class string, texts []string) (*knowledge.Vectors, error)
}

// Classes has the current catalogues of K03.
type Classes interface {
	Catalogue() (*catalogue.Catalogue, error)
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
	Sealed    Sealed
	Texts     Texts
	Index     Index
	Vectors   Vectors
	Models    Models
	Classes   Classes
	Chain     Chain
	Gate      Gate
	Problems  *problem.Catalogue
	Log       *slog.Logger
	// Waiting, Refused and GivenUp hold how much work of every kind is left. What was refused waits for a
	// change of the choice of models.
	Waiting, Refused, GivenUp telemetry.Gauge

	refusals refusals
}
