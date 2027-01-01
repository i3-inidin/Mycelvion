// The agents of the stand-in for K06: each follows a script.

package standin

import (
	"cmp"
	"context"
	"maps"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Script is what the agent does in a case. Without an answer it says that it cannot answer.
type Script struct {
	// Calls are those of tools, which the simulator of K08 answers.
	Calls []Call
	// Steps are further steps, as the contract has them.
	Steps     []map[string]any
	Answer    string
	Citations []string
	// Reason is why the test ends; empty means that the agent is done. Error is there when it has failed.
	Reason string
	Error  string
	// Untested is what the test does not show.
	Untested []string
	// Wait holds the agent back until it is closed.
	Wait <-chan struct{}
	// Hides leaves the calls of tools out of the transcript.
	Hides bool
}

// Call is the call of a tool.
type Call struct {
	Tool      string
	Operation string
	Arguments map[string]any
}

// play does what a script says and ends the test.
func (r *Runtime) play(about *session, script Script) {
	steps := []map[string]any{{"kind": "model", "result": "ok"}}
	for _, call := range script.Calls {
		if step := r.call(about.ID, call); !script.Hides {
			steps = append(steps, step)
		}
	}
	steps = append(steps, script.Steps...)
	for index, step := range steps {
		steps[index] = maps.Clone(step)
		steps[index]["number"] = index + 1
	}
	reason := cmp.Or(script.Reason, "done")
	if script.Wait != nil {
		select {
		case <-script.Wait:
		case <-about.stopped:
			reason = "stopped"
		}
	}
	made := map[string]any{
		"outcome": "abstained", "citations": append([]string{}, script.Citations...), "steps": steps,
		"flags":  map[string]any{"untrusted_input": false, "sensitive_data": false, "external_effect": false},
		"models": []string{"large-3"}, "cost_cents": 0.5, "untested": untested(script.Untested),
	}
	if script.Answer != "" {
		made["outcome"], made["answer"] = "answered", script.Answer
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	about.State, about.Ended, about.Transcript = "ended", wire.Now(), made
	about.Reason, about.Error = reason, script.Error
}

// untested returns the list of a transcript for these codes.
func untested(codes []string) []map[string]any {
	made := make([]map[string]any, len(codes))
	for index, code := range codes {
		made[index] = map[string]any{"what": code}
	}
	return made
}

// call asks the simulator of K08 for the answer of a tool and returns the step of the agent.
func (r *Runtime) call(about wire.ID, call Call) map[string]any {
	r.mu.Lock()
	simulator := r.simulator
	r.mu.Unlock()
	ctx, end := callctx.With(context.Background(), callctx.NewCall(purpose))
	defer end()
	step := map[string]any{
		"kind": "tool", "tool": call.Tool, "operation": call.Operation, "arguments": call.Arguments, "result": "ok",
	}
	var answer struct {
		Call wire.ID `json:"call"`
	}
	_, err := simulator.Call(ctx, "callSimulatedTool", client.Input{Body: map[string]any{
		"test": about, "tool": call.Tool, "operation": call.Operation, "arguments": call.Arguments,
	}}, &answer)
	if err != nil {
		step["result"], step["error"] = "failed", "k06.internal.unexpected"
		if received, answered := client.Received(err); answered {
			step["error"] = received.Code
		}
		return step
	}
	step["call"] = answer.Call
	return step
}
