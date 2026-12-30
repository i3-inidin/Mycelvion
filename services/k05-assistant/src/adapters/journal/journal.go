// Package journal tells the evidence chain what the assistant does (K13), and reads back what it has
// written about the end of conversations. An entry has hashes, references and classes, never a text.
package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

const (
	conversationType = "k05.conversation"
	// The changes of a conversation.
	closed    = "closed"
	destroyed = "destroyed"
)

// Journal writes and reads the entries of K05.
type Journal struct {
	chain     *evidence.Writer
	written   *evidence.Reader
	catalogue *problem.Catalogue
}

// New returns a journal for the chain. The catalogue has the errors of K05.
func New(chain *evidence.Writer, written *evidence.Reader, catalogue *problem.Catalogue) *Journal {
	return &Journal{chain, written, catalogue}
}

// conversationFields are those of k05.conversation.
type conversationFields struct {
	Conversation wire.ID        `json:"conversation"`
	Change       string         `json:"change"`
	Reason       endings.Reason `json:"reason"`
	Questions    int            `json:"questions"`
	Request      wire.ID        `json:"request,omitzero"`
}

// Closed implements endings.Chain.
func (j *Journal) Closed(ctx context.Context, ending endings.Ending) error {
	return j.end(ctx, closed, ending)
}

// Destroyed implements endings.Chain.
func (j *Journal) Destroyed(ctx context.Context, ending endings.Ending) error {
	return j.end(ctx, destroyed, ending)
}

// end writes what happens to an ended conversation. An attempt that is made again has an entry again:
// it is another run.
func (j *Journal) end(ctx context.Context, change string, ending endings.Ending) error {
	_, err := j.chain.Write(ctx, evidence.Entry{Type: conversationType, Fields: conversationFields{
		ending.Conversation, change, ending.Reason, ending.Questions, ending.Request,
	}})
	return err
}

// Endings implements endings.Chain.
func (j *Journal) Endings(
	ctx context.Context, since time.Time, take func(ending endings.Ending, destroyed bool) error,
) error {
	return j.written.Each(ctx, conversationType, since, func(entry evidence.Stored) error {
		var fields conversationFields
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d: %w", entry.Sequence, err)
		}
		if fields.Change != closed && fields.Change != destroyed {
			return nil
		}
		return take(endings.Ending{
			Conversation: fields.Conversation, Reason: fields.Reason, Request: fields.Request,
			Questions: fields.Questions, Recorded: true,
		}, fields.Change == destroyed)
	})
}
