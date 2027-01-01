// A question without the personal data in it (K10 LLD 4).

package calls

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
)

// masked returns the question with placeholders, and the mask that puts the values back into the
// answer.
func (q Question) masked(ctx context.Context, finder masking.Finder) (Question, *masking.Mask, error) {
	var texts []string
	if _, err := q.rewritten(func(text string) string {
		texts = append(texts, text)
		return text
	}); err != nil {
		return Question{}, nil, err
	}
	mask, err := masking.Of(ctx, finder, texts, true)
	if err != nil {
		return Question{}, nil, err
	}
	masked, err := q.rewritten(mask.Text)
	return masked, mask, err
}

// rewritten returns the question with every text changed that somebody has written: messages, passages,
// arguments of proposals, and what the tools and the form of the answer say in words. The names of tools and of
// what they take belong to a program and stay. So do the IDs of passages and the lines around them: a model
// names an ID, and only a mark that is the same twice shows where a passage ends.
func (q Question) rewritten(change func(text string) string) (_ Question, err error) {
	q.Messages = slices.Clone(q.Messages)
	for index := range q.Messages {
		message := &q.Messages[index]
		message.Content = change(message.Content)
		if message.ToolCalls, err = proposed(message.ToolCalls, change); err != nil {
			return Question{}, err
		}
	}
	q.passages = slices.Clone(q.passages)
	for index := range q.passages {
		q.passages[index].Text = change(q.passages[index].Text)
	}
	q.Tools = slices.Clone(q.Tools)
	for index := range q.Tools {
		each := &q.Tools[index]
		each.Description = change(each.Description)
		if each.Parameters, err = rewrite(each.Parameters, inWords, change); err != nil {
			return Question{}, err
		}
	}
	if q.ResponseFormat != nil && q.ResponseFormat.Schema != nil {
		format := *q.ResponseFormat
		if format.Schema, err = rewrite(format.Schema, inWords, change); err != nil {
			return Question{}, err
		}
		q.ResponseFormat = &format
	}
	return q, nil
}

// proposed returns proposals with every text in their arguments changed.
func proposed(proposals []ToolCall, change func(text string) string) (_ []ToolCall, err error) {
	proposals = slices.Clone(proposals)
	for index := range proposals {
		each := &proposals[index]
		if each.Arguments, err = rewrite(each.Arguments, anywhere, change); err != nil {
			return nil, err
		}
	}
	return proposals, nil
}

// anywhere accepts every place in a document. In the arguments of a proposal even a name can be that of a
// person.
func anywhere([]string, bool) bool { return true }

// inWords accepts the places in a JSON Schema at which somebody has written words or values. The other
// names and values belong to the program that wrote the schema.
func inWords(place []string, isName bool) bool {
	for _, name := range place {
		if slices.Contains([]string{"enum", "const", "default", "examples"}, name) {
			return true
		}
	}
	return !isName && len(place) > 0 && slices.Contains([]string{"description", "title"}, place[len(place)-1])
}

// rewrite returns a JSON document in which the texts at some places are changed. A place is the way to it
// by names and indexes; a name stands at the place of its object.
func rewrite(
	document jsontext.Value, wanted func(place []string, isName bool) bool, change func(text string) string,
) (jsontext.Value, error) {
	var written bytes.Buffer
	reader, writer := jsontext.NewDecoder(bytes.NewReader(document)), jsontext.NewEncoder(&written)
	for {
		token, err := reader.ReadToken()
		if errors.Is(err, io.EOF) {
			return bytes.TrimSpace(written.Bytes()), nil
		}
		if err != nil {
			return nil, fmt.Errorf("read a document to mask: %w", err)
		}
		if token.Kind() == '"' {
			place := slices.Collect(reader.StackPointer().Tokens())
			// Within an object, names and values take turns.
			kind, position := reader.StackIndex(reader.StackDepth())
			isName := kind == '{' && position%2 == 1
			if isName {
				place = place[:len(place)-1]
			}
			if wanted(place, isName) {
				token = jsontext.String(change(token.String()))
			}
		}
		if err := writer.WriteToken(token); err != nil {
			return nil, fmt.Errorf("write a masked document: %w", err)
		}
	}
}
