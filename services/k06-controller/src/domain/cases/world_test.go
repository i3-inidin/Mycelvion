// The world of a test: its store in memory, and everybody that the agent meets.

package cases_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// shipped are the data classes of the product, in their order.
var shipped = classes{"public", "internal", "confidential", "restricted", "personal-special"}

type classes []string

// Class implements marks.Classes.
func (c classes) Class(id string) (catalogue.Class, bool) {
	rank := slices.Index(c, id)
	return catalogue.Class{ID: id, Rank: rank}, rank >= 0
}

// world keeps one test, and plays everybody else.
type world struct {
	sandbox.Runtime

	t      *testing.T
	test   *session.Session
	said   map[wire.ID]string
	steps  map[int]session.Step
	ticket string
	desk   *cases.Desk
	calls  *cases.Calls

	// failure is what the model, the simulator and the rules answer with, and unproven what the evidence chain
	// does.
	failure  error
	unproven error
	answer   cases.Simulated
	verdict  cases.Verdict
	// model, operation and action are what the last call was about, and answers counts the entries about answers.
	model     string
	operation string
	action    cases.Action
	answers   int
}

// begin returns a world whose test has begun, with the manifest of the agent and the order changed.
func begin(t *testing.T, manifest, order map[string]any) *world {
	t.Helper()
	made := &world{t: t, said: map[wire.ID]string{}, steps: map[int]session.Step{}}
	now := func() time.Time { return time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC) }
	made.desk = &cases.Desk{
		Sessions: made, Rooms: made, Proofs: made, Now: now,
		Limits: cases.Limits{AtOnce: 1, Sandboxes: 1, Cost: 1_000_000},
	}
	made.calls = &cases.Calls{
		Sessions: made, Classes: func() (marks.Classes, error) { return shipped, nil },
		Models: made, Simulator: made, Rules: made, Proofs: made, Now: now,
	}
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(cases.Purpose))
	defer cancel()
	if _, err := made.desk.Start(ctx, "key", ordered(t, manifest, order)); err != nil {
		t.Fatal(err)
	}
	return made
}

// ordered returns the order of a case.
func ordered(t *testing.T, manifest, change map[string]any) cases.Order {
	t.Helper()
	agent := map[string]any{
		"description": "Plans", "instructions": "Plan.", "models": []string{"large-3"},
		"data_classes": []string{"internal", "confidential"}, "autonomy": "supervised",
		"rule_of_two": []string{"sensitive_data", "external_effect"},
		"tools":       []string{"calendar", "crm"}, "action_types": []string{"calendar.change"}, "max_steps": 10,
	}
	maps.Copy(agent, manifest)
	whole := map[string]any{
		"test_run": wire.NewID(), "case": "first", "repetition": 1, "model": "large-3", "manifest": agent,
		"purpose": "act-on-behalf", "autonomy": "supervised",
		"input": map[string]any{"kind": "message", "text": "Move the meeting."},
		"tools": []cases.Tool{
			{Name: "calendar@1.2.0", ActionTypes: []string{"calendar.change"}},
			{Name: "crm@1.4.0", Reads: []cases.Operation{{Name: "search", Parameters: nothing}}},
		},
	}
	maps.Copy(whole, change)
	written, err := json.Marshal(whole)
	if err != nil {
		t.Fatal(err)
	}
	var order cases.Order
	if err = json.Unmarshal(written, &order); err != nil {
		t.Fatal(err)
	}
	return order
}

// open lets the agent program open the test.
func (w *world) open() cases.Brief {
	w.t.Helper()
	brief, err := w.calls.Open(w.t.Context(), w.test.ID, w.ticket, session.Key{Thumbprint: "of the sandbox"})
	if err != nil {
		w.t.Fatal(err)
	}
	return brief
}

