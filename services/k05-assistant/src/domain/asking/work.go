// The way of one question to its answer.

package asking

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/composing"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/protection"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/searching"
)

// Work is a question on its way to an answer.
type Work struct {
	with     *Assistant
	dialogue conversations.Dialogue
	question Question
	asked    planning.Question
	current  *catalogue.Catalogue

	listener Listener
	// part is what the current step needs.
	part   answers.Missing
	result Result
}

// Conversation returns the conversation that the question belongs to.
func (w *Work) Conversation() wire.ID { return w.dialogue.Conversation().ID }

// Make makes the answer. The time of the context is the time for all steps together. How it went is up to
// Finish.
func (w *Work) Make(ctx context.Context, listener Listener) {
	w.listener = listener
	if err := w.run(ctx); err != nil {
		w.result.settle(ctx, err, w.part)
	}
}

// Finish proves in the evidence chain how the question has ended, and adds the answer to its conversation.
// Only then the caller gets it. An error is a halt, a refusal, a defect, or that nobody waits any more; a
// part that does not work is an answer that says so. The context needs time of its own, because the end is
// proven also when that of the question is over.
func (w *Work) Finish(ctx context.Context) (*answers.Answer, error) {
	defer func() {
		w.result.Duration = time.Since(w.result.Started)
		w.with.parts.Reports.Ended(&w.result)
	}()
	reference, err := w.with.parts.Chain.Answered(ctx, &w.result)
	if w.result.Refused != nil {
		return nil, errors.Join(w.result.Refused, err)
	}
	if err == nil {
		w.result.Answer.Evidence = reference
		err = w.keep(ctx)
	}
	if err != nil {
		w.result.Answer.Outcome, w.result.Cause, w.result.Refused = answers.Unavailable, err, err
		return nil, err
	}
	w.with.parts.Runs.Record(ctx, &w.result)
	return &w.result.Answer, nil
}

// keep adds the answer to its conversation.
func (w *Work) keep(ctx context.Context) error {
	return w.dialogue.Keep(ctx,
		conversations.Turn{
			Run: w.result.Run, Class: w.result.Class, Preferences: w.result.Preferences, Answer: w.result.Answer,
		},
		conversations.Notice{
			Task: string(w.result.Task), QuestionClass: string(w.result.QuestionClass),
			Dropped: w.result.DroppedClaims(), Latency: time.Since(w.result.Started),
		})
}

// run goes through the steps.
func (w *Work) run(ctx context.Context) error {
	remembered := remember(ctx, w.with.parts.Memory)
	defer remembered.end()
	var plan *planning.Plan
	err := w.step(Planning, answers.Model, func() (err error) {
		plan, err = w.with.planner.Plan(ctx, w.current, w.asked)
		return err
	})
	if err != nil {
		return err
	}
	w.result.Task, w.result.QuestionClass, w.result.Class = plan.Task, plan.Class(), plan.Protection.ID
	wishes := w.store(ctx, plan, remembered)
	defer wishes.into(&w.result)
	if !plan.Asks() {
		w.result.abstain(answers.NoQuestion)
		return nil
	}
	return w.answer(ctx, plan, remembered)
}

// answer finds the evidence for a plan and lets a model write from it.
func (w *Work) answer(ctx context.Context, plan *planning.Plan, remembered *recall) error {
	var found *searching.Evidence
	err := w.step(Retrieval, answers.Knowledge, func() (err error) {
		found, err = searching.Search(ctx, w.with.parts.Library, plan, w.question.Spaces, w.asked.Earlier)
		return err
	})
	if err != nil {
		return err
	}
	w.result.Answer.Complete, w.result.Answer.MissingSourceTypes = found.Complete, found.Missing
	if len(found.Passages) == 0 {
		w.result.abstain(answers.NoEvidence)
		return nil
	}
	err = w.step(Composition, answers.Model, func() error { return w.compose(ctx, plan, found, remembered) })
	w.result.Steps[Composition] -= w.result.Steps[Verification]
	return err
}

// step tells the listener of a step, does it, and measures it.
func (w *Work) step(step Step, part answers.Missing, work func() error) error {
	w.part = part
	if err := w.listener.Step(step); err != nil {
		return err
	}
	started := time.Now()
	defer func() { w.result.Steps[step] = time.Since(started) }()
	return work()
}

// compose lets a model write the answer and takes what the checks have left of it. The data class is the
// highest one of the question and all evidence.
func (w *Work) compose(
	ctx context.Context, plan *planning.Plan, found *searching.Evidence, remembered *recall,
) error {
	classes := []string{plan.Protection.ID}
	for _, passage := range found.Passages {
		classes = append(classes, passage.Class)
	}
	class, err := protection.Highest(w.current, classes...)
	if err != nil {
		// A passage has a class that the catalogue does not have (yet), so no model may see it.
		return &answers.Failure{Part: answers.Knowledge, Cause: err}
	}
	w.result.Class, w.result.Read = class.ID, found.Passages
	brief := &composing.Brief{
		Task: plan.Task, Class: class.ID, Question: plan.Question, Language: w.asked.Language, Today: time.Now(),
		// What the question says itself counts at once, whether the memory has taken it or not.
		Preferences: slices.Clone(plan.Remember), Earlier: w.asked.Earlier, Evidence: found.Passages,
	}
	w.follow(remembered, brief, class)
	verdict, err := w.with.checker.Write(ctx, brief, w.claim)
	if err != nil {
		return err
	}
	w.result.Steps[Verification] = verdict.Waited
	w.result.take(verdict)
	return nil
}

// claim passes a checked claim on. The checks call it for one claim at a time.
func (w *Work) claim(claim answers.Claim) error {
	if w.result.FirstClaim == 0 {
		w.result.FirstClaim = time.Since(w.result.Started)
	}
	return w.listener.Claim(claim)
}
