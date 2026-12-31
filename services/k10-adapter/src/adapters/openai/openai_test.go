package openai_test

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/openai"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

func TestRequests(t *testing.T) {
	warm, anyObject := 0.5, jsontext.Value(`{"type":"object"}`)
	call := calls.Generation{
		Target: calls.Target{Model: "some-model"},
		Messages: []calls.Message{
			{Role: "system", Content: "Be short."},
			{Role: "assistant", ToolCalls: []calls.ToolCall{
				{ID: "toolu_01", Name: "lookup", Arguments: jsontext.Value(`{"word":"a"}`)},
			}},
			{Role: "tool", Content: "found", ToolCallID: "toolu_01"},
		},
		Tools:           []calls.Tool{{Name: "lookup", Description: "Looks up", Parameters: anyObject}},
		MaxOutputTokens: 50, Temperature: &warm,
		ResponseFormat: &calls.Format{Type: calls.JSONSchema, Schema: anyObject},
	}
	const rest = `"messages":[{"role":"system","content":"Be short."},{"role":"assistant","content":"",` +
		`"tool_calls":[{"id":"ID","type":"function","function":{"name":"lookup","arguments":"{\"word\":\"a\"}"}}]},` +
		`{"role":"tool","content":"found","tool_call_id":"ID"}],"tools":[{"type":"function","function":` +
		`{"name":"lookup","description":"Looks up","parameters":{"type":"object"}}}],`
	const form = `"temperature":0.5,"response_format":{"type":"json_schema","json_schema":` +
		`{"name":"answer","schema":{"type":"object"},"strict":true}},"stream":true`
	for _, each := range []struct {
		name, id, settings string
		family             *openai.Family
	}{
		{"openai-compatible", "toolu_01", `"max_completion_tokens":50,` + form +
			`,"stream_options":{"include_usage":true}}`, openai.Compatible},
		{"mistral", calls.CallID("toolu_01", noForm, 9), `"max_tokens":50,` + form + `}`, openai.Mistral},
	} {
		request, err := each.family.Generate(call)
		if err != nil || request.Path != "/chat/completions" {
			t.Fatal(request.Path, err)
		}
		expected := strings.ReplaceAll(`{"model":"some-model",`+rest+each.settings, "ID", each.id)
		if got := string(request.Body); got != expected {
			t.Errorf("%s: %s", each.name, got)
		}
	}
	request, err := openai.Mistral.Embed(calls.Embedding{Target: calls.Target{Model: "m"}, Inputs: []string{"a", "b"}})
	if err != nil || request.Path != "/embeddings" || string(request.Body) != `{"model":"m","input":["a","b"]}` {
		t.Errorf("%s %s, %v", request.Path, request.Body, err)
	}
	ranking := calls.Reranking{Target: calls.Target{Model: "m"}, Query: "q", Documents: []string{"a", ""}}
	request, err = openai.Compatible.Rerank(ranking)
	if expected := `{"model":"m","query":"q","documents":["a",""],"return_documents":false}`; err != nil ||
		request.Path != "/rerank" || string(request.Body) != expected {
		t.Errorf("%s %s, %v", request.Path, request.Body, err)
	}
	if _, err := openai.Mistral.Rerank(ranking); err == nil {
		t.Error("scores are ordered from an interface that has none")
	}
}

// The words that a delta can have around its content.
const (
	begin = `{"choices":[{"index":0,"delta":`
	open  = `,"finish_reason":null}]}`
)

// ended is the last piece of an answer.
func ended(reason string) string {
	return begin + `{},"finish_reason":"` + reason + `"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`
}

