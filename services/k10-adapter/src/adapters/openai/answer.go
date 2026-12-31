// Answers of the interface: a stream of pieces that ends with [DONE], vectors, and scores.

package openai

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/i3-inidin/Mycelvion/libs/go-service/eventstream"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

// done is the message after the last piece of an answer.
const done = "[DONE]"

// What can be wrong with an answer. These errors go into the log, so they say nothing of what the
// provider has sent; also the decoder would repeat parts of it.
var (
	errForm    = errors.New("the answer does not have the form of the interface")
	errUnknown = errors.New("the answer has a part of an unknown kind")
	errEnd     = errors.New("the stream ended before the answer was complete")
	errVectors = errors.New("the answer does not have one vector of the same length for each input")
	errScores  = errors.New("the answer does not have one score for each document")
)

// ends are the ways in which a complete answer can end, by the words for them. Mistral has a word of
// its own for an answer that has filled the context of the model.
var ends = map[string]string{
	"stop": calls.Stop, "length": calls.Length, "model_length": calls.Length,
	"tool_calls": calls.ToolCalls, "content_filter": calls.ContentFilter,
}

// piece is one message of the stream.
type piece struct {
	Choices []choice `json:"choices"`
	Usage   usage    `json:"usage"`
	// Error is set when the provider fails in the middle of an answer.
	Error any `json:"error"`
}

type choice struct {
	Index        int    `json:"index"`
	Delta        delta  `json:"delta"`
	FinishReason string `json:"finish_reason"`
}

// delta is what the piece adds. Content is a text, or with some providers a list of parts. What a model
// shows of its thoughts has names of its own, which are not read (K10 LLD 1.2).
type delta struct {
	Content   any         `json:"content"`
	Refusal   string      `json:"refusal"`
	ToolCalls []callPiece `json:"tool_calls"`
}

// usage has the tokens of a call.
type usage struct {
	Prompt     *int `json:"prompt_tokens"`
	Completion *int `json:"completion_tokens"`
}

// reading is an answer of which some pieces have come.
type reading struct {
	calls   []*partialCall
	size    int
	finish  string
	refused bool
	tokens  *calls.Tokens
}

// ReadText implements calls.Family. Text goes on at once. Tool calls follow at the end, because their
// arguments come in pieces.
func (f *Family) ReadText(stream io.Reader, send func(calls.Part) error) (calls.End, error) {
	events := eventstream.NewReader(stream, nil)
	var read reading
	for {
		event, err := events.Next()
		if errors.Is(err, io.EOF) {
			err = errEnd
		}
		if err != nil {
			return calls.End{}, err
		}
		if string(event.Data) == done {
			return read.end(send)
		}
		written := read.size
		text, err := read.take(event.Data)
		if err == nil && (text != "" || read.size > written) {
			// A tool call leaves as a whole; until then a part without text shows that it grows.
			err = send(calls.Part{Text: text})
		}
		if err != nil {
			return calls.End{}, err
		}
	}
}

// take reads one piece and returns the text in it.
func (r *reading) take(data []byte) (string, error) {
	var next piece
	if err := json.Unmarshal(data, &next); err != nil {
		return "", errForm
	}
	if next.Error != nil {
		return "", fmt.Errorf("the provider reports a fault in its answer%s", calls.Reason(data))
	}
	counted, err := tokens(next.Usage.Prompt, next.Usage.Completion)
	if err != nil {
		return "", err
	}
	r.tokens = cmp.Or(counted, r.tokens)
	text := ""
	for _, each := range next.Choices {
		if each.Index != 0 {
			return "", errUnknown
		}
		said, err := textOf(each.Delta.Content)
		if err != nil {
			return "", err
		}
		text += said + each.Delta.Refusal
		r.refused = r.refused || each.Delta.Refusal != ""
		for _, call := range each.Delta.ToolCalls {
			if err := r.add(call); err != nil {
				return "", err
			}
		}
		if each.FinishReason != "" {
			r.finish = each.FinishReason
		}
	}
	return text, nil
}

