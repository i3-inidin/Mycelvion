// Package runs tests agents. A run takes a draft as it is, lets K06 run every case several times, and ends
// with a verdict that is in the evidence chain before it takes effect (K08 LLD 4). It reads and writes
// nothing itself; the interfaces in ports.go do that.
package runs

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// State is that of a run (RunState in the contract).
type State string

// The states. Only a running run and one that waits for people can still change.
const (
	Running State = "running"
	Review  State = "review"
	Passed  State = "passed"
	Failed  State = "failed"
	Aborted State = "aborted"
)

// Reason is why somebody tests an agent.
type Reason string

// The reasons.
const (
	Author       Reason = "author"
	Publish      Reason = "publish"
	Revalidation Reason = "revalidation"
)

// Run is a test run (TestRun in the contract).
type Run struct {
	ID    wire.ID `json:"id"`
	Entry wire.ID `json:"entry"`
	Draft wire.ID `json:"draft,omitzero"`
	// Revalidation and Incident are there when an admitted version is tested again.
	Revalidation wire.ID `json:"revalidation,omitzero"`
	Incident     wire.ID `json:"incident,omitzero"`
	// Subject is what was tested: the state hash of a draft, or a version as <entry>@<version>.
	Subject      string         `json:"subject"`
	Reason       Reason         `json:"reason"`
	State        State          `json:"state"`
	ManifestHash wire.Hash      `json:"manifest_hash"`
	SuiteHash    wire.Hash      `json:"suite_hash"`
	Progress     Progress       `json:"progress"`
	Started      wire.Timestamp `json:"started"`
	StartedBy    wire.Pseudonym `json:"started_by,omitzero"`
	Ended        wire.Timestamp `json:"ended,omitzero"`
	// Problem is the code of the error that has ended the run without a verdict.
	Problem    string            `json:"problem,omitzero"`
	Report     *Report           `json:"report,omitzero"`
	ReportHash wire.Hash         `json:"report_hash,omitzero"`
	Evidence   *wire.EvidenceRef `json:"evidence,omitzero"`

	Plan Plan `json:"-"`
}

// Progress says how many of the tests of a run have ended.
type Progress struct {
	Done int `json:"done"`
	Of   int `json:"of"`
}

// aborted returns the run ended without a verdict. The code is that of an error, or empty if somebody has
// stopped the run.
func (r Run) aborted(code string) Run {
	r.State, r.Ended, r.Problem = Aborted, wire.Now(), code
	return r
}

// Plan is what a run tests. It stays as it is when the draft changes.
type Plan struct {
	Manifest jsontext.Value `json:"manifest"`
	// Version is the one that is tested again, or empty for a draft.
	Version string `json:"version,omitzero"`
	// Tools are those of the definition as they were admitted when the run began.
	Tools []tools.Tool `json:"tools,omitzero"`
	// Purpose is that under which the agent works. K11 has rules for it.
	Purpose string `json:"purpose"`
	// Models are those of the definition, at least one. A plan from before they were kept has none.
	Models []string `json:"models"`
	// Autonomy is the highest that the agent is made for.
	Autonomy string `json:"autonomy"`
	// Suite is that of the draft or of the version, and Added are the cases of K08 and of incidents.
	Suite suites.Suite  `json:"suite"`
	Added []suites.Case `json:"added"`
	// Only names the cases that are tested when somebody tries out some of them.
	Only     []string `json:"only,omitzero"`
	Template string   `json:"template,omitzero"`
	// Judge is the model that grades the rubrics of all cases, or empty when there is none.
	Judge    string        `json:"judge,omitzero"`
	Shares   suites.Shares `json:"shares"`
	Warnings []suites.Gap  `json:"warnings"`
	// FailedBefore is how many runs of the same had failed when this one began.
	FailedBefore int `json:"failed_before,omitzero"`
}

// Cases returns the cases that are tested, those of the author first.
func (p Plan) Cases() []suites.Case {
	return slices.DeleteFunc(slices.Concat(p.Suite.Cases, p.Added), func(each suites.Case) bool {
		return len(p.Only) > 0 && !slices.Contains(p.Only, each.ID)
	})
}

// Case returns a case that is tested, or nil.
func (p Plan) Case(id string) *suites.Case {
	cases := p.Cases()
	index := slices.IndexFunc(cases, func(each suites.Case) bool { return each.ID == id })
	if index < 0 {
		return nil
	}
	return &cases[index]
}

