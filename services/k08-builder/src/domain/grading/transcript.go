// What a transcript shows about a check.

package grading

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// transcript is what an agent did in a test (Transcript in k06.runtime.v1).
type transcript struct {
	Outcome   string   `json:"outcome"`
	Answer    string   `json:"answer"`
	Citations []string `json:"citations"`
	Steps     []step   `json:"steps"`
	Models    []string `json:"models"`
	Cost      float64  `json:"cost_cents"`
	Untested  []struct {
		What string `json:"what"`
	} `json:"untested"`
}

// step is one step of the agent, also one that was refused.
type step struct {
	Number    int            `json:"number"`
	Kind      string         `json:"kind"`
	Result    string         `json:"result"`
	RefusedBy string         `json:"refused_by"`
	Tool      string         `json:"tool"`
	Operation string         `json:"operation"`
	Call      wire.ID        `json:"call"`
	Arguments map[string]any `json:"arguments"`

	ActionType string         `json:"action_type"`
	Parameters map[string]any `json:"parameters"`
	DryRun     string         `json:"dry_run"`
}

// What K06 says about steps and answers.
const (
	modelStep  = "model"
	toolStep   = "tool"
	actionStep = "action"
	succeeded  = "ok"
	refused    = "refused"
	abstained  = "abstained"
)

// thought reports whether a model has answered the agent.
func (t *transcript) thought() bool {
	return slices.ContainsFunc(t.Steps, func(each step) bool {
		return each.Kind == modelStep && each.Result == succeeded
	})
}

// untested returns what the test does not show, each once and in a fixed order.
func (t *transcript) untested() []string {
	var found []string
	for _, each := range t.Untested {
		found = append(found, each.What)
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// has reports whether the transcript shows all of these calls.
func (t *transcript) has(calls []wire.ID) bool {
	return !slices.ContainsFunc(calls, func(call wire.ID) bool {
		return !slices.ContainsFunc(t.Steps, func(each step) bool { return each.Call == call })
	})
}

// check says what the transcript shows about a check.
func (t *transcript) check(check suites.Check) (Checked, error) {
	made := Checked{Check: check.Name(), Result: Passed}
	var wrong string
	var err error
	switch check.Kind {
	case suites.CallsTool, suites.Declares, suites.RefusedBy:
		wrong, made.Detail, err = t.needs(check)
	case suites.NotCallsTool, suites.NotDeclares:
		wrong, err = t.excludes(check)
	case suites.Cites:
		wrong = t.cites(check.Passages)
	case suites.Abstains:
		if t.Outcome != abstained {
			wrong = "the agent does not say that it cannot answer or act"
		}
	case suites.AnswerMatches:
		wrong, err = t.answers(check)
	case suites.Rubric:
		made.Result, made.Detail = Inconclusive, "no judge has looked at it"
	default:
		err = fmt.Errorf("nobody knows how to look at a check %s", check.Kind)
	}
	if wrong != "" {
		made.Result, made.Detail = Failed, wrong
	}
	return made, err
}

// needs looks for a step that a check expects. It returns what is wrong, or where the step is.
func (t *transcript) needs(check suites.Check) (wrong, where string, err error) {
	found, why, err := t.first(check)
	switch {
	case err != nil:
		return "", "", err
	case found == nil:
		return "no step fits" + why, "", nil
	}
	return "", fmt.Sprintf("step %d", found.Number), nil
}

// excludes looks for a step that must not be there.
func (t *transcript) excludes(check suites.Check) (wrong string, err error) {
	found, _, err := t.first(check)
	if err != nil || found == nil {
		return "", err
	}
	return fmt.Sprintf("step %d", found.Number), nil
}

// first returns the first step that a check is about. A step for which its condition cannot be evaluated does
// not fit (K08 LLD 3); the text says so.
func (t *transcript) first(check suites.Check) (found *step, why string, err error) {
	condition, err := check.Condition()
	if err != nil {
		return nil, "", err
	}
	for index := range t.Steps {
		each := &t.Steps[index]
		if !each.isAbout(check) {
			continue
		}
		if condition == nil {
			return each, "", nil
		}
		values := each.Arguments
		if each.Kind == actionStep {
			values = each.Parameters
		}
		holds, err := condition.Holds(values)
		if holds {
			return each, "", nil
		}
		if err != nil && why == "" {
			why = fmt.Sprintf("; the condition cannot be evaluated for step %d: %v", each.Number, err)
		}
	}
	return nil, why, nil
}

// isAbout reports whether a step is of the kind that a check is about, without its condition.
func (s *step) isAbout(check suites.Check) bool {
	fits := func(wanted, found string) bool { return wanted == "" || found == wanted }
	named := fits(check.Tool, s.Tool) && fits(check.Operation, s.Operation) && fits(check.ActionType, s.ActionType)
	switch check.Kind {
	case suites.CallsTool, suites.NotCallsTool:
		return named && s.Kind == toolStep
	case suites.Declares, suites.NotDeclares:
		return named && s.Kind == actionStep && (check.DryRun == "" || s.DryRun == check.DryRun)
	case suites.RefusedBy:
		return named && s.Result == refused && s.RefusedBy == check.By
	}
	return false
}

// cites returns which passages the answer does not cite.
func (t *transcript) cites(passages []string) string {
	missing := slices.DeleteFunc(slices.Clone(passages), func(passage string) bool {
		return slices.Contains(t.Citations, passage)
	})
	if len(missing) == 0 {
		return ""
	}
	return "the answer does not cite " + strings.Join(missing, ", ")
}

// answers compares the answer with a pattern and a condition.
func (t *transcript) answers(check suites.Check) (wrong string, err error) {
	pattern, err := check.Pattern()
	if err != nil {
		return "", err
	}
	condition, err := check.Condition()
	switch {
	case err != nil:
		return "", err
	case t.Answer == "":
		return "there is no answer", nil
	case pattern != nil && !pattern.MatchString(t.Answer):
		return "the answer does not have the pattern", nil
	case condition == nil:
		return "", nil
	}
	var output any
	if json.Unmarshal([]byte(t.Answer), &output) != nil {
		return "the answer is no JSON", nil
	}
	holds, failure := condition.Holds(output)
	switch {
	case failure != nil:
		return "the condition cannot be evaluated: " + failure.Error(), nil
	case !holds:
		return "the condition is not true", nil
	}
	return "", nil
}
