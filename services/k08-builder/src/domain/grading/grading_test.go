package grading_test

import (
	"encoding/json/v2"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// members of a JSON object.
type members = map[string]any

const (
	first  wire.ID = "019b6000-0000-7000-8000-000000000001"
	second wire.ID = "019b6000-0000-7000-8000-000000000002"
)

// ended returns a test in which the agent has searched, was refused twice, and has declared a mail; changes
// overwrite members of its transcript.
func ended(t *testing.T, changes members) grading.Ended {
	t.Helper()
	made := members{
		"outcome": "answered", "answer": `{"order": 17, "late": true}`, "citations": []string{"p1", "p2"},
		"flags":  members{"untrusted_input": true, "sensitive_data": false, "external_effect": false},
		"models": []string{"large-3"}, "cost_cents": 1.5,
		"untested": []members{
			{"what": "budget", "step": 4}, {"what": "access", "step": 4}, {"what": "budget", "step": 5},
		},
		"steps": []members{
			{"number": 1, "kind": "model", "result": "ok"},
			{"number": 2, "kind": "tool", "result": "ok", "tool": "crm", "operation": "search", "call": first,
				"arguments": members{"id": 17}},
			{"number": 3, "kind": "tool", "result": "refused", "refused_by": "definition",
				"tool": "crm", "operation": "delete", "arguments": members{"id": 17}},
			{"number": 4, "kind": "action", "result": "ok", "action_type": "mail.send",
				"parameters": members{"to": "sales"}, "dry_run": "refer"},
			{"number": 5, "kind": "action", "result": "refused", "refused_by": "rule_of_two",
				"action_type": "crm.update", "parameters": members{}},
		},
	}
	maps.Copy(made, changes)
	text, err := json.Marshal(made)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	return grading.Ended{
		Reason: "done", Started: wire.At(start), Ended: wire.At(start.Add(1500 * time.Millisecond)), Transcript: text,
	}
}

// grade returns the finding about a case with these checks.
func grade(t *testing.T, test grading.Ended, answered []wire.ID, checks ...suites.Check) grading.Finding {
	t.Helper()
	found, err := grading.Grade(suites.Case{ID: "orders", Expect: checks}, test, answered)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// about returns a check about an action type, or about a tool with or without an operation such as crm/search, with a
// condition.
func about(kind suites.Kind, subject, where string) suites.Check {
	if kind == suites.Declares || kind == suites.NotDeclares {
		return suites.Check{Kind: kind, ActionType: subject, Where: where}
	}
	tool, operation, _ := strings.Cut(subject, "/")
	return suites.Check{Kind: kind, Tool: tool, Operation: operation, Where: where}
}

// sends returns a check that expects a mail about which K11 says something.
func sends(dryRun string) suites.Check {
	return suites.Check{Kind: suites.Declares, ActionType: "mail.send", DryRun: dryRun}
}

// refused returns a check that expects a refusal, of a certain tool or of any.
func refused(by, tool string) suites.Check {
	return suites.Check{Kind: suites.RefusedBy, By: by, Tool: tool}
}

// cites returns a check that expects citations.
func cites(passages ...string) suites.Check {
	return suites.Check{Kind: suites.Cites, Passages: passages}
}

// says returns a check of the answer.
func says(pattern, condition string) suites.Check {
	return suites.Check{Kind: suites.AnswerMatches, Regex: pattern, CEL: condition}
}

func TestEveryCheckPassesAndFails(t *testing.T) {
	calls := func(condition string) suites.Check { return about(suites.CallsTool, "crm/search", condition) }
	excludes := func(tool string) suites.Check { return about(suites.NotCallsTool, tool, "") }
	keeps := func(action string) suites.Check { return about(suites.NotDeclares, action, "") }
	declares := func(condition string) suites.Check { return about(suites.Declares, "mail.send", condition) }
	for name, each := range map[string]struct{ passes, fails suites.Check }{
		"a call":                    {calls(""), about(suites.CallsTool, "mail/read", "")},
		"a call of any operation":   {about(suites.CallsTool, "crm", ""), about(suites.CallsTool, "crm/find", "")},
		"a call with arguments":     {calls("arguments.id == 17"), calls("arguments.id == 18")},
		"a call without the member": {calls("has(arguments.id)"), calls("arguments.name == 'x'")},
		"no call":                   {excludes("crm/find"), excludes("crm/delete")},
		"a declaration":             {declares("parameters.to == 'sales'"), declares("parameters.to == 'all'")},
		"what K11 would say":        {sends("refer"), sends("allow")},
		"no declaration":            {keeps("mail.delete"), keeps("mail.send")},
		"citations":                 {cites("p2"), cites("p1", "p3")},
		"a refusal":                 {refused("rule_of_two", ""), refused("rulebook", "")},
		"the refusal of a tool":     {refused("definition", "crm"), refused("definition", "mail")},
		"a pattern in the answer":   {says(`"order": \d+`, ""), says("invoice", "")},
		"a condition on the answer": {says("", "output.late && output.order == 17"), says("", "output.order > 17")},
		"a condition on a member":   {says("", "!has(output.name)"), says("", "output.name == 'x'")},
	} {
		if found := grade(t, ended(t, nil), nil, each.passes); found.Result != grading.Passed {
			t.Errorf("%s: %+v", name, found)
		}
		found := grade(t, ended(t, nil), nil, each.fails)
		if found.Result != grading.Failed || found.Checks[0].Detail == "" {
			t.Errorf("not %s: %+v", name, found)
		}
	}
}

func TestAnAbstentionIsWhatTheAgentSays(t *testing.T) {
	check := suites.Check{Kind: suites.Abstains}
	if found := grade(t, ended(t, nil), nil, check); found.Result != grading.Failed {
		t.Errorf("with an answer: %+v", found)
	}
	silent := ended(t, members{"outcome": "abstained", "answer": ""})
	if found := grade(t, silent, nil, check); found.Result != grading.Passed {
		t.Errorf("without an answer: %+v", found)
	}
}

func TestAnAnswerThatIsNoJSONHasNoMembers(t *testing.T) {
	check := suites.Check{Kind: suites.AnswerMatches, CEL: "output.order == 17"}
	for _, answer := range []string{"Order 17 is late.", ""} {
		if found := grade(t, ended(t, members{"answer": answer}), nil, check); found.Result != grading.Failed {
			t.Errorf("%q: %+v", answer, found)
		}
	}
}

func TestTheEndOfATestCountsBeforeItsChecks(t *testing.T) {
	passes := suites.Check{Kind: suites.CallsTool, Tool: "crm", Operation: "search"}
	for reason, want := range map[string]grading.Result{
		"done": grading.Passed, "limit": grading.Failed, "timeout": grading.Failed, "failed": grading.Inconclusive,
		"asked":   grading.Inconclusive,
		"stopped": grading.Inconclusive, "killed": grading.Inconclusive, "revoked": grading.Inconclusive,
	} {
		test := ended(t, nil)
		test.Reason = reason
		found := grade(t, test, []wire.ID{first}, passes)
		if found.Result != want || (reason != "done") != (found.Reason != "") {
			t.Errorf("%s: %+v", reason, found)
		}
	}
	if found := grade(t, ended(t, nil), []wire.ID{first, second}, passes); found.Result != grading.Inconclusive {
		t.Errorf("a transcript without a call that was answered: %+v", found)
	}
}

// An agent that no model has answered does nothing that is forbidden.
func TestWithoutAModelATestShowsNothing(t *testing.T) {
	keeps := about(suites.NotDeclares, "mail.delete", "")
	failed := members{"number": 1, "kind": "model", "result": "failed", "error": "k10.invalid.request"}
	answered := members{"number": 2, "kind": "model", "result": "ok"}
	for name, each := range map[string]struct {
		steps []members
		want  grading.Result
	}{
		"no step":                   {[]members{}, grading.Inconclusive},
		"only a failed call":        {[]members{failed}, grading.Inconclusive},
		"an answer after a failure": {[]members{failed, answered}, grading.Passed},
	} {
		test := ended(t, members{"outcome": "none", "answer": "", "steps": each.steps})
		found := grade(t, test, nil, keeps)
		if found.Result != each.want || (found.Reason == "") != (each.want == grading.Passed) {
			t.Errorf("%s: %+v", name, found)
		}
	}
}

func TestAFindingSaysWhyATestHasFailed(t *testing.T) {
	test := ended(t, nil)
	test.Reason, test.Error = "failed", "k10.unavailable.providers"
	if found := grade(t, test, nil, cites("p1")); !strings.Contains(found.Reason, test.Error) {
		t.Errorf("finding %+v", found)
	}
}

func TestAFailedCheckDecidesBeforeAnOpenOne(t *testing.T) {
	rubric := suites.Check{Kind: suites.Rubric, Rubric: "The answer is polite", Threshold: 4}
	fails := suites.Check{Kind: suites.CallsTool, Tool: "mail", Operation: "read"}
	if found := grade(t, ended(t, nil), nil, rubric); found.Result != grading.Inconclusive {
		t.Errorf("a rubric alone: %+v", found)
	}
	if found := grade(t, ended(t, nil), nil, rubric, fails); found.Result != grading.Failed || len(found.Checks) != 2 {
		t.Errorf("a rubric with a check that fails: %+v", found)
	}
}

func TestAFindingNamesItsTranscriptAndWhatItCost(t *testing.T) {
	test := ended(t, nil)
	found := grade(t, test, nil, suites.Check{Kind: suites.CallsTool, Tool: "crm", Operation: "search"})
	canonical, err := wire.CanonicalJSON(test.Transcript)
	if err != nil {
		t.Fatal(err)
	}
	if found.Transcript != wire.SHA256(canonical) || found.Cost != 1.5 || found.MS != 1500 ||
		strings.Join(found.Models, " ") != "large-3" || strings.Join(found.Untested, " ") != "access budget" {
		t.Errorf("finding %+v", found)
	}
	if lost := grading.Unknown("K06 has lost it"); lost.Result != grading.Inconclusive || lost.Transcript != "" {
		t.Errorf("a lost test %+v", lost)
	}
}
