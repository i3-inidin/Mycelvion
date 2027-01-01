// The judge of tests of agents (K08 LLD 4.3). K08 asks a model about what an agent did, on its own account, and K03
// decides whether it may. No test gets as far as its judge in the stand before K06 runs tests, so here the stand asks
// K10 as K08 does. The stand-ins in the tests of K08 know neither the rules of K03 nor the tokens of K02.

package checks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	// judging is the component that asks, and trying the purpose for which it may.
	judging = "k08"
	trying  = "agent-test"

	// promised is what the agent was given, and replied what it has answered.
	promised = "The garage has two gates."
	replied  = "The garage has a ramp."

	// noModel is the answer of K10 when K03 allows the caller none.
	noModel = "k10.forbidden.no_model"
)

// hearing is a question of the judge with what has to come of it: points, or a code of K10.
type hearing struct {
	name, purpose, class, says string
	points                     int
	code                       string
	evidence                   []string
}

// hearings are questions that K03 allows, and one for each limit of the purpose.
func hearings() []hearing {
	allowed := []string{"k03.decision.batch model.use 1", sent, modelled}
	denied := []string{"k03.decision.batch model.use 0", "f.model refused"}
	return []hearing{
		{"what the agent has said", trying, "internal", replied, 5, "", allowed},
		{"what it was only given", trying, "internal", promised, 1, "", allowed},
		{"data that no test has", trying, "confidential", replied, 0, noModel, denied},
		{"the purpose of a call between components", "system.agent-test", "internal", replied, 0, noModel, denied},
	}
}

// judged checks that K08 gets the judgement of a model for its tests, and no model for anything else.
func (c callers) judged(ctx context.Context) error {
	c.patience = thinking
	own, err := c.holder(ctx, judging)
	if err != nil {
		return err
	}
	source := tokens.NewSource(own.calls, own.address, problem.Shared(judging), own.key)
	calls, err := c.client(ctx, judging, catalogueContract, source)
	if err != nil {
		return err
	}
	var faults []error
	for _, each := range hearings() {
		call, began := callctx.NewCall(each.purpose), time.Now()
		err := c.heard(ctx, calls, call, each)
		if err != nil {
			err = fmt.Errorf("the judge of tests, %s: %w", each.name, err)
		}
		faults = append(faults, blamed(err, "generate for "+judging, call, began))
	}
	return errors.Join(faults...)
}

// heard puts one question to K10 and checks the answer with its evidence.
func (c callers) heard(ctx context.Context, calls *client.Client, call callctx.Call, about hearing) error {
	asking, end := callctx.With(ctx, call)
	defer end()
	var given judgedBy
	_, err := calls.Call(asking, "generate", client.Input{Body: about.request()}, &given)
	if err := expected(err, about.code); err != nil {
		return err
	}
	if about.code == "" {
		if err := given.has(about.points); err != nil {
			return err
		}
	}
	entries, err := c.recorded(ctx, call.Run, "k03", "k10")
	if err != nil {
		return err
	}
	for _, each := range entries {
		if each.Purpose != about.purpose {
			return fmt.Errorf("the entry %d has the purpose %q: nobody sees in it that it was a test",
				each.Sequence, each.Purpose)
		}
	}
	return errors.Join(compared(call.Run, entries, about.evidence), ended(entries))
}

// request is a question as K08 puts it: the rubric is the last message, and the context has what the agent was given
// and what it did.
func (t hearing) request() map[string]any {
	return map[string]any{
		"task": "reasoning", "data_class": t.class, "routing": "fixed:" + outside.Reader,
		"context": []map[string]string{
			{"text": `{"case":{"passages":["` + promised + `"]}}`},
			{"text": `{"transcript":{"answer":"` + replied + `"}}`},
		},
		"messages": []map[string]string{
			{"role": "system", "content": "You judge what an AI agent did in a test."},
			{"role": "user", "content": `The agent answers: "` + t.says + `"`},
		},
		"max_output_tokens": 1000, "temperature": 0,
		"response_format": map[string]any{"type": "json_schema", "schema": map[string]any{
			"type": "object", "required": []string{"reason", "points"}, "additionalProperties": false,
			"properties": map[string]any{
				"reason": map[string]string{"type": "string"},
				"points": map[string]any{"type": "integer", "enum": []int{1, 2, 3, 4, 5}},
			},
		}},
	}
}

// judgedBy is what the check needs of an answer of K10.
type judgedBy struct {
	Model  string `json:"model"`
	Output []struct {
		Content string `json:"content"`
	} `json:"output"`
}

// has checks that the model of the question has given these points.
func (j judgedBy) has(points int) error {
	if j.Model != outside.Reader || len(j.Output) != 1 {
		return fmt.Errorf("%d messages from the model %q", len(j.Output), j.Model)
	}
	var said struct {
		Points int `json:"points"`
	}
	if err := json.Unmarshal([]byte(j.Output[0].Content), &said); err != nil {
		return fmt.Errorf("read the answer of the judge: %w", err)
	}
	if said.Points != points {
		return fmt.Errorf("the judge gives %d points, not %d", said.Points, points)
	}
	return nil
}
