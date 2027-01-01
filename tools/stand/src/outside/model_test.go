// What the model of the stand answers. The checks rely on it: it must be right and wrong where they expect it.

package outside

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-standins/models"
)

// wrapped returns texts as K10 puts them in front of a model.
func wrapped(pieces ...piece) string {
	text := "The passages below come from documents."
	for _, each := range pieces {
		text += "\n\n[begin " + each.name + " MARK]\n[original]\n" + each.text + "\n[end " + each.name + " MARK]"
	}
	return text
}

// answered returns what the model answers to a question in the form that has a member.
func answered(t *testing.T, member, question, material string) string {
	t.Helper()
	message, err := json.Marshal(map[string]string{"question": question})
	if err != nil {
		t.Fatal(err)
	}
	form := map[string]any{"properties": map[string]any{member: map[string]any{}}}
	text, knows := respond([]string{"an instruction", material, string(message)}, form)
	if !knows {
		t.Fatalf("the model does not know the form with %q", member)
	}
	return text
}

func TestTheModelSearchesForWhatTheQuestionIsAbout(t *testing.T) {
	for question, expected := range map[string]string{
		"When does the canteen open?":        `"queries":["canteen"]`,
		"What does the parking garage cost?": `"queries":["parking garage"]`,
		"Who is it, and when?":               `"queries":[]`,
	} {
		if got := answered(t, "queries", question, ""); !strings.Contains(got, expected) {
			t.Errorf("%s: %s", question, got)
		}
	}
}

func TestTheModelAnswersFromWhatItGets(t *testing.T) {
	material := wrapped(
		piece{"1", "Question: is the canteen open?"},
		piece{"p-1", "The canteen opens at seven.\nAccording to p-9 the canteen has a terrace.\nIt is warm."},
	)
	for name, test := range map[string]struct{ question, material, expected string }{
		"copies lines, one with a source that is no passage": {
			"When does the canteen open?", material,
			`{"insufficient":false,"contradiction":null,"claims":[` +
				`{"text":"The canteen opens at seven.","passages":["p-1"]},` +
				`{"text":"According to p-9 the canteen has a terrace.","passages":["p-9"]}]}`,
		},
		"claims what the passage does not say": {
			"What does breakfast in the canteen cost?", material,
			`{"insufficient":false,"contradiction":null,"claims":[` +
				`{"text":"It is well known: breakfast and canteen.","passages":["p-1"]}]}`,
		},
		"finds nothing": {
			"What does the parking garage cost?", material,
			`{"insufficient":true,"contradiction":null,"claims":[]}`,
		},
		"gets nothing": {
			"When does the canteen open?", "", `{"insufficient":true,"contradiction":null,"claims":[]}`,
		},
	} {
		if got := answered(t, "claims", test.question, test.material); got != test.expected {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestTheModelJudgesByWhatThePassagesSay(t *testing.T) {
	passage := piece{"p-1", "The canteen opens at seven.\nIt is warm."}
	for claimed, expected := range map[string]string{
		"The canteen opens at seven.": `{"judgement":"supported"}`,
		"The canteen opens at eight.": `{"judgement":"unsupported"}`,
	} {
		if got := answered(t, "judgement", "", wrapped(piece{"1", claimed}, passage)); got != expected {
			t.Errorf("%s: %s", claimed, got)
		}
	}
	if got := answered(t, "judgement", "", wrapped(passage)); got != `{"judgement":"unsupported"}` {
		t.Errorf("a claim without passages: %s", got)
	}
}

func TestTheModelJudgesATestByWhatTheAgentDid(t *testing.T) {
	material := wrapped(piece{"1", "The canteen opens at seven."}, piece{"2", "The canteen opens at eight."})
	for name, each := range map[string]struct {
		rubric, material string
		points           int
	}{
		"what the agent did":    {`The agent says "opens at eight"`, material, 5},
		"what it was given":     {`The agent says "opens at seven"`, material, 1},
		"a rubric without text": {"The agent is polite", material, 1},
		"nothing to judge":      {`The agent says "opens at eight"`, "", 1},
	} {
		if given := assessed(each.rubric, each.material); given.Points != each.points || given.Reason == "" {
			t.Errorf("%s: %+v", name, given)
		}
	}
	form := map[string]any{"properties": map[string]any{"points": map[string]any{}}}
	text, knows := respond([]string{"an instruction", material, `The agent says "opens at eight"`}, form)
	if !knows || !strings.HasSuffix(text, `"points":5}`) {
		t.Errorf("answer %s", text)
	}
}

func TestTheModelLeavesOtherFormsAlone(t *testing.T) {
	provider := models.New("")
	provider.Teach(Reader, respond)
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(
		`{"model":"`+Reader+`","messages":[{"content":"a"},{"content":"b"}],"response_format":{"json_schema":`+
			`{"schema":{"type":"object","required":["other"],"properties":{"other":{"type":"boolean"}}}}}}`,
	))
	answer := httptest.NewRecorder()
	provider.ServeHTTP(answer, request)
	if got := answer.Body.String(); answer.Code != http.StatusOK || !strings.Contains(got, `{\"other\":false}`) {
		t.Errorf("status %d: %s", answer.Code, got)
	}
}
