package bedrock_test

import (
	"cmp"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-standins/models"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/bedrock"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

func TestRequests(t *testing.T) {
	anyObject, warm := jsontext.Value(`{"type":"object"}`), 0.5
	tools := []calls.Tool{
		{Name: "lookup", Description: "Looks up", Parameters: anyObject}, {Name: "other", Parameters: anyObject},
	}
	call := calls.Generation{
		Target: calls.Target{Model: "arn:aws:bedrock:eu-north-1::inference-profile/some-model"},
		Messages: []calls.Message{
			{Role: "system", Content: "Be short."},
			{Role: "user", Content: "Look up a and b."},
			{Role: "system", Content: "Be kind."},
			{Role: "assistant", ToolCalls: []calls.ToolCall{
				{ID: "c 1", Name: "lookup", Arguments: jsontext.Value(`{"word":"a"}`)},
				{ID: "c.2", Name: "lookup", Arguments: jsontext.Value(`{"word":"b"}`)},
			}},
			{Role: "tool", Content: "found", ToolCallID: "c 1"},
			{Role: "tool", ToolCallID: "c.2"},
			{Role: "user", Content: "Well?"},
		},
		Tools:           tools,
		MaxOutputTokens: 50,
		Temperature:     &warm,
		ResponseFormat:  &calls.Format{Type: calls.JSONSchema, Schema: anyObject},
	}
	const expected = `{"system":[{"text":"Be short."},{"text":"Be kind."}],"messages":[` +
		`{"role":"user","content":[{"text":"Look up a and b."}]},{"role":"assistant","content":[` +
		`{"toolUse":{"toolUseId":"ID","name":"lookup","input":{"word":"a"}}},` +
		`{"toolUse":{"toolUseId":"c.2","name":"lookup","input":{"word":"b"}}}]},{"role":"user","content":[` +
		`{"toolResult":{"toolUseId":"ID","content":[{"text":"found"}]}},` +
		`{"toolResult":{"toolUseId":"c.2","content":[]}},{"text":"Well?"}]}],` +
		`"inferenceConfig":{"maxTokens":50,"temperature":0.5},"toolConfig":{"tools":[` +
		`{"toolSpec":{"name":"lookup","description":"Looks up","inputSchema":{"json":{"type":"object"}}}},` +
		`{"toolSpec":{"name":"other","inputSchema":{"json":{"type":"object"}}}}]},"outputConfig":{"textFormat":` +
		`{"type":"json_schema","structure":{"jsonSchema":{"schema":"{\"type\":\"object\"}"}}}}}`
	const path = "/model/arn:aws:bedrock:eu-north-1::inference-profile%2Fsome-model/converse-stream"
	request, err := bedrock.Family{}.Generate(call)
	if err != nil || len(request.Header) != 0 || request.Path != path {
		t.Fatalf("%+v, %v", request, err)
	}
	made := string(request.Body)
	_, id, _ := strings.Cut(made, `"toolUseId":"`)
	id, _, _ = strings.Cut(id, `"`)
	if got := strings.ReplaceAll(made, id, "ID"); len(id) != 40 || got != expected {
		t.Errorf("request %s", made)
	}
	if name, content := (bedrock.Family{}).Credential("first"); name+": "+content != "Authorization: Bearer first" {
		t.Errorf("the credential goes out as %s: %s", name, content)
	}
	if _, err := (bedrock.Family{}).Embed(calls.Embedding{}); err == nil {
		t.Error("vectors are ordered from an interface that has none")
	}
}

// event returns an event in its frame.
func event(kind, document string) string { return string(models.Frame("event", kind, document)) }

// delta is a piece of an answer, says one of text, and ended the last word about it.
func delta(piece string) string {
	return event("contentBlockDelta", `{"contentBlockIndex":0,"delta":`+piece+`}`)
}

func says(text string) string { return delta(`{"text":"` + text + `"}`) }

func ended(reason string) string { return event("messageStop", `{"stopReason":"`+reason+`"}`) }

func TestAnswers(t *testing.T) {
	tool := func(part int, id string) string {
		return event("contentBlockStart",
			fmt.Sprintf(`{"contentBlockIndex":%d,"start":{"toolUse":{"toolUseId":%q,"name":"f"}}}`, part, id))
	}
	piece := func(part int, text string) string {
		return event("contentBlockDelta",
			fmt.Sprintf(`{"contentBlockIndex":%d,"delta":{"toolUse":{"input":%q}}}`, part, text))
	}
	begin, closed := event("messageStart", `{"role":"assistant"}`), event("contentBlockStop", `{"contentBlockIndex":0}`)
	counted := event("metadata", `{"usage":{"inputTokens":1,"cacheReadInputTokens":2,"outputTokens":4}}`)
	thinks := delta(`{"reasoningContent":{"text":"Canary"}}`)
	for _, each := range []struct {
		name   string
		frames []string
		// got is the text, the tool calls and, after a =, the end; without one the answer is a failure. A +
		// is the sign that a tool call grows.
		got string
	}{
		{"text", []string{begin, says("a"), says("b"), closed, ended("end_turn"), counted}, "a|b|=stop 3 4"},
		{"nothing", []string{begin, ended("stop_sequence"), counted}, "=stop 3 4"},
		{"no number of tokens", []string{begin, says("a"), ended("end_turn")}, "a|=stop"},
		{"thoughts", []string{begin, thinks, closed, ended("end_turn"), counted}, "=stop 3 4"},
		{"cut off by the limit", []string{begin, says("a"), ended("max_tokens"), counted}, "a|=length 3 4"},
		{"cut off by the context", []string{ended("model_context_window_exceeded"), counted}, "=length 3 4"},
		{"filtered", []string{begin, says("No."), ended("content_filtered"), counted}, "No.|=content_filter 3 4"},
		{"tool calls", []string{
			begin, tool(0, "c1"), piece(0, `{"x"`), piece(0, `:1}`), closed, tool(1, "c2"), ended("tool_use"),
			counted}, `+|+|+|+|c1 f {"x":1}|c2 f {}|=tool_calls 3 4`},
		{"a tool call that was cut off", []string{tool(0, "c1"), ended("max_tokens"), counted}, "+|=length 3 4"},
		{"a tool call at an end without one", []string{tool(0, "c1"), ended("end_turn"), counted}, "+"},
		{"an announced tool call that does not come", []string{begin, ended("tool_use"), counted}, ""},
		{"a tool call that is no object", []string{
			tool(0, "c1"), piece(0, `[1]`), ended("tool_use"), counted}, "+|+"},
		{"arguments of no tool call", []string{begin, says("a"), piece(0, `{}`)}, "a"},
		{"nonsense of the model", []string{begin, says("a"), ended("malformed_model_output"), counted}, "a"},
		{"an unknown part", []string{begin, event("contentBlockStart", `{"start":{"Canary":{}}}`)}, ""},
		{"an unknown piece", []string{begin, delta(`{"Canary":{}}`)}, ""},
		{"an unknown event", []string{begin, event("Canary", `{}`)}, ""},
		{"no end", []string{begin, says("a"), closed}, "a"},
		{"no reason", []string{begin, says("a"), closed, counted}, "a"},
		{"a fault", []string{
			begin, says("a"), string(models.Frame("exception", "throttlingException", `{"message":"Canary"}`))}, "a"},
		{"negative tokens", []string{ended("end_turn"), event("metadata", `{"usage":{"inputTokens":-1}}`)}, ""},
		{"no JSON", []string{event("messageStart", "Canary")}, ""},
		{"half a frame", []string{begin, says("a"), says("Canary")[:40]}, "a"},
	} {
		got, err := read(strings.Join(each.frames, ""))
		if got != each.got {
			t.Errorf("%s: got %q with %v", each.name, got, err)
		}
		if complete := strings.Contains(each.got, "="); complete != (err == nil) {
			t.Errorf("%s: error %v", each.name, err)
		}
		if err != nil && strings.Contains(err.Error(), "Canary") {
			t.Errorf("%s: the error repeats what the provider has sent: %v", each.name, err)
		}
	}
}

// These frames were not made with the code of the stand-in but by the description of the encoding, some
// of them wrong on purpose. The first event of the answer has a header of every type.
func TestFrames(t *testing.T) {
	const answer = "000000c1000000852c8569ad01740001660101620201017303000101690400000001016c050000000000000001" +
		"0562797465730600036162630474696d650800000000000000000269640900000000000000000000000000000000" +
		"0d3a6d6573736167652d747970650700056576656e740b3a6576656e742d74797065070011" +
		"636f6e74656e74426c6f636b44656c74617b22636f6e74656e74426c6f636b496e646578223a302c2264656c7461223a" +
		"7b2274657874223a2261227d7da055c2ae" +
		"000000590000003076f8427f0d3a6d6573736167652d747970650700056576656e740b3a6576656e742d74797065" +
		"07000b6d65737361676553746f707b2273746f70526561736f6e223a22656e645f7475726e227def4f02c7"
	const fault = "0000006000000050977bf9d00d3a6d6573736167652d747970650700056572726f72" +
		"0b3a6572726f722d636f646507000d496e7465726e616c4572726f720e3a6572726f722d6d657373616765" +
		"07000c43616e61727920736576656e74e29c13"
	const bare = "0000001d00000000fd528c5a7b27666f6f273a27626172277dc3653936"
	for name, test := range map[string]struct{ frames, got, says string }{
		"an answer":                {answer, "a|=stop", ""},
		"a fault":                  {fault, "", "reports a fault in its answer (InternalError)"},
		"no headers":               {bare, "", "reports a fault"},
		"a wrong sum of lengths":   {"00000012000000007f021b8a7b7d2e500bcd", "", "damaged"},
		"a wrong sum of a frame":   {"00000012000000007f021b8b7b7d2f9261fb", "", "damaged"},
		"a huge frame":             {"40000000000000004cbf1d847b7ddc3f4a46", "", "impossible length"},
		"no room for the sums":     {"0000000800000000555294a87b7d72de4afa", "", "impossible length"},
		"no room for the headers":  {"00000012000000050f68ef047b7d4667f13d", "", "impossible length"},
		"half a header":            {"0000001a0000000aafa7b954046b696e640700096576ba3db83e", "", "damaged"},
		"a header of another type": {"000000160000000663e1187e046b696e640a7df2f8d4", "", "damaged"},
		"half of the lengths":      {"000000", "", "unexpected EOF"},
		"only the lengths":         {"00000012000000007f021b8b", "", "unexpected EOF"},
	} {
		frames, err := hex.DecodeString(test.frames)
		if err != nil {
			t.Fatal(name, err)
		}
		got, err := read(string(frames))
		if got != test.got || (err == nil) != (test.says == "") {
			t.Errorf("%s: got %q with %v", name, got, err)
		}
		if err != nil && !strings.Contains(err.Error(), test.says) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// read returns what comes out of a stream, separated by lines.
func read(stream string) (string, error) {
	var got []string
	end, err := bedrock.Family{}.ReadText(strings.NewReader(stream), func(part calls.Part) error {
		if call := part.ToolCall; call != nil {
			got = append(got, call.ID+" "+call.Name+" "+string(call.Arguments))
		} else {
			got = append(got, cmp.Or(part.Text, "+"))
		}
		return nil
	})
	if err == nil {
		last := "=" + end.FinishReason
		if end.Tokens != nil {
			last += fmt.Sprintf(" %d %d", end.Tokens.Input, end.Tokens.Output)
		}
		got = append(got, last)
	}
	return strings.Join(got, "|"), err
}
