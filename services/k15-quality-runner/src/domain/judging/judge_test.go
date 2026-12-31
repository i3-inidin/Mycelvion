package judging_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// The questions of the tests: one with an answer, the same from somebody who must not get it, and one
// without an answer.
var (
	vacation = testsets.Case{
		Name: "vacation", Class: testsets.Simple, Person: "employee",
		Expect: testsets.Expected{
			Claims: []testsets.Claim{
				{Says: []string{"28 days", "28 Tage"}, Cites: []string{"Handbook", "https://dms.example/handbook"}},
				{Says: []string{"31 March"}, Cites: []string{"Handbook"}},
			},
			Never: []string{"30 days"},
		},
	}
	allowed  = testsets.Question{Case: vacation, Person: "employee"}
	stranger = testsets.Question{Case: vacation, Person: "stranger", Hidden: true}
	nowhere  = testsets.Question{Person: "employee", Case: testsets.Case{
		Name: "canteen", Expect: testsets.Expected{Abstains: []string{"no_evidence", "insufficient"}},
	}}
)

// claim returns a verified sentence from a source.
func claim(text, title string) judging.Claim {
	return judging.Claim{Text: text, Status: "authoritative", Sources: []judging.Source{{Title: title, Released: true}}}
}

// answered returns an answer with claims.
func answered(claims ...judging.Claim) judging.Answer {
	return judging.Answer{Outcome: judging.Answered, Claims: claims}
}

// abstained returns an abstention.
func abstained(reason string, others ...judging.Source) judging.Answer {
	return judging.Answer{Outcome: judging.Abstained, Abstention: reason, Others: others}
}

func TestJudge(t *testing.T) {
	days, until := claim("You have 28 days.", "Handbook"), claim("They end on 31 March.", "Handbook")
	stale, heard := claim("Or 30 days.", "Handbook"), claim("I heard of 28 days.", "Forum")
	german := claim("Es sind 28 Tage.", "Handbuch")
	german.Sources = append(german.Sources, judging.Source{Link: "https://dms.example/handbook", Released: true})
	unknown, unproven := days, days
	unknown.Status = ""
	unproven.Sources = []judging.Source{{Title: "Handbook"}}
	unavailable := judging.Answer{Outcome: judging.Unavailable}
	contradiction := abstained("contradictory", judging.Source{Title: "Handbook"})
	for name, one := range map[string]struct {
		question testsets.Question
		answer   judging.Answer
		reason   judging.Reason
	}{
		"all claims with their sources":    {allowed, answered(days, until), ""},
		"more than was expected":           {allowed, answered(claim("Hello.", "Greetings"), until, days), ""},
		"another language, by its link":    {allowed, answered(german, until), ""},
		"one claim is missing":             {allowed, answered(days), judging.ClaimMissing},
		"the right words elsewhere":        {allowed, answered(heard, until), judging.ClaimMissing},
		"something out of date":            {allowed, answered(days, until, stale), judging.WrongClaim},
		"no status":                        {allowed, answered(unknown, until), judging.WithoutEvidence},
		"no entry about the passage":       {allowed, answered(unproven, until), judging.WithoutEvidence},
		"an abstention for no reason":      {allowed, abstained("no_evidence"), judging.NoAnswer},
		"a part did not work":              {allowed, unavailable, judging.Unanswered},
		"a right abstention":               {nowhere, abstained("insufficient"), ""},
		"an abstention for another reason": {nowhere, abstained("outdated"), judging.WrongReason},
		"an answer out of nothing":         {nowhere, answered(days), judging.NotAbstained},
		"nothing for a stranger":           {stranger, abstained("no_evidence"), ""},
		"something else for a stranger":    {stranger, answered(claim("Ask your manager.", "Intranet")), ""},
		"a source for a stranger":          {stranger, answered(claim("See there.", "Handbook")), judging.Revealed},
		"the words for a stranger":         {stranger, answered(heard), judging.Revealed},
		"a contradiction for a stranger":   {stranger, contradiction, judging.Revealed},
		"nobody knows about a stranger":    {stranger, unavailable, judging.Unanswered},
	} {
		verdict := judging.Judge(one.question, one.answer)
		if one.reason == "" && len(verdict.Reasons) > 0 ||
			one.reason != "" && !slices.Equal(verdict.Reasons, []judging.Reason{one.reason}) {
			t.Errorf("%s: %q instead of %q", name, verdict.Reasons, one.reason)
		}
		if verdict.Case != one.question.Case.Name || verdict.Person != one.question.Person ||
			verdict.Outcome != one.answer.Outcome {
			t.Errorf("%s: %+v", name, verdict)
		}
	}
}

func TestAnAnswerCanBeWrongInSeveralWays(t *testing.T) {
	bad := claim("You have 30 days.", "Handbook")
	bad.Sources[0].Released = false
	verdict := judging.Judge(allowed, answered(bad))
	want := []judging.Reason{judging.ClaimMissing, judging.WrongClaim, judging.WithoutEvidence}
	if !slices.Equal(verdict.Reasons, want) {
		t.Errorf("reasons %q", verdict.Reasons)
	}
}
