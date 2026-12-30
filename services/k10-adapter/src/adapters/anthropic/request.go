// Package anthropic speaks the Messages interface of Anthropic (K10 LLD 1.2, the family anthropic).
package anthropic

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

const (
	// version of the interface. Since this one no model takes a temperature.
	version = "2026-10-21"

	user, assistant = "user", "assistant"
	// The kinds of blocks that a message can have here.
	text, toolUse, toolResult = "text", "tool_use", "tool_result"

	callIDLength = 40
)

// callID is the form of the names of tool calls.
var callID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var (
	errTemperature = errors.New("the interface takes no temperature")
	errNoVectors   = errors.New("the interface has no vectors")
)

// Family is the interface.
type Family struct{}

// question is the body of a call for text.
type question struct {
	Model        string        `json:"model"`
	MaxTokens    int           `json:"max_tokens"`
	System       string        `json:"system,omitzero"`
	Messages     []message     `json:"messages"`
	Tools        []tool        `json:"tools,omitzero"`
	OutputConfig *outputConfig `json:"output_config,omitzero"`
	Stream       bool          `json:"stream"`
}

// message is one turn of the conversation.
type message struct {
	Role    string  `json:"role"`
	Content []block `json:"content"`
}

// block is a part of a message: a text, a proposal of the model, or the answer to one.
type block struct {
	Type      string         `json:"type"`
	Text      string         `json:"text,omitzero"`
	ID        string         `json:"id,omitzero"`
	Name      string         `json:"name,omitzero"`
	Input     jsontext.Value `json:"input,omitzero"`
	ToolUseID string         `json:"tool_use_id,omitzero"`
	Content   string         `json:"content,omitzero"`
}

// tool is an action the model may propose.
type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitzero"`
	InputSchema jsontext.Value `json:"input_schema"`
}

// outputConfig holds the model to a schema.
type outputConfig struct {
	Format format `json:"format"`
}

type format struct {
	Type   string         `json:"type"`
	Schema jsontext.Value `json:"schema"`
}

// Credential implements calls.Family.
func (Family) Credential(value string) (name, content string) { return "x-api-key", value }

// Generate implements calls.Family.
func (Family) Generate(call calls.Generation) (calls.Request, error) {
	if call.Temperature != nil {
		return calls.Request{}, errTemperature
	}
	body := question{Model: call.Target.Model, MaxTokens: call.MaxOutputTokens, Stream: true}
	body.System, body.Messages = conversation(call.Messages)
	for _, each := range call.Tools {
		body.Tools = append(body.Tools, tool{each.Name, each.Description, each.Parameters})
	}
	if form := call.ResponseFormat; form != nil && form.Type == calls.JSONSchema {
		body.OutputConfig = &outputConfig{format{calls.JSONSchema, form.Schema}}
	}
	written, err := json.Marshal(body, json.Deterministic(true))
	if err != nil {
		return calls.Request{}, fmt.Errorf("write the request: %w", err)
	}
	return calls.Request{
		Path: "/messages", Header: map[string]string{"anthropic-version": version}, Body: written,
	}, nil
}

// conversation turns messages into the form of the interface. Instructions have a place of their own
// there. The answers to all proposals of a message belong into the next one, and before any text, so
// messages of one role that follow each other become one.
func conversation(messages []calls.Message) (system string, turns []message) {
	var instructions []string
	for _, each := range messages {
		if each.Role == "system" {
			instructions = append(instructions, each.Content)
			continue
		}
		role, blocks := user, blocksOf(each)
		if each.Role == assistant {
			role = assistant
		}
		if last := len(turns) - 1; last >= 0 && turns[last].Role == role {
			turns[last].Content = append(turns[last].Content, blocks...)
			continue
		}
		turns = append(turns, message{role, blocks})
	}
	return strings.Join(instructions, "\n\n"), turns
}

// blocksOf returns the parts of a message.
func blocksOf(from calls.Message) []block {
	if from.ToolCallID != "" {
		return []block{{
			Type: toolResult, ToolUseID: calls.CallID(from.ToolCallID, callID, callIDLength), Content: from.Content,
		}}
	}
	var blocks []block
	if from.Content != "" || len(from.ToolCalls) == 0 {
		blocks = append(blocks, block{Type: text, Text: from.Content})
	}
	for _, each := range from.ToolCalls {
		blocks = append(blocks, block{
			Type: toolUse, ID: calls.CallID(each.ID, callID, callIDLength), Name: each.Name, Input: each.Arguments,
		})
	}
	return blocks
}

// Embed implements calls.Family.
func (Family) Embed(calls.Embedding) (calls.Request, error) { return calls.Request{}, errNoVectors }
