package conversations_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

// turn returns a question with claims.
func turn(question string, claims ...string) conversations.Turn {
	made := conversations.Turn{Answer: answers.Answer{Question: question}}
	for _, text := range claims {
		made.Answer.Claims = append(made.Answer.Claims, answers.Claim{Text: text})
	}
	return made
}

func TestTheHistoryShowsQuestionsAndAnswers(t *testing.T) {
	turns := []conversations.Turn{turn("Where?", "In Tallinn.", "On weekdays."), turn("And when?")}
	want := "Question: Where?\nAnswer:\n- In Tallinn.\n- On weekdays.|Question: And when?\nAnswer: none"
	if found := strings.Join(conversations.History(turns), "|"); found != want {
		t.Errorf("the history is %q", found)
	}
}

func TestALongHistoryLosesItsBeginning(t *testing.T) {
	long := strings.Repeat("ö", 10_000)
	texts := conversations.History([]conversations.Turn{turn("1?", long), turn("2?", long), turn("3?", long)})
	if len(texts) != 2 || !strings.HasPrefix(texts[0], "Question: 2?") || !strings.HasPrefix(texts[1], "Question: 3?") {
		t.Errorf("%d turns are left", len(texts))
	}
	texts = conversations.History([]conversations.Turn{turn("1?"), turn("2?", long, long, long)})
	if len(texts) != 1 || utf8.RuneCountInString(texts[0]) != 24_000 || !strings.HasPrefix(texts[0], "Question: 2?") {
		t.Errorf("of the last turn %d characters are left", utf8.RuneCountInString(texts[0]))
	}
}
