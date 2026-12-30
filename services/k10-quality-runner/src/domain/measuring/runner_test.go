package measuring

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// playedGateway has models that say yes to everything, except for those that do not answer.
type playedGateway struct {
	mu     sync.Mutex
	models []Model
	unread error
	faults map[string]error
	asked  int
}

// Models implements Gateway.
func (g *playedGateway) Models(context.Context) ([]Model, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.models), g.unread
}

// Ask implements Gateway.
func (g *playedGateway) Ask(_ context.Context, model string, _ Question) (Answer, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked++
	return Answer{Text: "yes", Finish: finished}, g.faults[model]
}

// Record implements Gateway.
func (g *playedGateway) Record(_ context.Context, model string, result Result) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	index := slices.IndexFunc(g.models, func(each Model) bool { return each.ID == model })
	g.models[index].Results = append(g.models[index].Results, result)
	return nil
}

// change does something to the gateway between two looks.
func (g *playedGateway) change(how func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	how()
}

// started is a runner with two questions, of which the models can answer one.
type started struct {
	*Runner
	t       *testing.T
	gateway *playedGateway
}

// startRunner runs a runner for a gateway until the test ends.
func startRunner(t *testing.T, gateway *playedGateway) *started {
	t.Helper()
	set := Set{Task: "answer", Version: 1, Cases: []Case{
		{Name: "easy", Question: "?", Says: [][]string{{"yes"}}},
		{Name: "hard", Question: "?", Says: [][]string{{"no"}}},
	}}
	runner := New(gateway, []Set{set}, 5*time.Minute, slog.New(slog.DiscardHandler))
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- runner.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	return &started{runner, t, gateway}
}

// after lets time pass and says how many questions were asked until then, and what the fault is.
func (s *started) after(wait time.Duration, asked int, fault string) {
	s.t.Helper()
	time.Sleep(wait)
	synctest.Wait()
	s.gateway.mu.Lock()
	defer s.gateway.mu.Unlock()
	got := ""
	if err := s.Fault(); err != nil {
		got = err.Error()
	}
	if s.gateway.asked != asked || got != fault {
		s.t.Fatalf("%d questions and the fault %q instead of %d and %q", s.gateway.asked, got, asked, fault)
	}
}

// A model is measured at once, after a week, and when its version changes. Those that cannot answer in
// words or are withdrawn are left alone.
func TestSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gateway := &playedGateway{models: []Model{
			{ID: "first", Version: "1", Capabilities: []string{text}},
			{ID: "gone", Capabilities: []string{text}, State: withdrawn},
			{ID: "vectors", Capabilities: []string{"embedding"}},
		}}
		runner := startRunner(t, gateway)
		runner.after(time.Second, 2, "")
		runner.after(6*24*time.Hour, 2, "")
		runner.after(2*24*time.Hour, 4, "")
		gateway.change(func() { gateway.models[0].Version = "2" })
		runner.after(6*time.Minute, 6, "")
		gateway.change(func() {
			last := gateway.models[0].Results[2]
			if last.Version != "2" || last.TestSet != "answer@1" || last.Score != 0.5 || last.Cases != 2 {
				t.Errorf("the result is %+v", last)
			}
		})
	})
}

// A question that cannot be asked ends the set without a result, and the model is left alone for an
// hour. The other models are measured all the same.
func TestFaults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gateway := &playedGateway{
			models: []Model{{ID: "first", Capabilities: []string{text}}, {ID: "second", Capabilities: []string{text}}},
			faults: map[string]error{"first": errors.New("no budget")},
		}
		runner := startRunner(t, gateway)
		runner.after(time.Second, 3, "first: answer@1: no budget")
		runner.after(55*time.Minute, 3, "first: answer@1: no budget")
		runner.after(10*time.Minute, 4, "first: answer@1: no budget")
		gateway.change(func() {
			if len(gateway.models[0].Results) != 0 || len(gateway.models[1].Results) != 1 {
				t.Errorf("the results are %+v", gateway.models)
			}
			gateway.faults = nil
		})
		runner.after(66*time.Minute, 6, "")
		gateway.change(func() { gateway.unread = errors.New("halted") })
		runner.after(6*time.Minute, 6, "catalogue: halted")
		gateway.change(func() { gateway.unread = nil })
		runner.after(6*time.Minute, 6, "")
	})
}
