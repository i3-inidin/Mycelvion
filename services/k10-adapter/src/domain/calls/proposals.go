// Tool calls that come in pieces beside the other parts of an answer (K10 LLD 1.2).

package calls

import (
	"errors"
	"slices"
	"strings"
)

// maxArguments bounds the arguments of all tool calls of an answer.
const maxArguments = 4 << 20

// What can be wrong with the tool calls of an answer, and with its end. These errors go into the log,
// so they say nothing of what the provider has sent.
var (
	errPiece = errors.New("the arguments belong to no tool call")
	errSize  = errors.New("the arguments of the tool calls are too large")
	errEnd   = errors.New("the answer has no end that the interface knows")
)

// Proposals are the tool calls of an answer that is still coming. The zero value has none.
type Proposals struct {
	all  []*proposal
	size int
}

// proposal is one tool call. The interfaces say with a number to which part of the answer a piece
// belongs.
type proposal struct {
	part      int
	id, name  string
	arguments strings.Builder
}

// Begin begins a tool call.
func (p *Proposals) Begin(part int, id, name string) {
	p.all = append(p.all, &proposal{part: part, id: id, name: name})
}

// Add adds a piece to the arguments of a tool call.
func (p *Proposals) Add(part int, piece string) error {
	place := slices.IndexFunc(p.all, func(each *proposal) bool { return each.part == part })
	if place < 0 {
		return errPiece
	}
	if p.size += len(piece); p.size > maxArguments {
		return errSize
	}
	p.all[place].arguments.WriteString(piece)
	return nil
}

// End returns how an answer has ended and hands on its tool calls before. They count only if the answer
// ends with them: when it was cut off or the model has refused to go on, none does. An answer that
// just stops has none, and one that ends with tool calls has some.
func (p *Proposals) End(reason string, tokens *Tokens, send func(Part) error) (End, error) {
	proposes := reason == ToolCalls
	if reason == "" || proposes && len(p.all) == 0 || reason == Stop && len(p.all) > 0 {
		return End{}, errEnd
	}
	if !proposes {
		return End{FinishReason: reason, Tokens: tokens}, nil
	}
	for _, each := range p.all {
		call, err := Whole(each.id, each.name, each.arguments.String())
		if err == nil {
			err = send(Part{ToolCall: &call})
		}
		if err != nil {
			return End{}, err
		}
	}
	return End{FinishReason: reason, Tokens: tokens}, nil
}
