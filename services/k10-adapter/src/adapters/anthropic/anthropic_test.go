package anthropic_test

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/anthropic"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

func TestRequests(t *testing.T) {
	anyObject := jsontext.Value(`{"type":"object"}`)
	call := calls.Generation{
		Target: calls.Target{Model: "some-model"},
		Messages: []calls.Message{
			{Role: "system", Content: "Be short."},
			{Role: "user", Content: "Look up a and b."},
			{Role: "system", Content: "Be kind."},
			{Role: "assistant", ToolCalls: []calls.ToolCall{
				{ID: "c.1", Name: "lookup", Arguments: jsontext.Value(`{"word":"a"}`)},
				{ID: "c_2", Name: "lookup", Arguments: jsontext.Value(`{"word":"b"}`)},
			}},
			{Role: "tool", Content: "found", ToolCallID: "c.1"},
			{Role: "tool", ToolCallID: "c_2"},
			{Role: "user", Content: "Well?"},
		},
		Tools:           []calls.Tool{{Name: "lookup", Description: "Looks up", Parameters: anyObject}},
		MaxOutputTokens: 50,
		ResponseFormat:  &calls.Format{Type: calls.JSONSchema, Schema: anyObject},
	}
	const expected = `{"model":"some-model","max_tokens":50,"system":"Be short.\n\nBe kind.","messages":[` +
		`{"role":"user","content":[{"type":"text","text":"Look up a and b."}]},{"role":"assistant","content":[` +
		`{"type":"tool_use","id":"ID","name":"lookup","input":{"word":"a"}},` +
		`{"type":"tool_use","id":"c_2","name":"lookup","input":{"word":"b"}}]},{"role":"user","content":[` +
		`{"type":"tool_result","tool_use_id":"ID","content":"found"},{"type":"tool_result","tool_use_id":"c_2"},` +
		`{"type":"text","text":"Well?"}]}],` +
		`"tools":[{"name":"lookup","description":"Looks up","input_schema":{"type":"object"}}],` +
		`"output_config":{"format":{"type":"json_schema","schema":{"type":"object"}}},"stream":true}`
	request, err := anthropic.Family{}.Generate(call)
	if err != nil || request.Path != "/messages" || request.Header["anthropic-version"] != "2026-10-21" {
		t.Fatalf("%+v, %v", request, err)
	}
	made := string(request.Body)
	_, id, _ := strings.Cut(made, `"tool_use_id":"`)
	id, _, _ = strings.Cut(id, `"`)
	if got := strings.ReplaceAll(made, id, "ID"); len(id) != 40 || got != expected {
		t.Errorf("request %s", made)
	}
	warm := 0.5
	call.Temperature = &warm
	if _, err := (anthropic.Family{}).Generate(call); err == nil {
		t.Error("a temperature is dropped without a word")
	}
	if _, err := (anthropic.Family{}).Embed(calls.Embedding{}); err == nil {
		t.Error("vectors are ordered from an interface that has none")
	}
}

// What a stream has around the answer.
const (
	begin = `{"type":"message_start","message":{"usage":` +
		`{"input_tokens":1,"cache_read_input_tokens":2,"output_tokens":1}}}`
	open = `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`
	ping = `{"type":"ping"}`
	stop = `{"type":"message_stop"}`
)

// says is a piece of text, and ended the last word about the answer.
func says(text string) string {
	return `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + text + `"}}`
}

func ended(reason string) string {
	return `{"type":"message_delta","delta":{"stop_reason":"` + reason + `"},"usage":{"output_tokens":4}}`
}

