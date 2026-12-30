// The interface of AWS Bedrock: /model/<model>/converse-stream, whose events come in frames.

package models

import (
	"encoding/binary"
	"encoding/json/v2"
	"hash/crc32"
	"net/url"
	"path"
	"strings"
)

// readConverse returns the reader for calls of the model that is in the address.
func readConverse(address *url.URL) func(body []byte) (call, error) {
	return func(body []byte) (call, error) {
		var asked struct {
			Messages []struct {
				Content []struct {
					Text string `json:"text"`
					// ToolResult is the answer to a proposal.
					ToolResult struct {
						Content []struct {
							Text string `json:"text"`
						} `json:"content"`
					} `json:"toolResult"`
				} `json:"content"`
			} `json:"messages"`
			ToolConfig struct {
				Tools []struct {
					Spec struct {
						Name        string `json:"name"`
						InputSchema struct {
							JSON map[string]any `json:"json"`
						} `json:"inputSchema"`
					} `json:"toolSpec"`
				} `json:"tools"`
			} `json:"toolConfig"`
			OutputConfig struct {
				TextFormat struct {
					Structure struct {
						JSONSchema struct {
							Schema string `json:"schema"`
						} `json:"jsonSchema"`
					} `json:"structure"`
				} `json:"textFormat"`
			} `json:"outputConfig"`
		}
		model, err := url.PathUnescape(path.Base(path.Dir(address.EscapedPath())))
		if err != nil {
			return call{}, err
		}
		if err := json.Unmarshal(body, &asked); err != nil {
			return call{}, err
		}
		read := call{model: model}
		if schema := asked.OutputConfig.TextFormat.Structure.JSONSchema.Schema; schema != "" {
			if err := json.Unmarshal([]byte(schema), &read.schema); err != nil {
				return call{}, err
			}
		}
		for _, each := range asked.Messages {
			var parts []string
			for _, part := range each.Content {
				if part.Text != "" {
					parts = append(parts, part.Text)
				}
				for _, result := range part.ToolResult.Content {
					parts = append(parts, result.Text)
				}
			}
			read.messages = append(read.messages, strings.Join(parts, " "))
		}
		if tools := asked.ToolConfig.Tools; len(tools) > 0 {
			read.tool, read.parameters = tools[0].Spec.Name, tools[0].Spec.InputSchema.JSON
		}
		return read, nil
	}
}

// frames implements voice. Its models show their thoughts before they answer.
type frames struct {
	*stream
	// writes is set when a part of the answer has begun.
	writes bool
}

func (*frames) mediaType() string { return "application/vnd.amazon.eventstream" }

func (f *frames) refuse(status int, repeated string) {
	f.w.Header().Set("X-Amzn-Errortype", "RefusedForTest:https://errors.example.org/")
	write(f.w, status, map[string]any{"message": "Not possible: " + repeated})
}

func (f *frames) begin(int) {
	f.event("messageStart", map[string]any{"role": "assistant"})
	f.delta(0, map[string]any{"reasoningContent": map[string]any{"text": "That is easy."}})
	f.delta(0, map[string]any{"reasoningContent": map[string]any{"signature": "none"}})
	f.event("contentBlockStop", map[string]any{"contentBlockIndex": 0})
}

func (f *frames) say(word string) {
	f.writes = true
	f.delta(1, map[string]any{"text": word})
}

// propose sends the arguments in two pieces.
func (f *frames) propose(name, arguments string) {
	half := len(arguments) / 2
	f.writes = true
	f.event("contentBlockStart", map[string]any{"contentBlockIndex": 1, "start": map[string]any{
		"toolUse": map[string]any{"toolUseId": "tooluse_" + name, "name": name},
	}})
	f.delta(1, map[string]any{"toolUse": map[string]any{"input": arguments[:half]}})
	f.delta(1, map[string]any{"toolUse": map[string]any{"input": arguments[half:]}})
}

func (f *frames) end(proposed bool, read, written int) {
	if f.writes {
		f.event("contentBlockStop", map[string]any{"contentBlockIndex": 1})
	}
	reason := "end_turn"
	if proposed {
		reason = "tool_use"
	}
	f.event("messageStop", map[string]any{"stopReason": reason})
	f.event("metadata", map[string]any{
		"usage":   map[string]any{"inputTokens": read, "outputTokens": written, "totalTokens": read + written},
		"metrics": map[string]any{"latencyMs": 1},
	})
}

// delta sends a piece of a part of the answer. The provider fills up short pieces, so that nobody can
// guess a text by the lengths of its frames.
func (f *frames) delta(part int, delta map[string]any) {
	f.event("contentBlockDelta", map[string]any{"contentBlockIndex": part, "delta": delta, "p": "abcdefgh"})
}

// event sends an event in a frame.
func (f *frames) event(kind string, document map[string]any) {
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	f.raw(Frame("event", kind, string(text)))
}

// Frame returns a message in the encoding of Bedrock (application/vnd.amazon.eventstream): two lengths and
// their check sum, the headers, a document, and the check sum of all of it. The message is an event or an
// exception, and kind says which one.
func Frame(message, kind, document string) []byte {
	var headers []byte
	for _, each := range [][2]string{
		{":message-type", message}, {":" + message + "-type", kind}, {":content-type", "application/json"},
	} {
		headers = append(headers, byte(len(each[0]))) //nolint:gosec // The names are short.
		headers = append(headers, each[0]...)
		// A value that is a text has the type 7, and its length in two bytes.
		headers = append(headers, 7, 0, byte(len(each[1]))) //nolint:gosec // So are the values.
		headers = append(headers, each[1]...)
	}
	const around = 16
	total, named := uint32(around+len(headers)+len(document)), uint32(len(headers)) //nolint:gosec // Both are small.
	frame := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, total), named)
	frame = binary.BigEndian.AppendUint32(frame, crc32.ChecksumIEEE(frame))
	frame = append(append(frame, headers...), document...)
	return binary.BigEndian.AppendUint32(frame, crc32.ChecksumIEEE(frame))
}
