// Stand-in for K12: a test says what people have told the platform.

package standin

import (
	"context"
	_ "embed"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/experience"
)

//go:embed generated/k12.errors.v1.json
var experienceErrors []byte

// Entry is an entry of a personal memory.
type Entry struct {
	ID     wire.ID `json:"id"`
	Level  string  `json:"level"`
	Kind   string  `json:"kind"`
	Text   string  `json:"text"`
	Status string  `json:"status"`
	Origin string  `json:"origin"`
}

// Preference returns what a person has said about the form of all answers.
func Preference(text string) Entry {
	return Entry{wire.NewID(), "user_general", "preference", text, "reviewed", "instruction"}
}

// Recall is a question for entries that came in.
type Recall struct {
	Subject wire.Pseudonym `json:"-"`
	Purpose string         `json:"-"`

	Task   string   `json:"task"`
	Levels []string `json:"levels"`
}

// Feedback is what came in about an answer.
type Feedback struct {
	Subject wire.Pseudonym `json:"-"`
	Purpose string         `json:"-"`
	Run     wire.ID        `json:"-"`

	Class      string    `json:"class"`
	Answer     wire.ID   `json:"answer"`
	Correction string    `json:"correction"`
	Used       []wire.ID `json:"entries_used"`
}

// Experience stands in for K12.
type Experience struct {
	// Address is where the stand-in listens.
	Address string
	// Errors has every error that K12 can return.
	Errors *problem.Catalogue

	mu       sync.Mutex
	entries  map[wire.Pseudonym][]Entry
	recalls  []Recall
	feedback []Feedback
	records  []Record
	failure  string
	closed   string
	silent   bool

	instructions []Instruction
}

// StartExperience starts a K12 that nobody has told anything.
func StartExperience(t *testing.T, kernel *trusttest.Kernel) *Experience {
	t.Helper()
	made := &Experience{Errors: problem.MustLoad("k12", experienceErrors), entries: map[wire.Pseudonym][]Entry{}}
	made.Address = kernel.Serve("k12", server.Settings{
		Catalogue: made.Errors, Verifier: kernel.Issuer.Verifier("k12"),
		Provided: []server.Provided{{Contract: experience.Contract, Handlers: server.Handlers{
			"recall": made.recall, "addFeedback": made.addFeedback, "recordRun": made.recordRun,
			"addInstruction": made.addInstruction,
		}}},
	})
	return made
}

// Remember gives a person a memory with some entries. K12 returns all of them, whatever it is asked for.
func (e *Experience) Remember(person wire.Pseudonym, entries ...Entry) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.entries[person] = entries
}

// Fail lets every call fail with a reason such as halted.provider; an empty one ends that.
func (e *Experience) Fail(reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.failure = reason
}

// Close lets every question for entries get the answer that the store of the person was not opened, for a reason
// such as k12.halted.keys; an empty one ends that.
func (e *Experience) Close(code string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = code
}

// Silence lets no question for entries get an answer.
func (e *Experience) Silence() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.silent = true
}

// Recalls returns the questions for entries so far.
func (e *Experience) Recalls() []Recall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.recalls)
}

// Feedback returns what came in about answers so far.
func (e *Experience) Feedback() []Feedback {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.feedback)
}

// recall answers the operation of the same name.
func (e *Experience) recall(ctx context.Context, request *server.Request) (*server.Answer, error) {
	recall := Recall{Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose}
	if err := request.Decode(&recall); err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.recalls = append(e.recalls, recall)
	entries, failure, silent := slices.Clone(e.entries[recall.Subject]), e.failure, e.silent
	closed := e.closed
	e.mu.Unlock()
	if silent {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if failure != "" {
		return nil, e.Errors.New(failure)
	}
	known := map[string]any{"completeness": "complete", "entries": append([]Entry{}, entries...)}
	if closed != "" {
		known = map[string]any{
			"completeness": "unavailable", "entries": []Entry{},
			"missing": []map[string]string{{"level": recall.Levels[0], "code": closed}},
		}
	}
	return server.JSON(http.StatusOK, known), nil
}

// addFeedback answers the operation of the same name. A run without a record of its person is not known.
func (e *Experience) addFeedback(_ context.Context, request *server.Request) (*server.Answer, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failure != "" {
		return nil, e.Errors.New(e.failure)
	}
	came := Feedback{
		Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose, Run: wire.ID(request.Path["run"]),
	}
	if err := request.Decode(&came); err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(e.records, func(each Record) bool {
		return each.Run == came.Run && each.Subject == came.Subject
	}) {
		return nil, e.Errors.New("invalid.not_found")
	}
	e.feedback = append(e.feedback, came)
	return recorded(), nil
}
