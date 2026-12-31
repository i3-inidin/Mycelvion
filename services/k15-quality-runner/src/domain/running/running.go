// Package running carries out quality runs (K15 LLD 4.2): it knows when a test set is due, and it asks its
// questions one after the other. Only one run takes place at a time.
package running

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// Reason says why a run takes place (k15.quality.v1, QualityRun).
type Reason string

// The reasons.
const (
	Nightly Reason = "nightly"
	Update  Reason = "update"
	Manual  Reason = "manual"
)

// State is how far a run is.
type State string

// The states.
const (
	Running   State = "running"
	Completed State = "completed"
	Failed    State = "failed"
)

// Run is one run of a test set.
type Run struct {
	ID wire.ID
	// TestSet and Version are those of the test set, and Area is where its people ask.
	TestSet, Version string
	Area             wire.Area
	// Platform is the version of the platform that answers.
	Platform string
	Reason   Reason
	State    State
	// Questions is the number of questions the run asks.
	Questions int
	// Started and Ended are when it began and ended. Ended is the zero time as long as it goes on.
	Started, Ended time.Time
	// Error is the code of the error with which a run has failed, that of the first cause.
	Error string
	// Results are those of a completed run.
	Results []judging.Result
}

var (
	// ErrRunning says that another run is taking place.
	ErrRunning = errors.New("another quality run is taking place")
	// ErrEnded says that a run does not take place any more: it was silent for so long that it counts as
	// interrupted.
	ErrEnded = errors.New("the quality run has ended already")
	// ErrUnknown says that an area has no such test set or run.
	ErrUnknown = errors.New("the area has no such test set or run")
)

// Page says which runs somebody wants to see.
type Page struct {
	Area wire.Area
	// TestSet is empty for those of all test sets.
	TestSet string
	// Before is the last run of the page before, or empty for the first page.
	Before wire.ID
	Limit  int
}

// Assistant answers the test people.
type Assistant interface {
	// Ask asks a question in the run of the context. An error says that the question could not be asked,
	// and nothing about the assistant.
	Ask(ctx context.Context, question testsets.Question) (judging.Answer, error)
}

// Chain is the evidence chain.
type Chain interface {
	// Missing returns the entries that cannot be proven.
	Missing(ctx context.Context, entries []wire.EvidenceRef) ([]wire.EvidenceRef, error)
}

// Records keeps the runs. What changes a run returns ErrEnded when it has ended already.
type Records interface {
	// Tidy ends a run that nobody carries out any more, and deletes those that are too old.
	Tidy(ctx context.Context) error
	// Last returns the run of a test set that began last, or nil.
	Last(ctx context.Context, testSet string) (*Run, error)
	// Begin keeps a run that begins. It returns ErrRunning while another one takes place.
	Begin(ctx context.Context, run Run) error
	// Alive notes that somebody carries out a run.
	Alive(ctx context.Context, run wire.ID) error
	// Fail keeps why a run has ended without a result.
	Fail(ctx context.Context, run Run) error
	// Verdicts returns those of the last completed run of a test set.
	Verdicts(ctx context.Context, testSet string) ([]judging.Verdict, error)
	// Complete keeps what came of a run and tells the others what has got worse.
	Complete(ctx context.Context, run Run, verdicts []judging.Verdict, worse []judging.Regression) error
}
