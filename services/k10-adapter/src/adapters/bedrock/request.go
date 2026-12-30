// Package bedrock speaks the interface Converse of AWS Bedrock (K10 LLD 1.2, the family bedrock).
package bedrock

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

const callIDLength = 40

// callID is the form of the names of tool calls.
var callID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

var errNoVectors = errors.New("the interface has no vectors")

// Family is the interface. The credential is an API key of Bedrock.
type Family struct{}

// question is the body of a call for text. The model is in the path.
type question struct {
	System          []text        `json:"system,omitzero"`
	Messages        []message     `json:"messages"`
	InferenceConfig inference     `json:"inferenceConfig"`
	ToolConfig      *toolConfig   `json:"toolConfig,omitzero"`
	OutputConfig    *outputConfig `json:"outputConfig,omitzero"`
}

type text struct {
	Text string `json:"text"`
}

// message is one turn of the conversation.
type message struct {
	Role    string  `json:"role"`
	Content []block `json:"content"`
}

// block is a part of a message and has one member: a text, a proposal of the model, or the answer to one.
type block struct {
	Text       *string     `json:"text,omitzero"`
	ToolUse    *toolUse    `json:"toolUse,omitzero"`
	ToolResult *toolResult `json:"toolResult,omitzero"`
}

type toolUse struct {
	ID    string         `json:"toolUseId"`
	Name  string         `json:"name"`
	Input jsontext.Value `json:"input"`
}

type toolResult struct {
	ID      string `json:"toolUseId"`
	Content []text `json:"content"`
}

type inference struct {
	MaxTokens   int      `json:"maxTokens"`
	Temperature *float64 `json:"temperature,omitzero"`
}

// toolConfig has the actions that the model may propose.
type toolConfig struct {
	Tools []tool `json:"tools"`
}

type tool struct {
	Spec toolSpec `json:"toolSpec"`
}

type toolSpec struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitzero"`
	InputSchema inputSchema `json:"inputSchema"`
}

type inputSchema struct {
	JSON jsontext.Value `json:"json"`
}

// outputConfig holds the model to a schema, which the interface wants as a text.
type outputConfig struct {
	TextFormat textFormat `json:"textFormat"`
}

type textFormat struct {
	Type      string    `json:"type"`
	Structure structure `json:"structure"`
}

type structure struct {
	JSONSchema jsonSchema `json:"jsonSchema"`
}

type jsonSchema struct {
	Schema string `json:"schema"`
}

// Credential implements calls.Family.
func (Family) Credential(value string) (name, content string) {
	return "Authorization", "Bearer " + value
}

// Generate implements calls.Family.
func (Family) Generate(call calls.Generation) (calls.Request, error) {
	body := question{InferenceConfig: inference{call.MaxOutputTokens, call.Temperature}}
	instructions, turns := calls.Turns(call.Messages)
	for _, each := range instructions {
		body.System = append(body.System, text{each})
	}
	for _, turn := range turns {
		role, blocks := "user", []block{}
		if turn.Assistant {
			role = "assistant"
		}
		for _, each := range turn.Messages {
			blocks = append(blocks, blocksOf(each)...)
		}
		body.Messages = append(body.Messages, message{role, blocks})
	}
	if len(call.Tools) > 0 {
		body.ToolConfig = &toolConfig{}
	}
	for _, each := range call.Tools {
		spec := toolSpec{each.Name, each.Description, inputSchema{each.Parameters}}
		body.ToolConfig.Tools = append(body.ToolConfig.Tools, tool{spec})
	}
	if form := call.ResponseFormat; form != nil && form.Type == calls.JSONSchema {
		wanted := structure{jsonSchema{string(form.Schema)}}
		body.OutputConfig = &outputConfig{textFormat{calls.JSONSchema, wanted}}
	}
	written, err := json.Marshal(body, json.Deterministic(true))
	if err != nil {
		return calls.Request{}, fmt.Errorf("write the request: %w", err)
	}
	return calls.Request{Path: "/model/" + url.PathEscape(call.Target.Model) + "/converse-stream", Body: written}, nil
}

// blocksOf returns the parts of a message.
func blocksOf(from calls.Message) []block {
	if from.ToolCallID != "" {
		result := toolResult{ID: calls.CallID(from.ToolCallID, callID, callIDLength)}
		if from.Content != "" {
			result.Content = []text{{from.Content}}
		}
		return []block{{ToolResult: &result}}
	}
	var blocks []block
	if from.Content != "" || len(from.ToolCalls) == 0 {
		blocks = append(blocks, block{Text: &from.Content})
	}
	for _, each := range from.ToolCalls {
		id := calls.CallID(each.ID, callID, callIDLength)
		blocks = append(blocks, block{ToolUse: &toolUse{id, each.Name, each.Arguments}})
	}
	return blocks
}

// Embed implements calls.Family. Every model for vectors has a form of its own at this provider.
func (Family) Embed(calls.Embedding) (calls.Request, error) { return calls.Request{}, errNoVectors }
