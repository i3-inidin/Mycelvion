// Tool calls, whose arguments come in pieces. A call leaves the adapter as a whole or not at all.

package openai

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
)

// maxArguments bounds the arguments of all tool calls of an answer.
const maxArguments = 4 << 20

var (
	errMixed = errors.New("the pieces of two tool calls are mixed")
	errSize  = errors.New("the arguments of the tool calls are too large")
)

// callPiece is a part of a tool call. Its number says to which one it belongs; a provider that sends
// every call as a whole may leave it out.
type callPiece struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name string `json:"name"`
		// Arguments are a piece of a text that is a JSON object, or from some providers the object.
		Arguments jsontext.Value `json:"arguments"`
	} `json:"function"`
}

// partialCall is a tool call of which some pieces have come.
type partialCall struct {
	number    *int
	id, name  string
	arguments strings.Builder
}

// add puts a piece to the call it belongs to.
func (r *reading) add(next callPiece) error {
	text, err := next.text()
	if err != nil {
		return err
	}
	if r.size += len(text); r.size > maxArguments {
		return errSize
	}
	place := slices.IndexFunc(r.calls, func(each *partialCall) bool {
		return next.Index != nil && each.number != nil && *each.number == *next.Index
	})
	if place < 0 {
		r.calls = append(r.calls, &partialCall{number: next.Index})
		place = len(r.calls) - 1
	}
	call := r.calls[place]
	if differ(call.id, next.ID) || differ(call.name, next.Function.Name) {
		return errMixed
	}
	call.id, call.name = cmp.Or(call.id, next.ID), cmp.Or(call.name, next.Function.Name)
	call.arguments.WriteString(text)
	return nil
}

// differ reports whether two pieces give one thing different names. A piece may leave a name out.
func differ(known, next string) bool {
	return known != "" && next != "" && known != next
}

// text returns the piece of the arguments.
func (p callPiece) text() (string, error) {
	arguments := p.Function.Arguments
	if len(arguments) == 0 || string(arguments) == "null" {
		return "", nil
	}
	if arguments[0] == '{' {
		return string(arguments), nil
	}
	var text string
	if err := json.Unmarshal(arguments, &text); err != nil {
		return "", errForm
	}
	return text, nil
}