// end checks that the answer is complete, hands on the tool calls and returns how it ended.
func (r *reading) end(send func(calls.Part) error) (calls.End, error) {
	reason, known := ends[r.finish]
	if !known {
		return calls.End{}, errEnd
	}
	proposals, cutOff := 0, reason == calls.Length || reason == calls.ContentFilter
	for _, each := range r.calls {
		call, err := calls.Whole(each.id, each.name, each.arguments.String())
		if cutOff && (err != nil || each.arguments.Len() == 0) {
			// What is left of the last call is of no use. One without arguments can have lost them.
			continue
		}
		if err == nil {
			err = send(calls.Part{ToolCall: &call})
		}
		if err != nil {
			return calls.End{}, err
		}
		proposals++
	}
	switch {
	case r.refused:
		reason = calls.ContentFilter
	case reason == calls.Stop && proposals > 0:
		reason = calls.ToolCalls
	case reason == calls.ToolCalls && proposals == 0:
		return calls.End{}, errEnd
	}
	return calls.End{FinishReason: reason, Tokens: r.tokens}, nil
}

// tokens returns the numbers of the provider if they can be numbers of tokens. A number that is missing is
// not zero: without one of them there are none, and the gateway estimates.
func tokens(input, output *int) (*calls.Tokens, error) {
	if input == nil || output == nil {
		return nil, nil
	}
	if *input < 0 || *output < 0 {
		return nil, errForm
	}
	return &calls.Tokens{Input: *input, Output: *output}, nil
}

// textOf returns the text of a content.
func textOf(content any) (string, error) {
	switch content := content.(type) {
	case nil:
		return "", nil
	case string:
		return content, nil
	case []any:
		text := ""
		for _, each := range content {
			part, _ := each.(map[string]any)
			switch part["type"] {
			case "text":
				said, isText := part["text"].(string)
				if !isText {
					return "", errForm
				}
				text += said
			case "thinking":
				// Thoughts are no output (K10 LLD 1.2).
			default:
				return "", errUnknown
			}
		}
		return text, nil
	}
	return "", errForm
}

// ReadVectors implements calls.Family.
func (f *Family) ReadVectors(answer io.Reader, inputs int) (calls.Vectors, error) {
	text, err := io.ReadAll(answer)
	if err != nil {
		return calls.Vectors{}, fmt.Errorf("read the answer: %w", err)
	}
	var read struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage usage `json:"usage"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		return calls.Vectors{}, errForm
	}
	if len(read.Data) != inputs {
		return calls.Vectors{}, errVectors
	}
	vectors := calls.Vectors{Vectors: make([][]float32, inputs)}
	for _, each := range read.Data {
		length := len(each.Embedding)
		if each.Index < 0 || each.Index >= inputs || vectors.Vectors[each.Index] != nil ||
			length == 0 || length != len(read.Data[0].Embedding) {
			return calls.Vectors{}, errVectors
		}
		vectors.Vectors[each.Index] = each.Embedding
	}
	vectors.Tokens, err = tokens(read.Usage.Prompt, new(int))
	return vectors, err
}

// ReadScores implements calls.Family. The answer has the best document first and names each by its number.
// The model writes nothing, so all tokens of the call are those of its input.
func (f *Family) ReadScores(answer io.Reader, documents int) (calls.Scores, error) {
	text, err := io.ReadAll(answer)
	if err != nil {
		return calls.Scores{}, fmt.Errorf("read the answer: %w", err)
	}
	var read struct {
		Results []struct {
			Index int      `json:"index"`
			Score *float64 `json:"relevance_score"`
		} `json:"results"`
		Usage struct {
			Total *int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		return calls.Scores{}, errForm
	}
	if len(read.Results) != documents {
		return calls.Scores{}, errScores
	}
	scores, scored := calls.Scores{Scores: make([]float64, documents)}, make([]bool, documents)
	for _, each := range read.Results {
		if each.Index < 0 || each.Index >= documents || scored[each.Index] || each.Score == nil {
			return calls.Scores{}, errScores
		}
		scores.Scores[each.Index], scored[each.Index] = *each.Score, true
	}
	scores.Tokens, err = tokens(read.Usage.Total, new(int))
	return scores, err
}
