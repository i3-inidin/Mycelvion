// Calls for text, as one answer or as a stream of events (K10 LLD 2.2 and 3.5).

package api

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// signPause is the time between two signs of life while a model is silent (K10 LLD 2.2).
const signPause = 5 * time.Second

// generationRequest is GenerationRequest in the contract.
type generationRequest struct {
	Task            string          `json:"task"`
	DataClass       string          `json:"data_class"`
	Routing         string          `json:"routing"`
	Messages        []message       `json:"messages"`
	Context         []calls.Passage `json:"context"`
	Tools           []calls.Tool    `json:"tools"`
	MaxOutputTokens int             `json:"max_output_tokens"`
	Temperature     *float64        `json:"temperature"`
	Stream          bool            `json:"stream"`
	ResponseFormat  *calls.Format   `json:"response_format"`
}

// message is a message as a caller sends it: the content is a text or a list of parts.
type message struct {
	Role       string           `json:"role"`
	Content    jsontext.Value   `json:"content"`
	ToolCalls  []calls.ToolCall `json:"tool_calls"`
	ToolCallID string           `json:"tool_call_id"`
}

// generationEnd is GenerationEnd in the contract, generationResult its counterpart without a stream.
type (
	generationEnd struct {
		Model        string           `json:"model"`
		Provider     string           `json:"provider"`
		FinishReason string           `json:"finish_reason"`
		Usage        calls.Usage      `json:"usage"`
		Masked       bool             `json:"masked"`
		Fallbacks    int              `json:"fallbacks"`
		Evidence     wire.EvidenceRef `json:"evidence"`
	}
	generationResult struct {
		generationEnd
		Output    []calls.Message  `json:"output"`
		ToolCalls []calls.ToolCall `json:"tool_calls,omitzero"`
	}
)

// text returns the content of a message. The texts of its parts are joined by line breaks. K10 cannot
// get an image yet (K10 LLD 10, L10-5).
func (m message) text() (string, error) {
	if m.Content.Kind() == '"' {
		var text string
		err := json.Unmarshal(m.Content, &text)
		return text, err
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(m.Content, &parts); err != nil {
		return "", err
	}
	texts := make([]string, len(parts))
	for index, part := range parts {
		if part.Type != "text" {
			return "", Catalogue.New("unavailable.not_built")
		}
		texts[index] = part.Text
	}
	return strings.Join(texts, "\n"), nil
}

// question returns what the models get, or why K10 does not hand it on.
func (r generationRequest) question() (calls.Question, error) {
	longest := routing.LimitsOf(r.Task).Output
	switch {
	case r.Task == "image":
		return calls.Question{}, Catalogue.New("unavailable.not_built")
	case longest == 0:
		return calls.Question{}, unfit(fmt.Sprintf("the task type %s has an operation of its own", r.Task))
	}
	question := calls.Question{
		Messages: make([]calls.Message, len(r.Messages)), Tools: r.Tools, Temperature: r.Temperature,
		MaxOutputTokens: cmp.Or(r.MaxOutputTokens, longest), ResponseFormat: r.ResponseFormat,
	}
	for index, each := range r.Messages {
		text, err := each.text()
		if err != nil {
			return calls.Question{}, err
		}
		question.Messages[index] = calls.Message{
			Role: each.Role, Content: text, ToolCalls: each.ToolCalls, ToolCallID: each.ToolCallID,
		}
	}
	if fault := question.Fault(); fault != "" {
		return calls.Question{}, unfit(fault)
	}
	return question.With(r.Context), nil
}

// unfit refuses a request that has the form of the contract and still makes no sense.
func unfit(why string) error { return Catalogue.New("invalid.request", problem.WithDetail(why)) }

// generate lets a model answer. Everything that can refuse the call without a provider happens before
// a stream begins (K10 LLD 2.2).
func (d *desk) generate(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted generationRequest
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	question, err := wanted.question()
	if err != nil {
		return nil, err
	}
	session, err := decision.SessionOf(request.Call, request.Header)
	if err != nil {
		return nil, unfit(err.Error())
	}
	if wanted.Stream {
		// The token of a step counts once, so it must not be lost for want of a place.
		if err := request.TakeStream(); err != nil {
			return nil, err
		}
	}
	plan, err := d.plan(ctx, request, routing.Call{
		Task: wanted.Task, DataClass: wanted.DataClass, Hint: wanted.Routing, Session: (*routing.Session)(session),
		Features: question.Features(), Input: question.Tokens(), Output: question.MaxOutputTokens,
	})
	if err != nil {
		return nil, err
	}
	if wanted.Stream {
		return server.Stream(func(events *server.Events) error { return d.stream(events, plan, question) }), nil
	}
	ctx, end := server.WhileOpen(ctx, d.gate, request.Call)
	defer end()
	answer, done, err := d.engine.Generate(ctx, plan, question, nil)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, generationResult{
		ended(answer, done), []calls.Message{answer.Message}, answer.Message.ToolCalls,
	}), nil
}

// stream sends the answer as it comes. What it returns as an error is the event error, which takes
// back all that was sent.
func (d *desk) stream(events *server.Events, plan *calls.Plan, question calls.Question) error {
	events.StayAlive(signPause)
	answer, done, err := d.engine.Generate(events.Context(), plan, question, func(part calls.Part) error {
		if part.ToolCall != nil {
			return events.Send("tool_call", part.ToolCall)
		}
		return events.Send("delta", map[string]string{"text": part.Text})
	})
	if err != nil {
		return err
	}
	return events.Send("done", ended(answer, done))
}

// ended returns what a caller learns about a complete answer.
func ended(answer *calls.Answer, done *calls.Done) generationEnd {
	return generationEnd{
		done.Model, done.Provider, answer.FinishReason, done.Usage, done.Masked, done.Fallbacks, done.Evidence,
	}
}
