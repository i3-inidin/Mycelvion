// Tests of the calls for text.

package calls

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// outcome is what became of a question.
type outcome struct {
	*Answer
	*Done
	failure *problem.Problem
}

// ask lets the candidates answer a question; the parts go to the audience, which may be nil.
func (w *world) ask(ctx context.Context, audience func(Part) error, candidates ...routing.Candidate) outcome {
	w.t.Helper()
	w.protocol, w.begun, w.proven = nil, nil, nil
	answer, done, err := w.Engine.Generate(ctx, &Plan{
		call:  Call{Call: routing.Call{Task: "answer", DataClass: "internal", Input: 1_000}, Until: w.until},
		route: routing.Route{Candidates: candidates, Rules: "works@3"},
	}, Question{Messages: []Message{{Role: user, Content: "Why?"}}}, audience)
	failure, known := problem.As(err)
	if err != nil && !known {
		w.t.Fatal(err)
	}
	return outcome{answer, done, failure}
}

// ends returns how the calls to the providers ended, by the evidence.
func (w *world) ends() []string {
	ends := make([]string, len(w.proven))
	for index, entry := range w.proven {
		ends[index] = strings.TrimSpace(string(entry.Result) + " " + entry.Reason)
	}
	return ends
}

// words lets a model say something in parts and end with an error, or completely without one.
func words(end func() error, parts ...string) func(context.Context, func(Part) error) error {
	return func(_ context.Context, take func(Part) error) error {
		for _, part := range parts {
			if err := take(Part{Text: part}); err != nil {
				return err
			}
		}
		if end == nil {
			return nil
		}
		return end()
	}
}

func TestAnAnswerIsPutTogether(t *testing.T) {
	w := newWorld(t)
	proposal := ToolCall{ID: "c1", Name: "lookup", Arguments: jsontext.Value(`{"word":"a"}`)}
	w.says["large"] = func(_ context.Context, take func(Part) error) error {
		return errors.Join(take(Part{Text: "Let me "}), take(Part{Text: "see."}), take(Part{}),
			take(Part{ToolCall: &proposal}))
	}
	var heard []Part
	got := w.ask(t.Context(), func(part Part) error {
		heard = append(heard, part)
		return nil
	}, candidate("large", 5))
	if got.failure != nil || got.Message.Role != assistant || got.Message.Content != "Let me see." ||
		len(got.Message.ToolCalls) != 1 || got.FinishReason != "stop" {
		t.Errorf("answer %+v, %v", got.Answer, got.failure)
	}
	// The sign that the model is at work is not for the caller.
	if len(heard) != 3 || heard[2].ToolCall == nil {
		t.Errorf("the caller got %+v", heard)
	}
	expected, err := hashOf(Message{Role: assistant, Content: "Let me see.", ToolCalls: []ToolCall{proposal}})
	if entry := w.proven[0]; err != nil || entry.Output != expected || entry.TokensOut != 10 || entry.Estimated {
		t.Errorf("entry %+v, expected the hash %s, %v", entry, expected, err)
	}
}

// What a model wrote before it broke off is paid. Another model may follow only if the caller has got
// nothing of it.
func TestAnAnswerThatBreaksOff(t *testing.T) {
	w := newWorld(t)
	w.says["large"] = words(func() error { return w.Problems.New("unavailable.provider_failed") }, "You ", "said")
	got := w.ask(t.Context(), nil, candidate("large", 5), candidate("small", 1))
	if got.failure != nil || got.Model != "small" || got.Fallbacks != 1 || got.Message.Content != "" {
		t.Errorf("answer %+v, %v", got.Answer, got.failure)
	}
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large", "reserve 1 for small",
		"begin small", "call small", "commit 1 for small", "prove large:broken small:complete")
	if entry := w.proven[0]; !entry.Estimated || entry.TokensIn != 1_000 || entry.TokensOut != 3 || entry.Output == "" {
		t.Errorf("entry %+v", entry)
	}
	got = w.ask(t.Context(), func(Part) error { return nil }, candidate("large", 5), candidate("small", 1))
	if got.failure == nil || got.failure.Code != "k10.unavailable.answer_broken" ||
		got.failure.First().Code != "k10.unavailable.provider_failed" {
		t.Errorf("ends with %+v", got.failure)
	}
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large", "prove large:broken")
}

func TestAModelMayNotPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		every := func(pause time.Duration, part Part) func(context.Context, func(Part) error) error {
			return func(ctx context.Context, take func(Part) error) error {
				for {
					if err := take(part); err != nil {
						return err
					}
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(pause):
					}
				}
			}
		}
		for _, test := range []struct {
			name     string
			says     func(context.Context, func(Part) error) error
			after    time.Duration
			end      string
			expected string
		}{
			{"it says one word and no more", every(time.Hour, Part{Text: "a"}), 20 * time.Second,
				"broken unavailable.provider_timeout", "k10.unavailable.providers"},
			{"it goes on for too long", every(15*time.Second, Part{Text: "a"}), 2 * time.Minute,
				"stopped unavailable.deadline", "k10.unavailable.deadline"},
			{"it writes a long proposal", every(15*time.Second, Part{}), 2 * time.Minute,
				"stopped unavailable.deadline", "k10.unavailable.deadline"},
		} {
			w.says["large"] = test.says
			began := time.Now()
			got := w.ask(t.Context(), nil, candidate("large", 5))
			if took := time.Since(began); took != test.after || got.failure.Code != test.expected {
				t.Errorf("%s: %v after %s", test.name, got.failure, took)
			}
			if !slices.Equal(w.ends(), []string{test.end}) {
				t.Errorf("%s: evidence %v", test.name, w.ends())
			}
		}
	})
}

func TestTheCallerCanLeaveInTheMiddle(t *testing.T) {
	w := newWorld(t)
	w.says["large"] = words(nil, "You ", "said")
	got := w.ask(t.Context(), func(Part) error { return errors.New("connection closed") }, candidate("large", 5))
	if !errors.Is(got.failure, context.Canceled) || !slices.Equal(w.ends(), []string{"stopped cancelled"}) {
		t.Errorf("ends with %v, evidence %v", got.failure, w.ends())
	}
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large", "prove large:stopped")
}

func TestAnAnswerHasAnEnd(t *testing.T) {
	w := newWorld(t)
	w.says["large"] = words(nil, slices.Repeat([]string{strings.Repeat("a", 1<<20)}, 5)...)
	got := w.ask(t.Context(), nil, candidate("large", 5))
	if got.failure == nil || !slices.Equal(w.ends(), []string{"broken unavailable.provider_failed"}) {
		t.Errorf("ends with %v, evidence %v", got.failure, w.ends())
	}
}
