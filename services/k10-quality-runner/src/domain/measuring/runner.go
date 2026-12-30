// The schedule: which models are measured when, and what happens if that is not possible.

package measuring

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// lasting is how long a result counts (K10-D5).
	lasting = 7 * 24 * time.Hour
	// rest is how long a model is left alone when it could not be measured.
	rest = time.Hour

	// purpose is that of the questions: they serve the platform, and nobody is behind them.
	purpose = "operations"
	// text is the capability that a model needs for all test sets.
	text = "text"
	// withdrawn is the state of a model that nobody may use any more.
	withdrawn = "withdrawn"
	// finished is how a whole answer ends.
	finished = "stop"
)

// Model is a model of the catalogue, as far as its measurement needs it.
type Model struct {
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	State        string   `json:"state"`
	Capabilities []string `json:"capabilities"`
	Results      []Result `json:"results"`
}

// Result is what a version of a model reached in a test set.
type Result struct {
	Version string `json:"version,omitzero"`
	Task    string `json:"task"`
	TestSet string `json:"test_set"`
	// Score is the share of right answers, from 0 to 1.
	Score      float64        `json:"score"`
	Cases      int            `json:"cases"`
	MeasuredAt wire.Timestamp `json:"measured_at"`
}

// Question is what a model is asked.
type Question struct {
	Task         string
	Instructions string
	Text         string
	Passages     []string
}

// Answer is what a model said, and how it ended.
type Answer struct {
	Text   string
	Finish string
}

// Gateway is what the runner needs of the gateway.
type Gateway interface {
	// Models returns all models of the catalogue with their results.
	Models(ctx context.Context) ([]Model, error)
	// Ask lets one model answer. No other model may do it instead.
	Ask(ctx context.Context, model string, question Question) (Answer, error)
	// Record hands in a result.
	Record(ctx context.Context, model string, result Result) error
}

// Runner measures the models of the catalogue, one after the other.
type Runner struct {
	gateway Gateway
	sets    []Set
	pause   time.Duration
	log     *slog.Logger

	mu sync.Mutex
	// faults are by model; the one of the catalogue has no name.
	faults map[string]fault
}

// fault is why something could not be done, and since when.
type fault struct {
	cause error
	since time.Time
}

// New returns a runner that looks for models without a current result after every pause.
func New(gateway Gateway, sets []Set, pause time.Duration, log *slog.Logger) *Runner {
	return &Runner{gateway: gateway, sets: sets, pause: pause, log: log, faults: map[string]fault{}}
}

// Run measures until the unit ends. What cannot be measured is in the log and in Fault, and is tried
// again later.
func (r *Runner) Run(ctx context.Context) error {
	for {
		r.look(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(r.pause):
		}
	}
}

// Fault says what cannot be measured and why, or nothing.
func (r *Runner) Fault() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.faults) == 0 {
		return nil
	}
	var all []string
	for _, name := range slices.Sorted(maps.Keys(r.faults)) {
		all = append(all, cmp.Or(name, "catalogue")+": "+r.faults[name].cause.Error())
	}
	return errors.New(strings.Join(all, "; "))
}

// look measures all models that have no current result.
func (r *Runner) look(ctx context.Context) {
	models, err := r.gateway.Models(ctx)
	if ctx.Err() != nil {
		return
	}
	r.note("", err)
	if err != nil {
		return
	}
	r.forget(models)
	for _, model := range models {
		if r.rests(model.ID) {
			continue
		}
		err := r.measure(ctx, model)
		if ctx.Err() != nil {
			return
		}
		r.note(model.ID, err)
	}
}

// measure brings the results of a model up to date. The first set that does not work ends it, because
// the reason, such as a missing admission or a used up budget, mostly holds for the others as well.
func (r *Runner) measure(ctx context.Context, model Model) error {
	for _, set := range r.sets {
		if !model.lacks(set) {
			continue
		}
		if err := r.run(ctx, model, set); err != nil {
			return fmt.Errorf("%s: %w", set.Name(), err)
		}
	}
	return nil
}

// run asks the questions of a set and hands in the share of right answers, all in one run. A question
// that cannot be asked ends it without a result: the others alone would say something else than the set.
func (r *Runner) run(ctx context.Context, model Model, set Set) error {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	right := 0
	for _, each := range set.Cases {
		answer, err := r.gateway.Ask(ctx, model.ID, set.question(each))
		if err != nil {
			return err
		}
		if set.right(each, answer) {
			right++
			continue
		}
		r.log.Info("a model gave a wrong answer", "model", model.ID, "kind", set.Name(), "reason", each.Name)
	}
	result := Result{
		Version: model.Version, Task: set.Task, TestSet: set.Name(),
		Score: float64(right) / float64(len(set.Cases)), Cases: len(set.Cases), MeasuredAt: wire.Now(),
	}
	if err := r.gateway.Record(ctx, model.ID, result); err != nil {
		return err
	}
	r.log.Info("a model is measured", "model", model.ID, "kind", set.Name(), "count", right)
	return nil
}

// lacks reports whether a model needs a result in a set: there is none for its version and for this
// version of the set, or it is too old.
func (m Model) lacks(set Set) bool {
	if m.State == withdrawn || !slices.Contains(m.Capabilities, text) {
		return false
	}
	return !slices.ContainsFunc(m.Results, func(result Result) bool {
		return result.TestSet == set.Name() && result.Version == m.Version &&
			time.Since(result.MeasuredAt.Time) < lasting
	})
}

// note keeps why something could not be done, or forgets it when it could.
func (r *Runner) note(model string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		delete(r.faults, model)
		return
	}
	r.faults[model] = fault{err, time.Now()}
	r.log.Warn("something could not be measured", "model", cmp.Or(model, "all"), "error", err)
}

// forget drops the faults of models that are not in the catalogue any more.
func (r *Runner) forget(models []Model) {
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.faults, func(name string, _ fault) bool {
		return !slices.ContainsFunc(models, func(model Model) bool { return model.ID == name })
	})
}

// rests reports whether a model could not be measured a short time ago.
func (r *Runner) rests(model string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	last, failed := r.faults[model]
	return failed && time.Since(last.since) < rest
}
