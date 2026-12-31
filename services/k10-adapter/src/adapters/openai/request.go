// Package openai speaks the interface that OpenAI has introduced and that many other providers and
// model servers share: /chat/completions and /embeddings (K10 LLD 1.2, the families openai-compatible
// and mistral). For scores it speaks /rerank, which several model servers have in the same form.
package openai

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"

	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

// formName is the name every schema of an answer gets; the interface wants one.
const formName = "answer"

var errNoScores = errors.New("the interface has no scores")

// Family is the interface in the words of one group of providers.
type Family struct {
	// mistral says that the longest answer has its older name and that a stream reports its tokens
	// without being asked.
	mistral bool
	// callID is the form of the names of tool calls, and callIDLength their greatest length.
	callID       *regexp.Regexp
	callIDLength int
}

var (
	// Compatible is the interface as OpenAI describes it now.
	Compatible = &Family{callID: regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`), callIDLength: 40}
	// Mistral is the interface as Mistral describes it.
	Mistral = &Family{mistral: true, callID: regexp.MustCompile(`^[A-Za-z0-9]{9}$`), callIDLength: 9}
)

// chat is the body of a call for text.
type chat struct {
	Model               string          `json:"model"`
	Messages            []message       `json:"messages"`
	Tools               []tool          `json:"tools,omitzero"`
	MaxCompletionTokens int             `json:"max_completion_tokens,omitzero"`
	MaxTokens           int             `json:"max_tokens,omitzero"`
	Temperature         *float64        `json:"temperature,omitzero"`
	ResponseFormat      *responseFormat `json:"response_format,omitzero"`
	Stream              bool            `json:"stream"`
	StreamOptions       *streamOptions  `json:"stream_options,omitzero"`
}

// message is one message of the conversation.
type message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []proposed `json:"tool_calls,omitzero"`
	ToolCallID string     `json:"tool_call_id,omitzero"`
}

// proposed is a tool call of an earlier answer. The interface wants its arguments as a text.
type proposed struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Function calledFunction `json:"function"`
}

type calledFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// tool is an action the model may propose.
type tool struct {
	Type     string          `json:"type"`
	Function offeredFunction `json:"function"`
}

type offeredFunction struct {
	Name        string `json:"name"`
	Description string `json:"description,omitzero"`
	Parameters  any    `json:"parameters"`
}

type responseFormat struct {
	Type       string      `json:"type"`
	JSONSchema namedSchema `json:"json_schema"`
}

// namedSchema is a schema to which the provider holds the model strictly.
type namedSchema struct {
	Name   string `json:"name"`
	Schema any    `json:"schema"`
	Strict bool   `json:"strict"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// embeddings is the body of a call for vectors.
type embeddings struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

// ranking is the body of a call for scores. Servers repeat the documents unless they are told not to.
type ranking struct {
	Model           string   `json:"model"`
	Query           string   `json:"query"`
	Documents       []string `json:"documents"`
	ReturnDocuments bool     `json:"return_documents"`
}

// Credential implements calls.Family.
func (f *Family) Credential(value string) (name, content string) {
	return "Authorization", "Bearer " + value
}

// Generate implements calls.Family.
func (f *Family) Generate(call calls.Generation) (calls.Request, error) {
	body := chat{
		Model: call.Target.Model, Messages: make([]message, len(call.Messages)),
		Temperature: call.Temperature, Stream: true,
	}
	for index, each := range call.Messages {
		body.Messages[index] = f.message(each)
	}
	for _, each := range call.Tools {
		body.Tools = append(body.Tools, tool{
			Type: "function", Function: offeredFunction{each.Name, each.Description, each.Parameters},
		})
	}
	if f.mistral {
		body.MaxTokens = call.MaxOutputTokens
	} else {
		body.MaxCompletionTokens = call.MaxOutputTokens
		body.StreamOptions = &streamOptions{IncludeUsage: true}
	}
	if form := call.ResponseFormat; form != nil && form.Type == calls.JSONSchema {
		body.ResponseFormat = &responseFormat{
			Type: calls.JSONSchema, JSONSchema: namedSchema{Name: formName, Schema: form.Schema, Strict: true},
		}
	}
	return request("/chat/completions", body)
}

// message turns a message into the form of the interface.
func (f *Family) message(from calls.Message) message {
	made := message{Role: from.Role, Content: from.Content}
	for _, each := range from.ToolCalls {
		made.ToolCalls = append(made.ToolCalls, proposed{
			ID: calls.CallID(each.ID, f.callID, f.callIDLength), Type: "function",
			Function: calledFunction{each.Name, string(each.Arguments)},
		})
	}
	if from.ToolCallID != "" {
		made.ToolCallID = calls.CallID(from.ToolCallID, f.callID, f.callIDLength)
	}
	return made
}

// Embed implements calls.Family.
func (f *Family) Embed(call calls.Embedding) (calls.Request, error) {
	return request("/embeddings", embeddings{call.Target.Model, call.Inputs})
}

// Rerank implements calls.Family.
func (f *Family) Rerank(call calls.Reranking) (calls.Request, error) {
	if f.mistral {
		return calls.Request{}, errNoScores
	}
	return request("/rerank", ranking{Model: call.Target.Model, Query: call.Query, Documents: call.Documents})
}

// request writes the body of a call.
func request(path string, body any) (calls.Request, error) {
	text, err := json.Marshal(body, json.Deterministic(true))
	if err != nil {
		return calls.Request{}, fmt.Errorf("write the request: %w", err)
	}
	return calls.Request{Path: path, Body: text}, nil
}
