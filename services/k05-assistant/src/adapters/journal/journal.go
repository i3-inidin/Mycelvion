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
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

const (
	conversationType = "k05.conversation"
	// The changes of a conversation.
	closed          = "closed"
	destroyed       = "destroyed"
	claimsRemoved   = "claims_removed"
	claimsWithheld  = "claims_withheld"
	claimsGivenBack = "claims_given_back"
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

// conversationFields are those of k05.conversation. An erasure has several conversations and its request, every
// other change has one.
type conversationFields struct {
	Conversation  wire.ID        `json:"conversation,omitzero"`
	Conversations []wire.ID      `json:"conversations,omitempty"`
	Change        string         `json:"change"`
	Reason        endings.Reason `json:"reason"`
	Questions     int            `json:"questions"`
	Request       wire.ID        `json:"request,omitzero"`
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
		Conversation: ending.Conversation, Change: change, Reason: ending.Reason, Questions: ending.Questions,
	}})
	return err
}

// Erased writes that the content of conversations goes because K17 has asked for it. One entry names all of
// them, at most 200.
func (j *Journal) Erased(ctx context.Context, request wire.ID, gone []endings.Ending) (wire.EvidenceRef, error) {
	fields := conversationFields{Change: destroyed, Reason: endings.Erasure, Request: request}
	for _, each := range gone {
		fields.Conversations = append(fields.Conversations, each.Conversation)
		fields.Questions += each.Questions
	}
	return j.chain.Write(ctx, evidence.Entry{Type: conversationType, Fields: fields})
}

// removedFields are those of k05.conversation when claims go because nobody can cite their source any more.
type removedFields struct {
	Conversation wire.ID          `json:"conversation"`
	Change       string           `json:"change"`
	Reason       deletions.Reason `json:"reason"`
	Original     wire.ID          `json:"original"`
	Claims       int              `json:"claims"`
}

// ClaimsRemoved implements deletions.Chain.
func (j *Journal) ClaimsRemoved(
	ctx context.Context, conversation wire.ID, lost deletions.Loss, claims int,
) error {
	_, err := j.chain.Write(ctx, evidence.Entry{Type: conversationType, Fields: removedFields{
		conversation, claimsRemoved, lost.Reason, lost.Source, claims,
	}})
	return err
}

// withheldFields are those of k05.conversation when claims are held back or given back.
type withheldFields struct {
	Conversation wire.ID   `json:"conversation"`
	Change       string    `json:"change"`
	Originals    []wire.ID `json:"originals"`
	Claims       int       `json:"claims"`
}

// ClaimsShifted implements deletions.Proofs. Also a single entry goes as a batch: the client never repeats that
// call, so it ends within the two seconds that K13 has. It repeats writeEntry after a pause that K13 names.
func (j *Journal) ClaimsShifted(
	ctx context.Context, conversation wire.ID, withheld, givenBack deletions.Portion,
) error {
	var entries []evidence.Entry
	add := func(change string, what deletions.Portion) {
		if len(what.Sources) > 0 {
			entries = append(entries, evidence.Entry{
				Type: conversationType, Fields: withheldFields{conversation, change, what.Sources, what.Claims},
			})
		}
	}
	add(claimsWithheld, withheld)
	add(claimsGivenBack, givenBack)
	_, err := j.chain.WriteAll(ctx, entries)
	return err
}

// Endings implements endings.Chain. It reads all epochs of the chain: what has ended before a loss stays ended.
func (j *Journal) Endings(
	ctx context.Context, since time.Time, take func(ending endings.Ending, destroyed bool) error,
) error {
	return j.written.Since(ctx, conversationType, since, func(entry evidence.Stored) error {
		var fields conversationFields
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d: %w", entry.Sequence, err)
		}
		if fields.Change != closed && fields.Change != destroyed {
			return nil
		}
		ended := fields.Conversations
		if fields.Conversation != "" {
			ended = []wire.ID{fields.Conversation}
		}
		for _, each := range ended {
			ending := endings.Ending{Conversation: each, Reason: fields.Reason, Recorded: true}
			if err := take(ending, fields.Change == destroyed); err != nil {
				return err
			}
		}
		return nil
	})
}
