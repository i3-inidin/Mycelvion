// Tests of the simulated provider. Tests of other units rely on these answers.

package models_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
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
	if got := len(provider.Questions()); got != 4 {
		t.Errorf("%d questions", got)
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
