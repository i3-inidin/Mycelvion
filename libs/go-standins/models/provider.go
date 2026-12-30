// Package models plays a provider of models with the interface of OpenAI. The same question always gets
// the same answer, so that a test can say what has to come out, and the provider can also do what
// providers do wrong. Who serves the handler decides where, and with which certificate.
package models

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Models that do not just answer. A model with the name status-<number> refuses every call with that
// status and repeats the question in its message. Every other name is that of a model that answers: it
// repeats the last message, or makes the smallest document that fits the schema of the call.
const (
	// CallsTool proposes a call of the first tool, with the smallest arguments the tool takes.
	CallsTool = "calls-tool"
	// Hesitates never accepts a call.
	Hesitates = "hesitates"
	// Silent says nothing more after its first word.
	Silent = "silent"
	// BreaksOff loses the connection after its first word.
	BreaksOff = "breaks-off"
)

// retryAfter is when a model that refuses says that it can be asked again.
const retryAfter = 7 * time.Second

// Question is a call as the provider got it.
type Question struct {
	Path   string
	Header http.Header
	Body   string
}

// Provider is the handler. Left gets the name of a model that waits when its caller has gone.
type Provider struct {
	Left chan string

	mu        sync.Mutex
	accepts   string
	questions []Question
}

// New returns a provider that takes one credential, or without one every call.
func New(accepts string) *Provider {
	return &Provider{Left: make(chan string, 16), accepts: accepts}
}

// Accept replaces the credential.
func (p *Provider) Accept(accepts string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.accepts = accepts
}

// Questions returns all calls so far.
func (p *Provider) Questions() []Question {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.questions)
}

// call is the part of a question that decides about the answer.
type call struct {
	Model    string `json:"model"`
	Messages []struct {
		Content string `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Function struct {
			Name       string         `json:"name"`
			Parameters map[string]any `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
	ResponseFormat struct {
		JSONSchema struct {
			Schema map[string]any `json:"schema"`
		} `json:"json_schema"`
	} `json:"response_format"`
	Input []string `json:"input"`
}

// ServeHTTP implements http.Handler.
func (p *Provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	p.mu.Lock()
	accepts := p.accepts
	p.questions = append(p.questions, Question{r.URL.Path, r.Header.Clone(), string(body)})
	p.mu.Unlock()
	var asked call
	if err := json.Unmarshal(body, &asked); err != nil {
		refuse(w, http.StatusBadRequest, string(body))
		return
	}
	if accepts != "" && r.Header.Get("Authorization") != "Bearer "+accepts {
		refuse(w, http.StatusUnauthorized, asked.text())
		return
	}
	if name, isStatus := strings.CutPrefix(asked.Model, "status-"); isStatus {
		status, _ := strconv.Atoi(name)
		refuse(w, status, asked.text())
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/embeddings"):
		write(w, http.StatusOK, asked.vectors())
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		p.speak(w, r, asked)
	default:
		refuse(w, http.StatusNotFound, r.URL.Path)
	}
}

// refuse answers with an error in the form of the interface. Its message repeats what was asked, as
// those of real providers do.
func refuse(w http.ResponseWriter, status int, repeated string) {
	w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter/time.Second)))
	w.Header().Set("Location", "https://elsewhere.example.org/")
	write(w, status, map[string]any{"error": map[string]any{
		"type": "refused_for_test", "param": "messages[0].content", "code": nil, "message": "Not possible: " + repeated,
	}})
}

// write sends a JSON document. A caller that has gone gets nothing.
func write(w http.ResponseWriter, status int, document any) {
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(text)
}

// text returns the last message.
func (c call) text() string {
	if len(c.Messages) == 0 {
		return ""
	}
	return c.Messages[len(c.Messages)-1].Content
}

// words counts the words of all messages, which are the tokens of this provider.
func (c call) words() int {
	count := 0
	for _, each := range c.Messages {
		count += len(strings.Fields(each.Content))
	}
	return count
}

// vectors returns a vector of three numbers for each input, in the opposite order: the interface gives
// their numbers and promises no order.
func (c call) vectors() map[string]any {
	data := make([]map[string]any, 0, len(c.Input))
	tokens := 0
	for index, text := range slices.Backward(c.Input) {
		words := len(strings.Fields(text))
		tokens += words
		data = append(data, map[string]any{
			"index": index, "embedding": []float64{float64(len(text)), float64(words), 0.5},
		})
	}
	return map[string]any{"data": data, "usage": map[string]any{"prompt_tokens": tokens, "total_tokens": tokens}}
}

// speak streams an answer.
func (p *Provider) speak(w http.ResponseWriter, r *http.Request, asked call) {
	if asked.Model == Hesitates {
		p.wait(r, asked.Model)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	out := &stream{w, http.NewResponseController(w)}
	reason, answer := "stop", "You said: "+asked.text()
	if schema := asked.ResponseFormat.JSONSchema.Schema; schema != nil {
		answer = documentFor(schema)
	}
	if asked.Model == CallsTool && len(asked.Tools) > 0 {
		reason, answer = "tool_calls", ""
		tool := asked.Tools[0].Function
		out.call(tool.Name, documentFor(tool.Parameters))
	}
	for _, word := range strings.SplitAfter(answer, " ") {
		out.piece(map[string]any{"content": word}, nil)
		switch asked.Model {
		case Silent:
			p.wait(r, asked.Model)
			return
		case BreaksOff:
			panic(http.ErrAbortHandler)
		}
	}
	out.piece(map[string]any{}, reason)
	out.send(map[string]any{"choices": []any{}, "usage": map[string]any{
		"prompt_tokens": asked.words(), "completion_tokens": len(strings.Fields(answer)),
	}})
	out.write("[DONE]")
}

// wait lasts until the caller has gone.
func (p *Provider) wait(r *http.Request, model string) {
	<-r.Context().Done()
	p.Left <- model
}

// stream writes pieces of an answer.
type stream struct {
	w          http.ResponseWriter
	controller *http.ResponseController
}

// call proposes a tool call, its arguments in two pieces.
func (s *stream) call(name, arguments string) {
	half := len(arguments) / 2
	s.piece(map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
		"index": 0, "id": "call_" + name, "type": "function",
		"function": map[string]any{"name": name, "arguments": arguments[:half]},
	}}}, nil)
	s.piece(map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "function": map[string]any{"arguments": arguments[half:]},
	}}}, nil)
}

// piece sends what is added to the answer, and with the last one how it has ended.
func (s *stream) piece(delta map[string]any, reason any) {
	s.send(map[string]any{
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": reason}}, "usage": nil,
	})
}

// send writes a document as one event.
func (s *stream) send(document any) {
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	s.write(string(text))
}

// write sends one event at once. When the caller has gone, the next wait or the end of the answer
// notices it.
func (s *stream) write(text string) {
	_, _ = fmt.Fprintf(s.w, "data: %s\n\n", text)
	_ = s.controller.Flush()
}
