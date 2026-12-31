// The interface of OpenAI: /chat/completions as a stream, and /embeddings. The interface /rerank, which
// model servers have beside it, is here too.

package models

import (
	"cmp"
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
		Input     []string `json:"input"`
		Query     string   `json:"query"`
		Documents []string `json:"documents"`
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		return call{}, err
	}
	read := call{
		model: asked.Model, schema: asked.ResponseFormat.JSONSchema.Schema, inputs: asked.Input,
		query: asked.Query, documents: asked.Documents,
	}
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

// scores says for each document how many of the words of the query it has, and begins with the best one.
func (c call) scores() map[string]any {
	type result struct {
		Index int     `json:"index"`
		Score float64 `json:"relevance_score"`
	}
	results, tokens := make([]result, len(c.documents)), 0
	query := strings.Fields(c.query)
	for index, document := range c.documents {
		words, common := strings.Fields(document), 0
		for _, word := range query {
			if slices.Contains(words, word) {
				common++
			}
		}
		tokens += len(query) + len(words)
		results[index] = result{index, float64(common) / float64(len(query))}
	}
	slices.SortStableFunc(results, func(a, b result) int { return cmp.Compare(b.Score, a.Score) })
	return map[string]any{
		"results": results, "usage": map[string]any{"prompt_tokens": tokens, "total_tokens": tokens},
	}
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
