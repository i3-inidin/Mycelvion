// Tests of which runs others get to know.

package asking_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

func TestTheRunOfAKeptAnswerIsRecorded(t *testing.T) {
	stage := newStage(t)
	if _, err := stage.ask(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(stage.runs) != 1 || stage.runs[0].Run != "r1" || len(stage.runs[0].Read) != 1 ||
		stage.runs[0].Read[0].ID != "p1" {
		t.Errorf("recorded is %+v", stage.runs)
	}
	empty := newStage(t)
	empty.hits = nil
	if _, err := empty.ask(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(empty.runs) != 1 || empty.runs[0].Answer.Outcome != answers.Abstained || len(empty.runs[0].Read) != 0 {
		t.Errorf("without a hit recorded is %+v", empty.runs)
	}
}

func TestTheRunOfAnAnswerThatNobodyGotIsNotRecorded(t *testing.T) {
	for _, part := range []string{"answered", "keep"} {
		stage := newStage(t)
		stage.faults = map[string]error{part: errors.New("down")}
		if _, err := stage.ask(t.Context()); err == nil || len(stage.runs) != 0 {
			t.Errorf("without %s there is %v, and recorded is %+v", part, err, stage.runs)
		}
	}
}
