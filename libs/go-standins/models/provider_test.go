// Tests of the simulated provider. Tests of other units rely on these answers.

package models_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-standins/models"
)

// ask returns the answer of a provider to one call.
func ask(provider *models.Provider, path, shown, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+shown)
	answer := httptest.NewRecorder()
	provider.ServeHTTP(answer, request)
	return answer
}

// said returns the text of a stream that has come to its end, or how the stream looks.
func said(t *testing.T, answer *httptest.ResponseRecorder) string {
	t.Helper()
	stream, ended := strings.CutSuffix(answer.Body.String(), "data: [DONE]\n\n")
	if !ended {
		return answer.Body.String()
	}
	text := ""
	for event := range strings.SplitSeq(strings.TrimSpace(stream), "\n\n") {
		var piece struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(event, "data: ")), &piece); err != nil {
			t.Fatal(err)
		}
		for _, each := range piece.Choices {
			text += each.Delta.Content
		}
	}
	return text
}

func TestTheSameQuestionGetsTheSameAnswer(t *testing.T) {
	provider := models.New("first")
	const chat = "/v1/chat/completions"
	for range 2 {
		if got := said(t, ask(provider, chat, "first", `{"model":"any","messages":[{"content":"Good day"}]}`)); got !=
			"You said: Good day" {
			t.Errorf("answer %q", got)
		}
	}
	if got := said(t, ask(provider, chat, "first", `{"model":"any","response_format":{"json_schema":{"schema":
		{"type":"object","required":["n","s"],"properties":{"n":{"type":"integer","minimum":3},
		"s":{"type":"string","minLength":6},"o":{"type":"boolean"}}}}}}`)); got != `{"n":3,"s":"textxx"}` {
		t.Errorf("document %q", got)
	}
	vectors := ask(provider, "/v1/embeddings", "first", `{"model":"any","input":["a b","c"]}`).Body.String()
	if expected := `{"data":[{"embedding":[1,1,0.5],"index":1},{"embedding":[3,2,0.5],"index":0}],` +
		`"usage":{"prompt_tokens":3,"total_tokens":3}}`; vectors != expected {
		t.Errorf("vectors %s", vectors)
	}
	scores := ask(provider, "/v1/rerank", "first", `{"model":"any","query":"a b","documents":["b","b a c",""]}`).
		Body.String()
	if expected := `{"results":[{"index":1,"relevance_score":1},{"index":0,"relevance_score":0.5},` +
		`{"index":2,"relevance_score":0}],"usage":{"prompt_tokens":10,"total_tokens":10}}`; scores != expected {
		t.Errorf("scores %s", scores)
	}
	if got := len(provider.Questions()); got != 5 {
		t.Errorf("%d questions", got)
	}
}