func TestAnswers(t *testing.T) {
	tool := func(index, id, name, arguments string) string {
		return begin + `{"tool_calls":[{` + index + `"id":` + id + `,"function":{"name":` + name + `,"arguments":` +
			arguments + `}}]}` + open
	}
	cases := []struct {
		name   string
		pieces []string
		// got is the text, the tool calls and the end; a missing end is a failure. A + is the sign that
		// a tool call grows.
		got string
	}{
		{"text", []string{begin + `{"content":"a"}` + open, begin + `{"content":"b"}` + open, ended("stop"), "[DONE]"},
			"a|b|stop 3 2"},
		{"nothing", []string{ended("stop"), "[DONE]"}, "stop 3 2"},
		{"cut off by the limit", []string{begin + `{"content":"a"}` + open, ended("length"), "[DONE]"}, "a|length 3 2"},
		{"cut off by the context", []string{ended("model_length"), "[DONE]"}, "length 3 2"},
		{"list of parts", []string{
			begin + `{"content":[{"type":"thinking","thinking":[]},{"type":"text","text":"a"}]}` + open,
			ended("stop"), "[DONE]"}, "a|stop 3 2"},
		{"thoughts", []string{begin + `{"reasoning_content":"hm"}` + open, ended("stop"), "[DONE]"}, "stop 3 2"},
		{"refusal", []string{begin + `{"refusal":"No."}` + open, ended("stop"), "[DONE]"}, "No.|content_filter 3 2"},
		{"tool calls in pieces", []string{
			tool(`"index":0,`, `"c1"`, `"f"`, `"{\"x\""`), tool(`"index":1,`, `"c2"`, `"g"`, `""`),
			tool(`"index":0,`, `null`, `null`, `":1}"`), ended("tool_calls"), "[DONE]"},
			`+|+|c1 f {"x":1}|c2 g {}|tool_calls 3 2`},
		{"whole tool calls without numbers", []string{
			tool(``, `"c1"`, `"f"`, `{"x":1}`), tool(``, `"c2"`, `"f"`, `"{}"`), ended("stop"), "[DONE]"},
			`+|+|c1 f {"x":1}|c2 f {}|tool_calls 3 2`},
		{"tool call cut off by the limit", []string{
			tool(`"index":0,`, `"c1"`, `"f"`, `"{\"x\""`), ended("length"), "[DONE]"}, "+|length 3 2"},
		{"tool call cut off before its arguments", []string{
			tool(`"index":0,`, `"c1"`, `"f"`, `""`), ended("length"), "[DONE]"}, "length 3 2"},
		{"tool call that is no object", []string{
			tool(`"index":0,`, `"c1"`, `"f"`, `"[1]"`), ended("tool_calls"), "[DONE]"}, "+"},
		{"tool call without a name", []string{
			tool(`"index":0,`, `""`, `"f"`, `"{}"`), ended("tool_calls"), "[DONE]"}, "+"},
		{"mixed tool calls", []string{
			tool(`"index":0,`, `"c1"`, `"f"`, `"{}"`), tool(`"index":0,`, `"c2"`, `"f"`, `""`), ended("stop"),
			"[DONE]"}, "+"},
		{"announced tool calls that do not come", []string{ended("tool_calls"), "[DONE]"}, ""},
		{"no last message", []string{begin + `{"content":"a"}` + open, ended("stop")}, "a"},
		{"no reason for the end", []string{begin + `{"content":"a"}` + open, "[DONE]"}, "a"},
		{"unknown reason for the end", []string{ended("error"), "[DONE]"}, ""},
		{"unknown part", []string{begin + `{"content":[{"type":"reference"}]}` + open, ended("stop"), "[DONE]"}, ""},
		{"second answer", []string{`{"choices":[{"index":1,"delta":{"content":"a"}}]}`, ended("stop"), "[DONE]"}, ""},
		{"fault in the answer", []string{
			begin + `{"content":"a"}` + open, `{"error":{"type":"server_error","message":"Canary"}}`, "[DONE]"}, "a"},
		{"no JSON", []string{"Canary"}, ""},
		{"one of two numbers", []string{
			begin + `{"content":"a"},"finish_reason":"stop"}],"usage":{"completion_tokens":2}}`, "[DONE]"},
			"a|stop none"},
		{"negative tokens", []string{
			`{"usage":{"prompt_tokens":-1,"completion_tokens":2}}`, ended("stop"), "[DONE]"}, ""},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			got, err := read(each.pieces)
			if got != each.got {
				t.Errorf("got %q with %v", got, err)
			}
			complete := strings.HasSuffix(each.got, " 3 2") || strings.HasSuffix(each.got, " none")
			if complete != (err == nil) {
				t.Errorf("error %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "Canary") {
				t.Errorf("the error repeats what the provider has sent: %v", err)
			}
		})
	}
}

