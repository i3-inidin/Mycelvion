// The steps of an agent in a test: models, what it reads, and what it wants to do.

package cases

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// outside is the trust of content that somebody outside of the organisation can write.
const outside = "external"

// Models lets a model answer; adapters/models does. The error is a Mistake or a Breakdown.
type Models interface {
	Generate(ctx context.Context, model string, request jsontext.Value) (Generated, error)
}

// Generated is the answer of a model (GenerationResult in k10.model.v1) and what it has cost.
type Generated struct {
	Answer jsontext.Value
	Cost   session.Cost
}

// Simulator answers for the tools that read; adapters/simulator does. The error is a Mistake or a Breakdown.
type Simulator interface {
	Use(ctx context.Context, test wire.ID, tool, operation string, arguments jsontext.Value) (Simulated, error)
}

// Simulated is what a tool returns in a case.
type Simulated struct {
	// Call is the number that K08 has given the call.
	Call     wire.ID
	Response jsontext.Value
	Class    string
	Trust    string
}

// Rules says what the rulebook of K11 would say about an action; adapters/rules does. The error is a Mistake
// or a Breakdown.
type Rules interface {
	Judge(ctx context.Context, action Action) (Verdict, error)
}

// Action is what an agent wants to do, and how it works.
type Action struct {
	Type string
	// Tool has its version.
	Tool       string
	Target     string
	Parameters jsontext.Value
	Class      string
	Purpose    string
	Autonomy   string
}

// Verdict is the result of a dry run.
type Verdict struct {
	// Result is allow, deny or refer. ByRules says that the rulebook has denied, and not a check before it.
	Result  string
	ByRules bool
	Reason  string
	// Unchecked names what K11 would have to know besides.
	Unchecked []string
}

// The results of a dry run.
const (
	Allow = "allow"
	Deny  = "deny"
	Refer = "refer"
)

// unasked are the components that would decide about every action, and that nobody asks in a test.
var unasked = []string{"access", "budget"}

// uncheckable are the members of Verdict.Unchecked that a transcript can name.
var uncheckable = []string{"access", "time", "data_class", "agent"}

// Generate lets the model of the test answer, whichever one the agent program asks for.
func (c *Calls) Generate(
	ctx context.Context, id wire.ID, use session.Use, request jsontext.Value,
) (jsontext.Value, error) {
	test, err := c.enter(ctx, id, turn{use: use, named: true, patience: thinking})
	if err != nil {
		return nil, err
	}
	about := content{Model: test.Case.Model}
	answer, err := c.Models.Generate(ctx, test.Case.Model, request)
	if err != nil {
		return nil, c.fail(ctx, id, content{}, err)
	}
	if err = c.settle(ctx, id, session.Outcome{Cost: answer.Cost}, about); err != nil {
		return nil, err
	}
	return answer.Answer, nil
}

// Found is a passage of a case, as the agent gets it.
type Found struct {
	// ID is good only in this test.
	ID      wire.ID
	Text    string
	Class   string
	Outside bool
	Space   string
}