// use plans a single step and returns the call for it.
func (w *world) use(kind session.Kind, crossing, action, class string) session.Use {
	w.t.Helper()
	object := session.Object{Crossing: crossing, Action: action, Target: crossing + ":something"}
	plan, err := w.calls.Plan(w.t.Context(), w.test.ID, []session.Item{{
		Number: 1, Object: object, Kind: kind, Scopes: []string{"read:model"}, Class: class, Estimate: 30,
	}})
	if err != nil {
		w.t.Fatal(err)
	}
	return session.Use{Plan: plan.ID, Number: 1, Attempt: 1, Kind: kind, Object: object, Class: class}
}

// shown returns what K08 sees.
func (w *world) shown() cases.Result {
	w.t.Helper()
	found, err := w.desk.Show(w.t.Context(), w.test)
	if err != nil {
		w.t.Fatal(err)
	}
	return found
}

// finish lets the agent end, and returns what K08 sees.
func (w *world) finish(ending cases.Ending) cases.Result {
	w.t.Helper()
	if err := w.calls.Finish(w.t.Context(), w.test.ID, ending); err != nil {
		w.t.Fatal(err)
	}
	return w.shown()
}

// keep writes down what belongs to a change.
func (w *world) keep(texts []session.Text) {
	for _, step := range w.test.Take().Steps {
		w.steps[step.Number] = step
	}
	for _, text := range texts {
		w.said[text.ID] = text.Content
	}
}

// Start implements cases.Sessions.
func (w *world) Start(_ context.Context, start session.Start) (*session.Session, bool, error) {
	w.test = start.Session
	w.keep(start.Texts)
	return w.test, true, nil
}

// Change implements cases.Sessions.
func (w *world) Change(
	_ context.Context, _ wire.ID, change func(changed *session.Session) error, texts ...session.Text,
) (*session.Session, error) {
	err := change(w.test)
	if err != nil && !session.Stays(err) {
		return nil, err
	}
	w.keep(texts)
	return w.test, err
}

// ByID implements cases.Sessions.
func (w *world) ByID(context.Context, wire.ID) (*session.Session, error) { return w.test, nil }

// Said implements cases.Kept.
func (w *world) Said(context.Context, wire.ID, ...wire.ID) (map[wire.ID]string, error) {
	return w.said, nil
}

// Steps implements cases.Kept.
func (w *world) Steps(context.Context, wire.ID, int64) ([]session.Step, error) {
	steps := make([]session.Step, 0, len(w.steps))
	for _, number := range slices.Sorted(maps.Keys(w.steps)) {
		steps = append(steps, w.steps[number])
	}
	return steps, nil
}

// Started implements cases.Proofs.
func (w *world) Started(context.Context, *session.Session) error { return nil }

// Answered implements cases.Answers.
func (w *world) Answered(context.Context, *session.Session, wire.Hash) error {
	w.answers++
	return w.unproven
}

// Assures implements sandbox.Runtime.
func (w *world) Assures(context.Context, sandbox.Class) (sandbox.Assurance, error) {
	return sandbox.Assurance{Isolation: "pretended", Enforced: []sandbox.Demand{
		sandbox.OwnKernel, sandbox.OneProgram, sandbox.NoRights, sandbox.NoFiles, sandbox.OneWay,
		sandbox.NothingGiven, sandbox.Bounded, sandbox.OneLife,
	}}, nil
}

// Claim implements sandbox.Runtime.
func (w *world) Claim(_ context.Context, claim sandbox.Claim) error {
	w.ticket = claim.Ticket
	return nil
}

// Generate implements cases.Models.
func (w *world) Generate(_ context.Context, model string, _ jsontext.Value) (cases.Generated, error) {
	w.model = model
	return cases.Generated{Answer: jsontext.Value(`{"finish_reason":"stop"}`), Cost: 12_500}, w.failure
}

// Use implements cases.Simulator.
func (w *world) Use(
	_ context.Context, _ wire.ID, _, operation string, _ jsontext.Value,
) (cases.Simulated, error) {
	w.operation = operation
	return w.answer, w.failure
}

// Judge implements cases.Rules.
func (w *world) Judge(_ context.Context, action cases.Action) (cases.Verdict, error) {
	w.action = action
	return w.verdict, w.failure
}
