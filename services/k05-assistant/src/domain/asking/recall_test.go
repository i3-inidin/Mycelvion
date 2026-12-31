// Tests of what the preferences of a person do for an answer.

package asking_test

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
)

// request returns the last message of an order.
func request(t *testing.T, order models.Order) string {
	t.Helper()
	text, err := json.Marshal(order.Request)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// Nobody has given the words of a person a data class, so the one who sees them has to be fit for text without
// a label. What the conversation keeps does not have them.
func TestAnAnswerFollowsPreferences(t *testing.T) {
	stage := newStage(t)
	stage.wishes = []preferences.Preference{{ID: "e1", Text: "Be brief."}, {ID: "e2", Text: "No tables."}}
	answer, err := stage.ask(t.Context())
	if err != nil || answer.Memory != answers.Applied {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	draft := stage.orders[1]
	if !strings.Contains(request(t, draft), `"preferences":["Be brief.","No tables."]`) ||
		draft.Class != "confidential" {
		t.Errorf("the draft is ordered with %+v", draft)
	}
	used := []wire.ID{"e1", "e2"}
	if turn := stage.kept[0]; turn.Class != "internal" || !slices.Equal(turn.Preferences, used) {
		t.Errorf("kept is %+v", turn)
	}
	if proven, _ := stage.ended(); !slices.Equal(proven.Preferences, used) {
		t.Errorf("the chain gets %q", proven.Preferences)
	}
}

func TestAnAnswerDoesNotNeedPreferences(t *testing.T) {
	refused := errors.New("refused")
	for name, prepare := range map[string]func(*stage){
		"the memory refuses":   func(s *stage) { s.faults["recall"] = refused },
		"the memory is silent": func(s *stage) { s.holds = "recall" },
	} {
		stage := newStage(t)
		stage.wishes = []preferences.Preference{{ID: "e1", Text: "Be brief."}}
		prepare(stage)
		answer, err := stage.ask(t.Context())
		if err != nil || answer.Outcome != answers.Answered || answer.Memory != answers.Unread {
			t.Errorf("%s: the answer is %+v, %v", name, answer, err)
		}
		if strings.Contains(request(t, stage.orders[1]), "preferences") {
			t.Errorf("%s: the draft is ordered with %s", name, request(t, stage.orders[1]))
		}
		if _, reported := stage.ended(); reported.Unread == nil || reported.Cause != nil ||
			reported.Preferences != nil {
			t.Errorf("%s: reported is %+v", name, reported)
		}
	}
}
