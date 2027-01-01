// What the runs need of others: K04, K06, K10, the database, and the proof of a verdict.

package runs

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// What K06 can say besides an error.
var (
	// ErrFull says that there is no free place for a test at the moment.
	ErrFull = errors.New("k06 has no free place")
	// ErrLost says that K06 does not know a test, or not any more.
	ErrLost = errors.New("k06 does not know the test")
)

// ErrNoOpinion says that the answer of a judge is none that somebody can use.
var ErrNoOpinion = errors.New("the answer of the judge cannot be used")

// Judges are the models that can judge, asked by K08 on its own account.
type Judges interface {
	// Judge asks a model about a rubric. An error means that there is no opinion; it can have costs even so.
	Judge(ctx context.Context, model string, about grading.Question) (grading.Opinion, error)
}

// Runtime is K06, asked by K08 on its own account.
type Runtime interface {
	// Start begins a test and returns its number at K06. The same key is the same test.
	Start(ctx context.Context, key wire.ID, order Order) (wire.ID, error)
	// Look returns how a test has ended, or nil as long as it runs.
	Look(ctx context.Context, session wire.ID) (*grading.Ended, error)
	Stop(ctx context.Context, session wire.ID) error
}

// Registry is K04, asked for the person behind the call.
type Registry interface {
	// Publish registers a version of an agent. The same key is the same version, also after a request that
	// broke off.
	Publish(ctx context.Context, key string, version NewVersion) error
	// Version returns nil when the entry has no such version.
	Version(ctx context.Context, entry wire.ID, number string) (*drafts.Version, error)
}

// Order is one test for K06 (TestNew in k06.runtime.v1). It does not say what the case expects.
type Order struct {
	Run        wire.ID              `json:"test_run"`
	Case       string               `json:"case"`
	Repetition int                  `json:"repetition"`
	Manifest   jsontext.Value       `json:"manifest"`
	Tools      []tools.Given        `json:"tools"`
	Purpose    string               `json:"purpose"`
	Model      string               `json:"model"`
	Input      suites.Input         `json:"input"`
	Autonomy   string               `json:"autonomy"`
	Passages   []suites.Passage     `json:"passages,omitzero"`
	Memory     []suites.MemoryEntry `json:"memory,omitzero"`
	Replies    []string             `json:"replies,omitzero"`
}

// Records are the runs for reading.
type Records interface {
	// Run returns nil when there is no such run.
	Run(ctx context.Context, id wire.ID) (*Run, error)
	// Runs returns the runs of a draft before one of them, newest first and without their reports.
	Runs(ctx context.Context, draft, before wire.ID, limit int) ([]Run, error)
	// TestsOf returns the tests of a case with their transcripts.
	TestsOf(ctx context.Context, run wire.ID, about string) ([]Test, error)
	// Transcript returns that of a test that K06 has ended.
	Transcript(ctx context.Context, test wire.ID) (jsontext.Value, error)
	// Answered returns the numbers of the calls of a test that the simulator has answered.
	Answered(ctx context.Context, test wire.ID) ([]wire.ID, error)
}

// Book is the runs inside of one change.
type Book interface {
	drafts.Book
	// FailedBefore returns how many runs of the same agent, definition and cases have failed, without those of authors.
	FailedBefore(ctx context.Context, run Run) (int, error)
	// AddRun adds a run with its tests. Another one of the same subject that has not ended is a refusal.
	AddRun(ctx context.Context, run Run, tests []Test) error
	// Run returns a run that nobody else can change before this change has ended, or nil.
	Run(ctx context.Context, id wire.ID) (*Run, error)
	SaveRun(ctx context.Context, run Run) error
	// Room reports whether another test may run at K06 now.
	Room(ctx context.Context) (bool, error)
	SaveTest(ctx context.Context, test Test) error
	// Finished returns a running run whose tests have all ended, or nil.
	Finished(ctx context.Context) (*Run, error)
	// Tests returns all tests of a run without their transcripts.
	Tests(ctx context.Context, run wire.ID) ([]Test, error)
	// Prove writes the verdict on a run into the evidence chain.
	Prove(ctx context.Context, run Run) (wire.EvidenceRef, error)
	// Conclude saves the verdict and announces it.
	Conclude(ctx context.Context, run Run) error
	// AnnounceVersion tells the other components about a published draft.
	AnnounceVersion(ctx context.Context, version Published) error
}

// Changes carries out changes that no request has asked for.
type Changes interface {
	// Change runs work as one change: everything of it takes effect, or nothing.
	Change(ctx context.Context, work func(book Book) error) error
}

// Step is a test after which somebody has to look.
type Step struct {
	Test
	// Over says that the run has ended, so that nobody needs the test any more.
	Over bool
}

// Queue has the tests after which somebody has to look.
type Queue interface {
	// Next returns the test that is due, or nil. Nobody else gets it before the time that until returns. Tests
	// that wait for their beginning are among them only when another one may begin.
	Next(ctx context.Context, begin bool, until func(step Step) time.Time) (*Step, error)
	// Settle saves what has become of the test. It does nothing if somebody else has the test now, because
	// the time of the step was over.
	Settle(ctx context.Context, step Step, test Test) error
}

// Calls are what agents have called in tests.
type Calls interface {
	// Session returns the test with a number of K06, or nil.
	Session(ctx context.Context, session wire.ID) (*Test, error)
	// Keep keeps a call and reports whether its test still runs. Without that the call is not kept.
	Keep(ctx context.Context, call Call) (bool, error)
}

// Call is the call of a tool in a test.
type Call struct {
	ID        wire.ID
	Test      wire.ID
	Tool      string
	Operation string
	Arguments jsontext.Value
	// Answered says whether the case had a response for it.
	Answered bool
}