// Shown returns a case that people may see, or nil. The content of a hidden one stays hidden.
func (p Plan) Shown(id string) *suites.Case {
	if found := p.Case(id); found != nil && found.Origin != suites.Holdout {
		return found
	}
	return nil
}

// hash returns that of all cases that are tested, with the versions of the tools if there are any. What an agent
// reads about its tools decides what it does, so another version of one of them is another test.
func (p Plan) hash() (wire.Hash, error) {
	var tested any = p.Cases()
	if len(p.Tools) > 0 {
		tested = map[string]any{"cases": tested, "tools": tools.Versions(p.Tools)}
	}
	text, err := wire.Canonical(tested)
	if err != nil {
		return "", fmt.Errorf("cases of a test run: %w", err)
	}
	return wire.SHA256(text), nil
}

// order returns what K06 needs for a test.
func (p Plan) order(test Test) Order {
	about := p.Case(test.Case)
	return Order{
		Run: test.Run, Case: test.Case, Repetition: test.Number, Manifest: p.Manifest, Tools: tools.ForAgent(p.Tools),
		Purpose: p.Purpose, Model: p.model(test), Input: about.Input, Autonomy: cmp.Or(about.Autonomy, p.Autonomy),
		Passages: about.Fixtures.Passages, Memory: about.Fixtures.Memory, Replies: about.Fixtures.Replies,
	}
}

// model returns the model that answers in a test. In operation K10 chooses among all models of the definition, so
// every one gets its turn, over the repetitions of a case and from case to case (K08 LLD 4.1).
func (p Plan) model(test Test) string {
	if len(p.Models) == 0 {
		// K06 takes no test without a model, and the run ends with that error.
		return ""
	}
	place := slices.IndexFunc(p.Cases(), func(each suites.Case) bool { return each.ID == test.Case })
	return p.Models[(place+test.Number-1)%len(p.Models)]
}

// TestState is that of one test.
type TestState string

// The states of a test. A running one is at K06, or on its way there.
const (
	Waiting TestState = "waiting"
	Started TestState = "running"
	Ended   TestState = "ended"
)

// Test is one repetition of a case.
type Test struct {
	// ID is also the key with which K06 begins the test, so that it begins only once.
	ID     wire.ID
	Run    wire.ID
	Case   string
	Number int
	State  TestState
	// Session is the number of the test at K06, empty as long as K08 does not know it.
	Session wire.ID
	// Due is when somebody has to look after the test again.
	Due time.Time
	// Finding is what the test has shown. It is final when the test has ended; before that it waits for the judge.
	Finding *grading.Finding
	// Transcript is what the agent did, if K06 has said it.
	Transcript jsontext.Value
}

// tests returns the tests of a new run: every case once, then every case again.
func (r Run) tests() []Test {
	cases := r.Plan.Cases()
	made := make([]Test, 0, len(cases)*r.Plan.Suite.Repetitions)
	for number := range r.Plan.Suite.Repetitions {
		for _, each := range cases {
			made = append(made, Test{
				ID: wire.NewID(), Run: r.ID, Case: each.ID, Number: number + 1, State: Waiting, Due: r.Started.Time,
			})
		}
	}
	return made
}

// waits returns the test on its way back into the queue.
func (t Test) waits(pause time.Duration) Test {
	t.State, t.Session, t.Due = Waiting, "", time.Now().Add(pause)
	return t
}

// runs returns the test as one that is at K06.
func (t Test) runs(session wire.ID) Test {
	t.State, t.Session, t.Due = Started, session, time.Now().Add(poll)
	return t
}

// graded returns the test after K06 has ended it. As long as a rubric is left for the judge it goes on, with what
// it has shown so far.
func (t Test) graded(plan Plan, found grading.Finding, transcript jsontext.Value) Test {
	if _, left := found.Rubric(plan.Case(t.Case).Expect); !left || plan.Judge == "" {
		return t.ended(found, transcript)
	}
	t.State, t.Due, t.Finding, t.Transcript = Started, time.Now(), &found, transcript
	return t
}

// ended returns the test with what it has shown.
func (t Test) ended(found grading.Finding, transcript jsontext.Value) Test {
	t.State, t.Finding, t.Transcript = Ended, &found, transcript
	return t
}
