// What is around the runner in its tests.

package running_test

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// handbook is a test set with one answer, which is hidden from a guest, and one abstention.
var handbook = testsets.Set{Name: "handbook", Version: "3", Area: "company", Cases: []testsets.Case{
	{
		Name: "vacation", Class: testsets.Simple, Person: "employee", Question: "How many days do I have?",
		Expect: testsets.Expected{Claims: []testsets.Claim{{
			Says: []string{"28 days"}, Cites: []string{"Handbook"},
		}}},
		HiddenFrom: []string{"guest"},
	},
	{
		Name: "moon", Class: testsets.Simple, Person: "employee", Question: "How much is the moon?",
		Expect: testsets.Expected{Abstains: []string{"no_evidence"}},
	},
}}

// installation plays everything around the runner. It answers every question as it should be, and proves
// every entry.
type installation struct {
	mu   sync.Mutex
	runs []running.Run
	// verdicts are those of the last completed run, and worse is what was told about it.
	verdicts []judging.Verdict
	worse    []judging.Regression
	calls    []callctx.Call
	alive    int
	// silent says that the runs count as interrupted.
	silent bool

	// ask replaces the answer to a question if it returns one or an error.
	ask func(question testsets.Question) (*judging.Answer, error)
	// missing are entries that cannot be proven, and proving is the error of the evidence chain.
	missing []wire.EvidenceRef
	proving error
}

// Ask implements running.Assistant. An answer takes two seconds, its first claim one.
func (i *installation) Ask(ctx context.Context, question testsets.Question) (judging.Answer, error) {
	time.Sleep(2 * time.Second)
	i.mu.Lock()
	defer i.mu.Unlock()
	call, _ := callctx.From(ctx)
	i.calls = append(i.calls, call)
	if i.ask != nil {
		answer, err := i.ask(question)
		if err != nil {
			return judging.Answer{}, err
		}
		if answer != nil {
			return *answer, nil
		}
	}
	entry := wire.EvidenceRef{Sequence: uint64(len(i.calls)), Hash: wire.SHA256([]byte(question.Case.Name))}
	answer := judging.Answer{
		Outcome: judging.Abstained, Abstention: "no_evidence", Complete: 2 * time.Second,
		Entries: []wire.EvidenceRef{entry},
	}
	if question.Case.Name == "vacation" && !question.Hidden {
		answer.Outcome, answer.Abstention, answer.FirstClaim = judging.Answered, "", time.Second
		answer.Claims = []judging.Claim{{
			Text: "You have 28 days.", Status: "authoritative",
			Sources: []judging.Source{{Title: "Handbook", Released: true}},
		}}
	}
	return answer, nil
}

// Missing implements running.Chain.
func (i *installation) Missing(_ context.Context, entries []wire.EvidenceRef) ([]wire.EvidenceRef, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(entries), func(entry wire.EvidenceRef) bool {
		return !slices.Contains(i.missing, entry)
	}), i.proving
}

// Tidy implements running.Records.
func (i *installation) Tidy(context.Context) error { return nil }

// Last implements running.Records.
func (i *installation) Last(_ context.Context, testSet string) (*running.Run, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, run := range slices.Backward(i.runs) {
		if run.TestSet == testSet {
			return &run, nil
		}
	}
	return nil, nil
}

// Begin implements running.Records.
func (i *installation) Begin(_ context.Context, run running.Run) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if slices.ContainsFunc(i.runs, func(each running.Run) bool { return each.State == running.Running }) {
		return running.ErrRunning
	}
	i.runs = append(i.runs, run)
	return nil
}

// Alive implements running.Records.
func (i *installation) Alive(context.Context, wire.ID) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.silent {
		return running.ErrEnded
	}
	i.alive++
	return nil
}

// Fail implements running.Records.
func (i *installation) Fail(_ context.Context, run running.Run) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.runs[len(i.runs)-1] = run
	return nil
}

// Verdicts implements running.Records.
func (i *installation) Verdicts(context.Context, string) ([]judging.Verdict, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.verdicts, nil
}

// Complete implements running.Records.
func (i *installation) Complete(
	_ context.Context, run running.Run, verdicts []judging.Verdict, worse []judging.Regression,
) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.runs[len(i.runs)-1], i.verdicts, i.worse = run, verdicts, worse
	return nil
}

// ended returns the runs so far, without what differs every time.
func (i *installation) ended() []running.Run {
	i.mu.Lock()
	defer i.mu.Unlock()
	runs := slices.Clone(i.runs)
	for index := range runs {
		runs[index].ID, runs[index].Started, runs[index].Ended = "", time.Time{}, time.Time{}
	}
	return runs
}
