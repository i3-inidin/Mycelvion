// Answers of the interface: events about the parts of a message, why it has ended, and what it took.

package bedrock

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

// What can be wrong with an answer. These errors go into the log, so they say nothing of what the
// provider has sent; also the decoder would repeat parts of it.
var (
	errForm    = errors.New("the answer does not have the form of the interface")
	errUnknown = errors.New("the answer has a part of an unknown kind")
	errCutOff  = errors.New("the stream ended before the answer was complete")
)

// ends are the ways in which a complete answer can end, by the words for them. The other words say that
// the model has made nonsense.
var ends = map[string]string{
	"end_turn": calls.Stop, "stop_sequence": calls.Stop, "max_tokens": calls.Length,
	"model_context_window_exceeded": calls.Length, "tool_use": calls.ToolCalls,
	"content_filtered": calls.ContentFilter, "guardrail_intervened": calls.ContentFilter,
}

// event is the document of a frame. The headers of the frame say which of the members it has.
type event struct {
	Part  int `json:"contentBlockIndex"`
	Start struct {
		ToolUse *struct {
			ID   string `json:"toolUseId"`
			Name string `json:"name"`
		} `json:"toolUse"`
	} `json:"start"`
	Delta struct {
		Text    *string `json:"text"`
		ToolUse *struct {
			Input string `json:"input"`
		} `json:"toolUse"`
		Reasoning jsontext.Value `json:"reasoningContent"`
	} `json:"delta"`
	StopReason string `json:"stopReason"`
	Usage      *usage `json:"usage"`
}

// usage has the tokens of the call. What the provider took from a store of its own, or put there, the
// model has read as well.
type usage struct {
	Input   int `json:"inputTokens"`
	Stored  int `json:"cacheWriteInputTokens"`
	Reused  int `json:"cacheReadInputTokens"`
	Written int `json:"outputTokens"`
}

// reading is an answer of which some events have come.
type reading struct {
	// proposing is set while the model writes a tool call.
	proposing bool
	proposals calls.Proposals
	reason    string
	// counted is set when the last event has come, the one with the tokens.
	counted bool
	tokens  *calls.Tokens
}

// ReadText implements calls.Family. Text goes on at once, tool calls follow at the end.
func (Family) ReadText(stream io.Reader, send func(calls.Part) error) (calls.End, error) {
	var read reading
	for !read.counted {
		next, err := readFrame(stream)
		if errors.Is(err, io.EOF) {
			if read.reason != "" {
				// The answer is complete. Only the number of its tokens is missing.
				break
			}
			err = errCutOff
		}
		if err != nil {
			return calls.End{}, err
		}
		said, err := read.take(next)
		if err == nil && (said != "" || read.proposing) {
			err = send(calls.Part{Text: said})
		}
		if err != nil {
			return calls.End{}, err
		}
	}
	return read.proposals.End(ends[read.reason], read.tokens, send)
}

// take reads one event and returns the text in it.
func (r *reading) take(from frame) (string, error) {
	if from.headers[":message-type"] != "event" {
		return "", fmt.Errorf("the provider reports a fault in its answer%s",
			calls.Reason(nil, from.headers[":exception-type"], from.headers[":error-code"]))
	}
	var next event
	if err := json.Unmarshal(from.payload, &next); err != nil {
		return "", errForm
	}
	switch from.headers[":event-type"] {
	case "messageStart":
	case "contentBlockStart":
		return "", r.begin(next)
	case "contentBlockDelta":
		return r.add(next)
	case "contentBlockStop":
		r.proposing = false
	case "messageStop":
		r.proposing, r.reason = false, next.StopReason
	case "metadata":
		r.counted = true
		return "", r.count(next.Usage)
	default:
		return "", errUnknown
	}
	return "", nil
}

// begin begins a part of the answer. The interface announces only parts that are no text.
func (r *reading) begin(next event) error {
	call := next.Start.ToolUse
	if call == nil {
		return errUnknown
	}
	r.proposing = true
	r.proposals.Begin(next.Part, call.ID, call.Name)
	return nil
}

// add adds a piece to a part. What a model shows of its thoughts is no output (K10 LLD 1.2).
func (r *reading) add(next event) (string, error) {
	switch delta := next.Delta; {
	case delta.Text != nil:
		return *delta.Text, nil
	case delta.ToolUse != nil:
		return "", r.proposals.Add(next.Part, delta.ToolUse.Input)
	case delta.Reasoning != nil:
		return "", nil
	}
	return "", errUnknown
}

// count takes the tokens of the call.
func (r *reading) count(so *usage) error {
	if so == nil {
		return nil
	}
	if so.Input < 0 || so.Stored < 0 || so.Reused < 0 || so.Written < 0 {
		return errForm
	}
	r.tokens = &calls.Tokens{Input: so.Input + so.Stored + so.Reused, Output: so.Written}
	return nil
}

// ReadVectors implements calls.Family.
func (Family) ReadVectors(io.Reader, int) (calls.Vectors, error) {
	return calls.Vectors{}, errNoVectors
}
