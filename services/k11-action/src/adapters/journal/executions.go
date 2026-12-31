// What became of an execution (K11 LLD 4): the event about it, the entries that prove it, and what K16
// counts.

package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// The events of k11.events.v1 about executions.
const (
	executionDone       = "k11.execution.done"
	executionUnresolved = "k11.execution.unresolved"
)

// withOwnCredentials says that the tool knows K11 and not the person behind the action. It is true for every
// adapter so far.
const withOwnCredentials = "own_credentials"

// Settled says and proves what became of an execution and of its attempt, and lets K16 count the action or
// have its room back. An outcome that nobody knows is a case for K21, which cites the entry about it; so that
// event follows its entry. Whoever waits for a known outcome hears of it at once.
func (j *Journal) Settled(ctx context.Context, tx pgx.Tx, settled execution.Execution) error {
	declared := settled.Declared
	outcome := waiting{Type: actionExecuted, Purpose: declared.Purpose, Run: declared.Run, Settles: settled.ID}
	if settled.State == execution.Unresolved {
		outcome.Tells = &telling{executionUnresolved, unresolved(settled)}
	} else if err := j.tell(ctx, tx, executionDone, known(settled)); err != nil {
		return err
	}
	if err := j.prove(ctx, tx, outcome, outcomeOf(settled)); err != nil {
		return err
	}
	ended := endOf(declared, settled.End())
	ended["duration_ms"] = settled.Ended.Sub(settled.Started).Milliseconds()
	if err := j.end(ctx, tx, declared, ended); err != nil {
		return err
	}
	return j.leave(ctx, tx, room{declared.Reservation, settled.Counts(), declared.Purpose, declared.Run})
}

// Resolved says and proves the outcome of an execution that nobody knew at first. The attempt gets a second
// entry. K16 hears nothing: it has counted the action when its outcome was unknown, and cannot take that back.
func (j *Journal) Resolved(ctx context.Context, tx pgx.Tx, resolved execution.Execution) error {
	declared := resolved.Declared
	outcome := waiting{
		Type: actionExecuted, Purpose: declared.Purpose, Run: declared.Run, Settles: resolved.ID,
		Tells: &telling{executionUnresolved, unresolved(resolved)},
	}
	if err := j.prove(ctx, tx, outcome, outcomeOf(resolved)); err != nil {
		return err
	}
	return j.end(ctx, tx, declared, endOf(declared, resolved.End()))
}

// known returns the event about an outcome that is known.
func known(settled execution.Execution) map[string]any {
	declared := settled.Declared
	said := map[string]any{
		"execution": settled.ID, "run": declared.Run, "action": declared.Action, "tool": subject(declared.Tool),
		"state": settled.State,
	}
	if settled.BlockReason != "" {
		said["block_reason"] = settled.BlockReason
	}
	return said
}

// unresolved returns the event about an outcome that nobody knows, or did not know at first, without the entry
// that it cites.
func unresolved(settled execution.Execution) map[string]any {
	declared := settled.Declared
	said := map[string]any{
		"execution": settled.ID, "token": declared.Token.ID, "run": declared.Run, "action": declared.Action,
		"tool": subject(declared.Tool), "resolved_as": "pending",
	}
	if settled.State != execution.Unresolved {
		said["resolved_as"] = settled.State
	}
	if settled.ResolvedBy != "" {
		said["resolved_by"] = settled.ResolvedBy
	}
	if declared.Acting.IsAgent() {
		said["agent"] = declared.Acting
	}
	return said
}

// outcomeOf returns the fields of the entry about an outcome. What nobody has sent has no receipt.
func outcomeOf(settled execution.Execution) map[string]any {
	said := map[string]any{
		"execution": settled.ID, "jti": settled.Declared.Token.ID, "state": settled.State,
		"guarantee": settled.Guarantee, "content_hash": settled.Sent,
	}
	if settled.Receipt.Hash != "" {
		said["receipt_hash"], said["user_context"] = settled.Receipt.Hash, withOwnCredentials
	}
	if settled.Reference != "" {
		said["target_ref"] = wire.SHA256([]byte(settled.Reference))
	}
	if settled.ResolvedBy != "" {
		said["resolved_by"] = settled.ResolvedBy
	}
	if settled.BlockReason != "" {
		said["block_reason"] = settled.BlockReason
	}
	return said
}

// subject returns the name under which K04 knows a tool: that without its version.
func subject(tool string) string {
	id, _, _ := strings.Cut(tool, "@")
	return id
}

// room is what K16 holds for an action, in the outbox.
type room struct {
	Reservation wire.ID `json:"reservation"`
	// Counts says that the action uses the room up. Otherwise K16 gets it back.
	Counts  bool    `json:"counts"`
	Purpose string  `json:"purpose"`
	Run     wire.ID `json:"run"`
}

// leave adds what K16 has to know to the transaction. If it got lost, an action would not count.
func (j *Journal) leave(ctx context.Context, tx pgx.Tx, held room) error {
	content, err := json.Marshal(held)
	if err != nil {
		return fmt.Errorf("room at K16: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: roomKind, Content: content})
}

// close tells K16. The same message twice changes nothing there.
func (j *Journal) close(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var held room
	if err := json.Unmarshal(message.Content, &held); err != nil {
		return fmt.Errorf("room at K16 in the outbox: %w", err)
	}
	inRun, cancel := within(ctx, held.Purpose, held.Run)
	defer cancel()
	return j.to.Limits.Close(inRun, held.Reservation, held.Counts)
}