func TestAModelCanLearn(t *testing.T) {
	provider := models.New("")
	provider.Teach("taught", func(messages []string, schema map[string]any) (string, bool) {
		return `{"n": ` + messages[0] + `}`, schema["title"] == "known"
	})
	const smallest = `{"n":3}`
	for name, test := range map[string]struct{ model, title, expected string }{
		"what it has learned":      {"taught", "known", `{"n": 7}`},
		"what it has not learned":  {"taught", "other", smallest},
		"what another model knows": {"any", "known", smallest},
	} {
		body := `{"model":"` + test.model + `","messages":[{"content":"7"}],"response_format":{"json_schema":` +
			`{"schema":{"title":"` + test.title + `","type":"object","required":["n"],` +
			`"properties":{"n":{"type":"integer","minimum":3}}}}}}`
		if got := said(t, ask(provider, "/v1/chat/completions", "", body)); got != test.expected {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// Over the interface of Anthropic every block of an answer has a beginning and an end.
func TestTheOtherInterface(t *testing.T) {
	provider := models.New("first")
	const begun = "message_start content_block_start ping content_block_delta content_block_delta " +
		"content_block_stop "
	for body, expected := range map[string]string{
		`{"model":"any","messages":[{"content":[{"text":"Good"},{"content":"day"}]}]}`: begun +
			"content_block_start " + strings.Repeat("content_block_delta ", 4) +
			"content_block_stop message_delta message_stop",
		`{"model":"calls-tool","tools":[{"name":"f","input_schema":{"type":"object"}}]}`: begun +
			"content_block_start content_block_delta content_block_delta " +
			"content_block_stop message_delta message_stop",
	} {
		request := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
		request.Header.Set("X-Api-Key", "first")
		answer := httptest.NewRecorder()
		provider.ServeHTTP(answer, request)
		var kinds []string
		for line := range strings.Lines(answer.Body.String()) {
			if kind, named := strings.CutPrefix(strings.TrimSpace(line), "event: "); named {
				kinds = append(kinds, kind)
			}
		}
		if got := strings.Join(kinds, " "); answer.Code != http.StatusOK || got != expected {
			t.Errorf("%s: status %d, events %s", body, answer.Code, got)
		}
	}
}

// kindOfFrame finds the kind of an event, which stands between two other headers of its frame.
var kindOfFrame = regexp.MustCompile(`:event-type\x07\x00.([A-Za-z]+)\x0d:content-type`)

// Over the interface of Bedrock the address names the model, and every event is a frame.
func TestFrames(t *testing.T) {
	provider := models.New("first")
	for name, test := range map[string]struct{ body, expected string }{
		"any": {`{"messages":[{"content":[{"text":"Good"},{"toolResult":{"content":[{"text":"day"}]}}]}]}`,
			strings.Repeat("contentBlockDelta ", 4) + "contentBlockStop"},
		"calls-tool": {`{"toolConfig":{"tools":[{"toolSpec":{"name":"f","inputSchema":{"json":{"type":"object"}}}}]}}`,
			"contentBlockStart contentBlockDelta contentBlockDelta contentBlockStop"},
		"arn:aws:bedrock:eu-north-1::some%2Fmodel": {
			`{"outputConfig":{"textFormat":{"structure":{"jsonSchema":{"schema":"{\"type\":\"object\"}"}}}}}`,
			"contentBlockDelta contentBlockStop"},
	} {
		answer := ask(provider, "/model/"+name+"/converse-stream", "first", test.body)
		var kinds []string
		for _, found := range kindOfFrame.FindAllSubmatch(answer.Body.Bytes(), -1) {
			kinds = append(kinds, string(found[1]))
		}
		expected := "messageStart contentBlockDelta contentBlockDelta contentBlockStop " + test.expected +
			" messageStop metadata"
		if got := strings.Join(kinds, " "); answer.Code != http.StatusOK || got != expected {
			t.Errorf("%s: status %d, events %s", name, answer.Code, got)
		}
	}
}

func TestWhatTheProviderRefuses(t *testing.T) {
	provider := models.New("first")
	for _, test := range []struct {
		path, shown, body string
		status            int
	}{
		{"/v1/chat/completions", "second", `{"model":"any"}`, http.StatusUnauthorized},
		{"/v1/chat/completions", "first", `{"model":"status-429"}`, http.StatusTooManyRequests},
		{"/model/status-503/converse-stream", "first", `{}`, http.StatusServiceUnavailable},
		{"/v1/chat/completions", "first", `no question`, http.StatusBadRequest},
		{"/v1/other", "first", `{"model":"any"}`, http.StatusNotFound},
	} {
		answer := ask(provider, test.path, test.shown, test.body)
		if answer.Code != test.status || answer.Header().Get("Retry-After") != "7" {
			t.Errorf("%s with %s: status %d", test.path, test.body, answer.Code)
		}
	}
	provider.Accept("second")
	if answer := ask(provider, "/v1/embeddings", "second", `{"model":"any"}`); answer.Code != http.StatusOK {
		t.Errorf("the new credential gets status %d", answer.Code)
	}
}