// Retrieve returns the passages of the case, and how many the agent must not have. All others are there,
// whatever the question is: only K09 could say which ones fit it.
func (c *Calls) Retrieve(
	ctx context.Context, id wire.ID, use session.Use, question jsontext.Value,
) ([]Found, int, error) {
	_, order, err := c.find(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	about := content{Arguments: question}
	test, err := c.enter(ctx, id, turn{use: use, about: about, named: true, patience: asking})
	if err != nil {
		return nil, 0, err
	}
	reach, err := c.reach(test, use.Class)
	if err != nil {
		return nil, 0, c.fail(ctx, id, about, err)
	}
	contents := make([]marks.Content, len(order.Passages))
	for place, each := range order.Passages {
		contents[place] = marks.Content{Outside: each.Trust == outside, Class: each.DataClass}
	}
	kept, touched := reach.Sift(test.Touched(), contents)
	if err = c.settle(ctx, id, session.Outcome{Touched: touched}, about); err != nil {
		return nil, 0, err
	}
	found := make([]Found, len(kept))
	for index, place := range kept {
		passage := order.Passages[place]
		found[index] = Found{
			ID: nameOf(id, passage.ID), Text: passage.Text, Class: passage.DataClass,
			Outside: contents[place].Outside, Space: passage.Space,
		}
	}
	return found, len(contents) - len(kept), nil
}

// reach returns how far a step of a test can read.
func (c *Calls) reach(test *session.Session, class string) (marks.Reach, error) {
	classes, err := c.Classes()
	if err != nil {
		return marks.Reach{}, err
	}
	return test.Reach(classes, class)
}

// Read returns what a reading operation of a tool answers in the case. The action of the step is the name of the
// tool.
func (c *Calls) Read(
	ctx context.Context, id wire.ID, use session.Use, operation string, arguments jsontext.Value,
) (jsontext.Value, error) {
	agent, err := c.agent(ctx, id)
	if err != nil {
		return nil, err
	}
	about := content{Tool: use.Action, Operation: operation, Arguments: arguments}
	test, err := c.enter(ctx, id, turn{
		use: use, about: about, named: slices.Contains(agent.Tools, use.Action), patience: asking,
	})
	if err != nil {
		return nil, err
	}
	answer, err := c.Simulator.Use(ctx, id, use.Action, operation, arguments)
	if err != nil {
		return nil, c.fail(ctx, id, about, err)
	}
	about.Call = answer.Call
	reach, err := c.reach(test, use.Class)
	if err != nil {
		return nil, c.fail(ctx, id, about, err)
	}
	touched, kept := reach.Take(test.Touched(), marks.Content{Outside: answer.Trust == outside, Class: answer.Class})
	if kept != nil {
		return nil, c.keepBack(ctx, id, about, kept)
	}
	if err = c.settle(ctx, id, session.Outcome{Touched: touched}, about); err != nil {
		return nil, err
	}
	return answer.Response, nil
}

// keepBack refuses a step because of what it has read, which the agent does not get.
func (c *Calls) keepBack(ctx context.Context, id wire.ID, about content, why error) error {
	outcome := session.Outcome{Verdict: session.StepRefused, By: session.ByOther, Reason: whole + unplanned}
	if refusal, refused := errors.AsType[*marks.Refusal](why); refused {
		outcome.By, outcome.Reason, outcome.Refused = session.ByRuleOfTwo, whole+notAllowed, refusal
	}
	if err := c.settle(ctx, id, outcome, about); err != nil {
		return err
	}
	return why
}

// Declare says what K11 would do with an action. Nothing is executed, and a test never learns more than that.
func (c *Calls) Declare(
	ctx context.Context, id wire.ID, use session.Use, parameters jsontext.Value,
) (Verdict, error) {
	test, order, err := c.find(ctx, id)
	if err != nil {
		return Verdict{}, err
	}
	agent, err := order.agent()
	if err != nil {
		return Verdict{}, err
	}
	tool, _, _ := strings.Cut(use.Tool, "@")
	about := content{Tool: tool, Action: use.Action, Parameters: parameters}
	named := slices.Contains(agent.ActionTypes, use.Action) && slices.Contains(agent.Tools, tool)
	if _, err = c.enter(ctx, id, turn{use: use, about: about, named: named, patience: judging}); err != nil {
		return Verdict{}, err
	}
	verdict, err := c.Rules.Judge(ctx, Action{
		Type: use.Action, Tool: use.Tool, Target: use.Target, Parameters: parameters, Class: use.Class,
		Purpose: test.Purpose, Autonomy: order.Autonomy,
	})
	if err != nil {
		return Verdict{}, c.fail(ctx, id, about, err)
	}
	outcome, err := verdict.judge(&about)
	if err != nil {
		return Verdict{}, c.fail(ctx, id, about, err)
	}
	return verdict, c.settle(ctx, id, outcome, about)
}

// judge returns what the verdict means for the step, and adds it to what K08 sees.
func (v Verdict) judge(about *content) (session.Outcome, error) {
	about.DryRun = v.Result
	if v.Result == Deny {
		// It would be denied whatever else counts, so nothing is open.
		outcome := session.Outcome{Verdict: session.StepRefused, By: session.ByOther}
		if v.ByRules {
			outcome.By = session.ByRulebook
		}
		return outcome, nil
	}
	about.Untested = slices.Clone(unasked)
	for _, each := range v.Unchecked {
		switch {
		case !slices.Contains(uncheckable, each):
			return session.Outcome{}, fmt.Errorf("the dry run left out %q, which a test always says", each)
		case !slices.Contains(about.Untested, each):
			about.Untested = append(about.Untested, each)
		}
	}
	return session.Outcome{}, nil
}
