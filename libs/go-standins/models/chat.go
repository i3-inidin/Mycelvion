// The interface of OpenAI: /chat/completions as a stream, and /embeddings.

package models

import (
	"encoding/json/v2"
	"slices"
	"strings"
)

// readChat reads a call.
func readChat(body []byte) (call, error) {
	var asked struct {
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
	if err := json.Unmarshal(body, &asked); err != nil {
		return call{}, err
	}
	read := call{model: asked.Model, schema: asked.ResponseFormat.JSONSchema.Schema, inputs: asked.Input}
	for _, each := range asked.Messages {
		read.messages = append(read.messages, each.Content)
	}
	if len(asked.Tools) > 0 {
		read.tool, read.parameters = asked.Tools[0].Function.Name, asked.Tools[0].Function.Parameters
	}
	return read, nil
}

// vectors returns a vector of three numbers for each input, in the opposite order: the interface gives
// their numbers and promises no order.
func (c call) vectors() map[string]any {
	data := make([]map[string]any, 0, len(c.inputs))
	tokens := 0
	for index, text := range slices.Backward(c.inputs) {
		words := len(strings.Fields(text))
		tokens += words
		data = append(data, map[string]any{
			"index": index, "embedding": []float64{float64(len(text)), float64(words), 0.5},
		})
	}
	return map[string]any{"data": data, "usage": map[string]any{"prompt_tokens": tokens, "total_tokens": tokens}}
}

// chat implements voice.
type chat struct{ *stream }

func (c chat) begin(int) {}

func (c chat) say(word string) { c.piece(map[string]any{"content": word}, nil) }

// propose sends the arguments in two pieces.
func (c chat) propose(name, arguments string) {
	half := len(arguments) / 2
	c.piece(map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
		"index": 0, "id": "call_" + name, "type": "function",
		"function": map[string]any{"name": name, "arguments": arguments[:half]},
	}}}, nil)
	c.piece(map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "function": map[string]any{"arguments": arguments[half:]},
	}}}, nil)
}

func (c chat) end(proposed bool, read, written int) {
	reason := "stop"
	if proposed {
		reason = "tool_calls"
	}
	c.piece(map[string]any{}, reason)
	c.send(map[string]any{"choices": []any{}, "usage": map[string]any{
		"prompt_tokens": read, "completion_tokens": written,
	}})
	c.write("data: [DONE]")
}

// piece sends what is added to the answer, and with the last one how it has ended.
func (c chat) piece(delta map[string]any, reason any) {
	c.send(map[string]any{
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": reason}}, "usage": nil,
	})
}
