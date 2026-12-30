// Tests of kept answers: how often is asked, on whose account, and when an answer is over. The clock
// is that of the test.

package answers_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/answers"
)

const (
	// slow is how long a question takes, and age how long its answer is good, both from its beginning.
	slow = 2 * time.Second
	age  = 10 * time.Second
)

// other is the component that is asked. It counts the questions and answers with their number.
type other struct {
	mu      sync.Mutex
	asked   []string
	calls   []callctx.Call
	failure error
	age     time.Duration
}

// ask is an answers.Ask.
func (o *other) ask(ctx context.Context, about string) (int, time.Duration, error) {
	o.mu.Lock()
	call, _ := callctx.From(ctx)
	o.asked, o.calls = append(o.asked, about), append(o.calls, call)
	number, failure, age := len(o.asked), o.failure, o.age
	o.mu.Unlock()
	time.Sleep(slow)
	return number, age, failure
}

// fail lets every question fail from now on; nil ends that.
func (o *other) fail(failure error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.failure = failure
}

// expect compares what was asked with a list of words.
func (o *other) expect(t *testing.T, questions string) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if got := strings.Join(o.asked, " "); got != questions {
		t.Errorf("asked about %q, expected %q", got, questions)
	}
}

// keep returns the memory of answers that are good for age.
func keep(most int) (*other, *answers.Kept[string, int]) {
	asked := &other{age: age}
	return asked, answers.Keep(most, problem.Shared("k05"), asked.ask)
}

// expect asks and compares the answer.
func expect(t *testing.T, kept *answers.Kept[string, int], about string, number int) {
	t.Helper()
	if got, err := kept.Of(t.Context(), about); err != nil || got != number {
		t.Errorf("about %s: %d, %v; expected %d", about, got, err, number)
	}
}

func TestCallsAtTheSameTimeAskOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, kept := keep(10)
		call := callctx.NewCall("answer-question")
		call.Token, call.Deadline = &callctx.Token{}, time.Now().Add(time.Hour)
		ctx, cancel := callctx.With(t.Context(), call)
		defer cancel()
		var all sync.WaitGroup
		for range 5 {
			all.Go(func() {
				if got, err := kept.Of(ctx, "a"); err != nil || got != 1 {
					t.Errorf("%d, %v", got, err)
				}
			})
		}
		all.Wait()
		asked.expect(t, "a")
		own := asked.calls[0]
		if own.Token != nil || !own.Deadline.IsZero() || own.Run != call.Run || own.Purpose != call.Purpose {
			t.Errorf("asked with %+v", own)
		}
	})
}

func TestAnAnswerIsOverWhenTheOtherSideSaysSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, kept := keep(10)
		expect(t, kept, "a", 1)
		time.Sleep(age - slow - time.Millisecond)
		expect(t, kept, "a", 1)
		time.Sleep(time.Millisecond)
		expect(t, kept, "a", 2)

		asked.age = 0
		expect(t, kept, "b", 3)
		expect(t, kept, "b", 4)
		asked.expect(t, "a a b b")
	})
}

func TestAFailureIsNotKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, kept := keep(10)
		failure := errors.New("no answer")
		asked.fail(failure)
		if _, err := kept.Of(t.Context(), "a"); !errors.Is(err, failure) {
			t.Errorf("the failure became %v", err)
		}
		asked.fail(nil)
		expect(t, kept, "a", 2)
		expect(t, kept, "a", 2)
	})
}

func TestWhatHasChangedIsAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, kept := keep(10)
		expect(t, kept, "a", 1)
		expect(t, kept, "b", 2)
		early := make(chan int)
		go func() {
			got, _ := kept.Of(t.Context(), "c")
			early <- got
		}()
		synctest.Wait()
		// The change comes while the question about c is under way: its answer may be the old one.
		kept.Forget(func(about string) bool { return about != "b" })
		expect(t, kept, "c", 4)
		if got := <-early; got != 3 {
			t.Errorf("who asked before the change got %d", got)
		}
		expect(t, kept, "a", 5)
		expect(t, kept, "b", 2)
		expect(t, kept, "c", 4)
		asked.expect(t, "a b c c a")
	})
}

func TestACallThatEndsLeavesTheAnswerToOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, kept := keep(10)
		ctx, cancel := context.WithTimeout(t.Context(), slow/2)
		defer cancel()
		_, err := kept.Of(ctx, "a")
		if known, found := problem.As(err); !found || known.Code != "k05.unavailable.deadline" {
			t.Errorf("a call without time got %v", err)
		}
		expect(t, kept, "a", 1)
	})
}

func TestTheMemoryIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, kept := keep(2)
		expect(t, kept, "a", 1)
		expect(t, kept, "b", 2)
		expect(t, kept, "c", 3) // nothing is over yet, so all others go
		expect(t, kept, "a", 4)
		time.Sleep(age)
		expect(t, kept, "d", 5)
		asked.expect(t, "a b c a d")
	})
}

func TestMaxAge(t *testing.T) {
	for text, expected := range map[string]time.Duration{
		"":                        0,
		"max-age=10":              10 * time.Second,
		"private, max-age=5":      5 * time.Second,
		"no-store":                0,
		"max-age=-1":              0,
		"max-age=soon":            0,
		"max-age=999999999999999": 0,
	} {
		if got := answers.MaxAge(http.Header{"Cache-Control": {text}}); got != expected {
			t.Errorf("%q: %s", text, got)
		}
	}
}
