// Answers of the interface: events about the blocks of a message, and at last why it has ended.

package anthropic

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/eventstream"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

// maxArguments bounds the arguments of all tool calls of an answer.
const maxArguments = 4 << 20

// What can be wrong with an answer. These errors go into the log, so they say nothing of what the
// provider has sent; also the decoder would repeat parts of it.
var (
	errForm    = errors.New("the answer does not have the form of the interface")
	errUnknown = errors.New("the answer has a part of an unknown kind")
	errEnd     = errors.New("the stream ended before the answer was complete")
	errSize    = errors.New("the arguments of the tool calls are too large")
	errSchema  = errors.New("the answer does not fit the schema")
)

// ends are the ways in which a complete answer can end, by the words for them. The other words belong
// to tools that the provider runs itself, which K10 does not order.
var ends = map[string]string{
	"end_turn": calls.Stop, "stop_sequence": calls.Stop, "max_tokens": calls.Length,
	"model_context_window_exceeded": calls.Length, "tool_use": calls.ToolCalls, "refusal": calls.ContentFilter,
}

// event is one message of the stream. Its type says which of the other members it has.
type event struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message struct {
		Usage *usage `json:"usage"`
	} `json:"message"`
	Block struct {
		Type string `json:"type"`
		Text string `json:"text"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *usage `json:"usage"`
}

// usage has the tokens of the call so far. What the provider took from a store of its own, or put there,
// the model has read as well.
type usage struct {
	Input   *int `json:"input_tokens"`
	Stored  int  `json:"cache_creation_input_tokens"`
	Reused  int  `json:"cache_read_input_tokens"`
	Written int  `json:"output_tokens"`
}

// proposal is a tool call, whose arguments come in pieces.
type proposal struct {
	index     int
	id, name  string
	arguments strings.Builder
}

// reading is an answer of which some events have come.
type reading struct {
	// proposing is set while the model writes a tool call.
	proposing, complete bool
	proposals           []*proposal
	size                int
	reason              string
	tokens              *calls.Tokens
}

// ReadText implements calls.Family. Text goes on at once. Tool calls follow at the end, because they
// count only if the answer ends with them.
func (Family) ReadText(stream io.Reader, send func(calls.Part) error) (calls.End, error) {
	events := eventstream.NewReader(stream, nil)
	var read reading
	for !read.complete {
		next, err := events.Next()
		if errors.Is(err, io.EOF) {
			err = errEnd
		}
		if err != nil {
			return calls.End{}, err
		}
		said, err := read.take(next.Data)
		if err == nil && (said != "" || read.proposing) {
			// The provider holds a long value of a tool call back until it is complete. Every sign that it
			// gives meanwhile says that the model is at work.
			err = send(calls.Part{Text: said})
		}
		if err != nil {
			return calls.End{}, err
		}
	}
	return read.end(send)
}

// take reads one event and returns the text in it. Kinds of events that it does not know are no part of
// an answer; the provider reserves the right to add some.
func (r *reading) take(data []byte) (string, error) {
	var next event
	if err := json.Unmarshal(data, &next); err != nil {
		return "", errForm
	}
	switch next.Type {
	case "message_start":
		return "", r.count(next.Message.Usage)
	case "content_block_start":
		r.proposing = next.Block.Type == toolUse
		return r.begin(next)
	case "content_block_delta":
		return r.add(next)
	case "content_block_stop":
		r.proposing = false
	case "message_delta":
		r.proposing, r.reason = false, next.Delta.StopReason
		return "", r.count(next.Usage)
	case "message_stop":
		r.complete = true
	case "error":
		return "", fmt.Errorf("the provider reports a fault in its answer%s", calls.Reason(data))
	}
	return "", nil
}

// begin begins a block. What a model shows of its thoughts is no output (K10 LLD 1.2).
func (r *reading) begin(next event) (string, error) {
	switch next.Block.Type {
	case text:
		return next.Block.Text, nil
	case toolUse:
		r.proposals = append(r.proposals, &proposal{index: next.Index, id: next.Block.ID, name: next.Block.Name})
		return "", nil
	case "thinking", "redacted_thinking":
		return "", nil
	}
	return "", errUnknown
}

// add adds a piece to a block.
func (r *reading) add(next event) (string, error) {
	switch next.Delta.Type {
	case "text_delta":
		return next.Delta.Text, nil
	case "input_json_delta":
		place := slices.IndexFunc(r.proposals, func(each *proposal) bool { return each.index == next.Index })
		if place < 0 {
			return "", errForm
		}
		if r.size += len(next.Delta.PartialJSON); r.size > maxArguments {
			return "", errSize
		}
		r.proposals[place].arguments.WriteString(next.Delta.PartialJSON)
		return "", nil
	case "thinking_delta", "signature_delta":
		return "", nil
	}
	return "", errUnknown
}

// count takes the tokens of the call. Every event has those of the whole answer so far, and may leave
// out what the model has read.
func (r *reading) count(so *usage) error {
	if so == nil {
		return nil
	}
	if so.Written < 0 || so.Stored < 0 || so.Reused < 0 || so.Input != nil && *so.Input < 0 {
		return errForm
	}
	if r.tokens == nil {
		r.tokens = &calls.Tokens{}
	}
	if so.Input != nil {
		r.tokens.Input = *so.Input + so.Stored + so.Reused
	}
	r.tokens.Output = so.Written
	return nil
}

// end checks how the answer has ended and hands on the tool calls.
func (r *reading) end(send func(calls.Part) error) (calls.End, error) {
	reason, known := ends[r.reason]
	proposes := reason == calls.ToolCalls
	switch {
	case r.reason == "schema_enforcement_failed":
		return calls.End{}, errSchema
	case !known || proposes && len(r.proposals) == 0 || reason == calls.Stop && len(r.proposals) > 0:
		return calls.End{}, errEnd
	case !proposes:
		// The answer was cut off, or the model has refused to go on. Then no tool call counts.
		r.proposals = nil
	}
	for _, each := range r.proposals {
		call, err := calls.Whole(each.id, each.name, each.arguments.String())
		if err == nil {
			err = send(calls.Part{ToolCall: &call})
		}
		if err != nil {
			return calls.End{}, err
		}
	}
	return calls.End{FinishReason: reason, Tokens: r.tokens}, nil
}

// ReadVectors implements calls.Family.
func (Family) ReadVectors(io.Reader, int) (calls.Vectors, error) {
	return calls.Vectors{}, errNoVectors
}
