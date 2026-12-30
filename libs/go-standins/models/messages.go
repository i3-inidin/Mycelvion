// The interface of Anthropic: /messages as a stream.

package models

import (
	"encoding/json/v2"
	"strings"
)

// readMessages reads a call.
func readMessages(body []byte) (call, error) {
	var asked struct {
		Model    string `json:"model"`
		Messages []struct {
			Content []struct {
				Text string `json:"text"`
				// Content is the answer to a proposal.
				Content string `json:"content"`
			} `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"input_schema"`
		} `json:"tools"`
		OutputConfig struct {
			Format struct {
				Schema map[string]any `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		return call{}, err
	}
	read := call{model: asked.Model, schema: asked.OutputConfig.Format.Schema}
	for _, each := range asked.Messages {
		var parts []string
		for _, part := range each.Content {
			parts = append(parts, part.Text+part.Content)
		}
		read.messages = append(read.messages, strings.Join(parts, " "))
	}
	if len(asked.Tools) > 0 {
		read.tool, read.parameters = asked.Tools[0].Name, asked.Tools[0].InputSchema
	}
	return read, nil
}

// blocks implements voice. Its models think before they answer, as those of the provider do, and do not
// show what.
type blocks struct {
	*stream
	// index is the number of the current block, and writes says whether that is one of text.
	index  int
	writes bool
}

func (b *blocks) begin(read int) {
	b.event("message_start", map[string]any{"message": map[string]any{
		"type": "message", "role": "assistant", "content": []any{}, "stop_reason": nil,
		"usage": map[string]any{"input_tokens": read, "output_tokens": 1},
	}})
	b.open(map[string]any{"type": "thinking", "thinking": "", "signature": ""})
	b.event("ping", map[string]any{})
	b.delta(map[string]any{"type": "thinking_delta", "thinking": ""})
	b.delta(map[string]any{"type": "signature_delta", "signature": "none"})
	b.close()
}

func (b *blocks) say(word string) {
	if !b.writes {
		b.open(map[string]any{"type": "text", "text": ""})
		b.writes = true
	}
	b.delta(map[string]any{"type": "text_delta", "text": word})
}

// propose sends the arguments in two pieces.
func (b *blocks) propose(name, arguments string) {
	half := len(arguments) / 2
	b.open(map[string]any{"type": "tool_use", "id": "toolu_" + name, "name": name, "input": map[string]any{}})
	b.delta(map[string]any{"type": "input_json_delta", "partial_json": arguments[:half]})
	b.delta(map[string]any{"type": "input_json_delta", "partial_json": arguments[half:]})
	b.close()
}

func (b *blocks) end(proposed bool, _, written int) {
	if b.writes {
		b.close()
	}
	reason := "end_turn"
	if proposed {
		reason = "tool_use"
	}
	b.event("message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": reason, "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": written},
	})
	b.event("message_stop", map[string]any{})
}

func (b *blocks) open(block map[string]any) {
	b.event("content_block_start", map[string]any{"index": b.index, "content_block": block})
}

func (b *blocks) delta(delta map[string]any) {
	b.event("content_block_delta", map[string]any{"index": b.index, "delta": delta})
}

func (b *blocks) close() {
	b.event("content_block_stop", map[string]any{"index": b.index})
	b.index++
}

// event sends an event, whose kind stands before the document and in it.
func (b *blocks) event(kind string, document map[string]any) {
	document["type"] = kind
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	b.write("event: " + kind + "\ndata: " + string(text))
}