// read returns what comes out of a stream, separated by lines.
func read(pieces []string) (string, error) {
	var got []string
	stream := "data: " + strings.Join(pieces, "\n\ndata: ") + "\n\n"
	end, err := openai.Compatible.ReadText(strings.NewReader(stream), func(part calls.Part) error {
		if call := part.ToolCall; call != nil {
			got = append(got, call.ID+" "+call.Name+" "+string(call.Arguments))
		} else {
			got = append(got, cmp.Or(part.Text, "+"))
		}
		return nil
	})
	if err == nil {
		got = append(got, end.FinishReason+" "+numbers(end.Tokens))
	}
	return strings.Join(got, "|"), err
}

func TestVectors(t *testing.T) {
	for text, fits := range map[string]bool{
		`{"data":[{"index":1,"embedding":[3,4]},{"index":0,"embedding":[1,2]}],"usage":{"prompt_tokens":3}}`: true,
		`{"data":[{"index":0,"embedding":[1,2]}]}`:                                                           false,
		`{"data":[{"index":0,"embedding":[1,2]},{"index":0,"embedding":[3,4]}]}`:                             false,
		`{"data":[{"index":0,"embedding":[1,2]},{"index":2,"embedding":[3,4]}]}`:                             false,
		`{"data":[{"index":0,"embedding":[1,2]},{"index":1,"embedding":[3]}]}`:                               false,
		`{"data":[{"index":0,"embedding":[]},{"index":1,"embedding":[]}]}`:                                   false,
		`{"data":[{"index":0,"embedding":"AACA"},{"index":1,"embedding":"AACA"}]}`:                           false,
		`{"error":{"message":"none"}}`:                                                                       false,
	} {
		vectors, err := openai.Compatible.ReadVectors(strings.NewReader(text), 2)
		if fits != (err == nil) {
			t.Errorf("%s: %v", text, err)
		}
		if fits && (vectors.Vectors[0][1] != 2 || vectors.Vectors[1][0] != 3 || numbers(vectors.Tokens) != "3 0") {
			t.Errorf("vectors %+v", vectors)
		}
	}
}

func TestScores(t *testing.T) {
	const (
		best = `{"index":1,"relevance_score":0.9,"document":{"text":"b"}}`
		last = `{"index":0,"relevance_score":-2e-3}`
	)
	for text, tokens := range map[string]string{
		`{"results":[` + best + `,` + last + `],"usage":{"prompt_tokens":5,"total_tokens":5}}`: "5 0",
		`{"results":[` + best + `,` + last + `]}`:                                              "none",
		`{"results":[` + best + `,` + last + `],"usage":{"total_tokens":-1}}`:                  "",
		`{"results":[` + best + `]}`:                                                           "",
		`{"results":[` + best + `,` + best + `]}`:                                              "",
		`{"results":[` + best + `,{"index":2,"relevance_score":0.1}]}`:                         "",
		`{"results":[` + best + `,{"index":0}]}`:                                               "",
		`{"results":[` + best + `,{"index":0,"relevance_score":"high"}]}`:                      "",
		`{"error":{"message":"none"}}`:                                                         "",
	} {
		scores, err := openai.Compatible.ReadScores(strings.NewReader(text), 2)
		if (tokens == "") != (err != nil) {
			t.Errorf("%s: %v", text, err)
		}
		if err == nil && (!slices.Equal(scores.Scores, []float64{-0.002, 0.9}) || numbers(scores.Tokens) != tokens) {
			t.Errorf("%s: %+v", text, scores)
		}
	}
}

// noForm fits no name, so that every name is made anew.
var noForm = regexp.MustCompile(`^$`)

// numbers writes tokens as a text.
func numbers(tokens *calls.Tokens) string {
	if tokens == nil {
		return "none"
	}
	return fmt.Sprintf("%d %d", tokens.Input, tokens.Output)
}
