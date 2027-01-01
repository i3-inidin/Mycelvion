package task_test

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/task"
)

// planned is the action as the definition gives it, with parameters that are not in the normal form.
var planned = definition.Planned{
	ActionType: "order.create", Tool: "shop-gateway", Target: "shop:orders",
	Parameters: jsontext.Value(`{"count": 3.0}`),
}

// said is the answer of K11 with a result.
func said(result task.Verdict) task.Answer {
	return task.Answer{
		Result: result, Complete: true, Parameters: jsontext.Value(`{"count":3}`), Hash: normalised,
	}
}

func TestAPersonSeesWhatK11HasAnswered(t *testing.T) {
	expected := bind(t, open(t), sight())
	for _, result := range []task.Verdict{task.Allow, task.Refer} {
		preview, err := task.Previewed(planned, "2.1.0", said(result))
		if err != nil {
			t.Fatal(err)
		}
		if preview.Result != result || preview.Tool != "shop-gateway@2.1.0" ||
			string(preview.Parameters) != `{"count":3}` {
			t.Errorf("%s: %+v", result, preview)
		}
		seen := sight()
		seen.Preview = preview
		if bound := bind(t, open(t), seen); bound != expected {
			t.Errorf("%s: the binding is %s, and what K11 would decide is no part of it", result, bound)
		}
	}
}

func TestAPersonLearnsWhatK11CouldNotCheck(t *testing.T) {
	expected := bind(t, open(t), sight())
	for unchecked, result := range map[task.Gap]task.Verdict{
		"": task.Allow, task.Autonomy: task.Refer, task.Access: task.Allow, task.Time: task.Allow,
		task.DataClass: task.Refer,
	} {
		answer := said(result)
		if unchecked != "" {
			answer.Unchecked = []task.Gap{unchecked}
		}
		preview, err := task.Previewed(planned, "2.1.0", answer)
		if err != nil {
			t.Fatal(err)
		}
		if preview.Unchecked == nil || !slices.Equal(preview.Unchecked, answer.Unchecked) {
			t.Errorf("K11 could not check %q, and the person sees %#v", unchecked, preview.Unchecked)
		}
		seen := sight()
		seen.Preview = preview
		if bound := bind(t, open(t), seen); bound != expected {
			t.Errorf("%q: the binding is %s, and what is unchecked is no part of it", unchecked, bound)
		}
	}
}

func TestNobodyDecidesAboutADeniedAction(t *testing.T) {
	byRule := said(task.Deny)
	byRule.Denial = task.Denial{Step: "rulebook", Rules: []string{"orders@1"}}
	byRule.Unchecked = []task.Gap{task.Autonomy}
	for name, answer := range map[string]task.Answer{
		"by a rule":         byRule,
		"by the validation": {Result: task.Deny, Denial: task.Denial{Step: "validation", Reason: "tool_not_admitted"}},
	} {
		preview, err := task.Previewed(planned, "2.1.0", answer)
		var denied *task.Denied
		if !errors.As(err, &denied) || !reflect.DeepEqual(denied.Denial, answer.Denial) {
			t.Errorf("denied %s: the error does not keep why: %+v", name, denied)
		}
		if strings.Contains(err.Error(), answer.Step) || strings.Contains(err.Error(), "tool_not_admitted") {
			t.Errorf("denied %s: everybody reads why: %v", name, err)
		}
		var refused *refusal.Refusal
		if preview != nil || !errors.As(err, &refused) || refused.Reason != refusal.ActionDenied {
			t.Errorf("denied %s: %+v, %v", name, preview, err)
		}
	}
}

func TestAnAnswerWithAGapIsNoPreview(t *testing.T) {
	for name, change := range map[string]func(answer *task.Answer){
		"no result":         func(answer *task.Answer) { answer.Result = "" },
		"an unknown result": func(answer *task.Answer) { answer.Result = "perhaps" },
		"not complete":      func(answer *task.Answer) { answer.Complete = false },
		"no parameters":     func(answer *task.Answer) { answer.Parameters = nil },
		"no hash":           func(answer *task.Answer) { answer.Hash = "" },
		"an unknown gap":    func(answer *task.Answer) { answer.Unchecked = []task.Gap{task.Time, "weather"} },
	} {
		answer := said(task.Allow)
		change(&answer)
		if preview, err := task.Previewed(planned, "2.1.0", answer); err == nil {
			t.Errorf("%s: %+v", name, preview)
		}
	}
	if preview, err := task.Previewed(planned, "", said(task.Allow)); err == nil {
		t.Errorf("no version of the tool: %+v", preview)
	}
}