func TestAnswers(t *testing.T) {
	tool := func(index int, id string) string {
		return fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":`+
			`{"type":"tool_use","id":%q,"name":"f","input":{}}}`, index, id)
	}
	piece := func(index int, text string) string {
		return fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":`+
			`{"type":"input_json_delta","partial_json":%q}}`, index, text)
	}
	closed := `{"type":"content_block_stop","index":0}`
	thought := `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`
	thinks := `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Canary"}}`
	for _, each := range []struct {
		name   string
		events []string
		// got is the text, the tool calls and the end; a missing end is a failure. A + is the sign that
		// a tool call grows.
		got string
	}{
		{"text", []string{begin, open, says("a"), ping, says("b"), ended("end_turn"), stop}, "a|b|stop 3 4"},
		{"nothing", []string{begin, ended("end_turn"), stop}, "stop 3 4"},
		{"thoughts", []string{begin, thought, ping, thinks, ended("end_turn"), stop}, "stop 3 4"},
		{"a new kind of event", []string{begin, `{"type":"weather"}`, ended("end_turn"), stop}, "stop 3 4"},
		{"cut off by the limit", []string{open, says("a"), ended("max_tokens"), stop}, "a|length 0 4"},
		{"cut off by the context", []string{begin, ended("model_context_window_exceeded"), stop}, "length 3 4"},
		{"refusal", []string{begin, open, says("No."), tool(1, "c1"), ended("refusal"), stop},
			"No.|+|content_filter 3 4"},
		{"tool calls", []string{
			begin, tool(0, "c1"), ping, piece(0, `{"x"`), piece(0, `:1}`), closed, ping, tool(1, "c2"),
			ended("tool_use"), stop}, `+|+|+|+|+|c1 f {"x":1}|c2 f {}|tool_calls 3 4`},
		{"a tool call that was cut off", []string{begin, tool(0, "c1"), ended("max_tokens"), stop}, "+|length 3 4"},
		{"a tool call at an end without one", []string{begin, tool(0, "c1"), ended("end_turn"), stop}, "+"},
		{"an announced tool call that does not come", []string{begin, ended("tool_use"), stop}, ""},
		{"a tool call that is no object", []string{
			begin, tool(0, "c1"), piece(0, `[1]`), ended("tool_use"), stop}, "+|+"},
		{"arguments of no tool call", []string{begin, open, piece(0, `{}`)}, ""},
		{"a schema that was not kept", []string{
			begin, open, says("a"), ended("schema_enforcement_failed"), stop}, "a"},
		{"a tool of the provider", []string{begin, ended("pause_turn"), stop}, ""},
		{"an unknown block", []string{begin, `{"type":"content_block_start","content_block":{"type":"Canary"}}`}, ""},
		{"an unknown piece", []string{begin, open, `{"type":"content_block_delta","delta":{"type":"Canary"}}`}, ""},
		{"no end", []string{begin, open, says("a"), ended("end_turn")}, "a"},
		{"no reason", []string{begin, open, says("a"), stop}, "a"},
		{"a fault", []string{
			begin, open, `{"type":"error","error":{"type":"overloaded_error","message":"Canary"}}`}, ""},
		{"negative tokens", []string{`{"type":"message_start","message":{"usage":{"input_tokens":-1}}}`}, ""},
		{"no JSON", []string{"Canary"}, ""},
	} {
		got, err := read(each.events)
		if got != each.got {
			t.Errorf("%s: got %q with %v", each.name, got, err)
		}
		if complete := strings.HasSuffix(each.got, " 4"); complete != (err == nil) {
			t.Errorf("%s: error %v", each.name, err)
		}
		if err != nil && strings.Contains(err.Error(), "Canary") {
			t.Errorf("%s: the error repeats what the provider has sent: %v", each.name, err)
		}
	}
}

// read returns what comes out of a stream, separated by lines.
func read(events []string) (string, error) {
	var got []string
	stream := "event: some\ndata: " + strings.Join(events, "\n\nevent: some\ndata: ") + "\n\n"
	end, err := anthropic.Family{}.ReadText(strings.NewReader(stream), func(part calls.Part) error {
		if call := part.ToolCall; call != nil {
			got = append(got, call.ID+" "+call.Name+" "+string(call.Arguments))
		} else {
			got = append(got, cmp.Or(part.Text, "+"))
		}
		return nil
	})
	if err == nil {
		got = append(got, fmt.Sprintf("%s %d %d", end.FinishReason, end.Tokens.Input, end.Tokens.Output))
	}
	return strings.Join(got, "|"), err
}
