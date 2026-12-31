// Tests of what a person wants to be remembered.

package asking_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
)

// wishing has a question that says what is to be remembered.
func wishing(t *testing.T) *stage {
	stage := newStage(t)
	stage.question.Text = "Who? And from now on be brief."
	stage.plan = strings.Replace(aPlan, "[]", `["be brief"]`, 1)
	return stage
}

func TestAWishIsStoredAndCountsAtOnce(t *testing.T) {
	stage := wishing(t)
	stage.wishes = []preferences.Preference{{ID: "e1", Text: "No tables."}}
	answer, err := stage.ask(t.Context())
	want := []answers.Remembered{{Text: "be brief", State: answers.Stored, Entry: "e9"}}
	if err != nil || answer.Outcome != answers.Answered || !slices.Equal(answer.Remembered, want) {
		t.Fatalf("the answer is %+v, %v", answer, err)
	}
	if !slices.Equal(stage.stored, []string{string(answer.ID) + ".0 be brief"}) {
		t.Errorf("the memory gets %q", stage.stored)
	}
	if draft := request(t, stage.orders[1]); !strings.Contains(draft, `"preferences":["be brief","No tables."]`) {
		t.Errorf("the draft is ordered with %s", draft)
	}
	if turn := stage.kept[0]; !slices.Equal(turn.Answer.Remembered, want) ||
		!slices.Equal(turn.Preferences, []wire.ID{"e1"}) {
		t.Errorf("kept is %+v", turn)
	}
}

// The words of the question have a data class, those of the memory do not.
func TestAWishDoesNotChangeTheClass(t *testing.T) {
	stage := wishing(t)
	if _, err := stage.ask(t.Context()); err != nil || stage.orders[1].Class != "internal" {
		t.Errorf("the draft has the class %q, %v", stage.orders[1].Class, err)
	}
}

func TestAWishNeedsNoQuestion(t *testing.T) {
	stage := wishing(t)
	stage.plan = strings.Replace(stage.plan, `["train rules"]`, "[]", 1)
	answer, err := stage.ask(t.Context())
	if err != nil || answer.Outcome != answers.Abstained || answer.Abstention != answers.NoQuestion ||
		len(answer.Remembered) != 1 || answer.Remembered[0].State != answers.Stored {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	if len(stage.orders) != 1 || !slices.Equal(stage.heard, []string{"planning"}) || len(stage.kept) != 1 {
		t.Errorf("%d orders, heard %q, %d turns", len(stage.orders), stage.heard, len(stage.kept))
	}
}

// Nobody has to find out by themself that the assistant does not remember something.
func TestAnAnswerSaysWhatCameOfAWish(t *testing.T) {
	down := errors.New("down")
	for name, each := range map[string]struct {
		prepare func(*stage)
		want    answers.Remembered
		// calls is how often the memory was asked to store something, and lost why it did not.
		calls int
		lost  error
	}{
		"the memory is full": {
			func(s *stage) { s.faults["store"] = preferences.ErrFull },
			answers.Remembered{Text: "be brief", State: answers.Full}, 1, nil,
		},
		"the memory is down": {
			func(s *stage) { s.faults["store"] = down },
			answers.Remembered{Text: "be brief", State: answers.Failed}, 1, down,
		},
		"the memory has it": {
			func(s *stage) { s.wishes = []preferences.Preference{{ID: "e1", Text: "Be brief"}} },
			answers.Remembered{Text: "be brief", State: answers.Stored, Entry: "e1"}, 0, nil,
		},
		"somebody asks for the person": {
			func(s *stage) { s.question.Direct = false },
			answers.Remembered{Text: "be brief", State: answers.NotHere}, 0, nil,
		},
		"a channel of programs": {
			func(s *stage) { s.channel = "mcp" },
			answers.Remembered{Text: "be brief", State: answers.NotHere}, 0, nil,
		},
		"an unknown channel": {
			func(s *stage) { s.channel = "" },
			answers.Remembered{Text: "be brief", State: answers.NotHere}, 0, nil,
		},
		"other words": {
			func(s *stage) { s.question.Text = "Who?" }, answers.Remembered{State: answers.Unclear}, 0, nil,
		},
	} {
		stage := wishing(t)
		each.prepare(stage)
		answer, err := stage.ask(t.Context())
		if err != nil || answer.Outcome != answers.Answered ||
			!slices.Equal(answer.Remembered, []answers.Remembered{each.want}) || len(stage.stored) != each.calls {
			t.Errorf("%s: the answer is %+v, %v, stored %q", name, answer, err, stage.stored)
		}
		if _, reported := stage.ended(); !errors.Is(errors.Join(reported.Unstored...), each.lost) {
			t.Errorf("%s: reported is %v", name, reported.Unstored)
		}
	}
}

func TestAnAnswerDoesNotWaitLongForASilentMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := wishing(t)
		stage.holds = "store"
		begun := time.Now()
		answer, err := stage.ask(t.Context())
		if err != nil || answer.Outcome != answers.Answered || answer.Remembered[0].State != answers.Failed {
			t.Errorf("the answer is %+v, %v", answer, err)
		}
		if waited := time.Since(begun); waited != 5*time.Second {
			t.Errorf("it took %s", waited)
		}
	})
}
