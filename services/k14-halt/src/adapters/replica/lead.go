// What the leader does: it writes commands into the log, says how far the log is, and lets happen what
// time alone brings about.

package replica

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// lead does the duties of the leader whenever this node is it.
func (n *Node) lead(ctx context.Context) {
	tick := time.NewTicker(askEvery)
	defer tick.Stop()
	last := ""
	for {
		fault := ""
		if err := n.duty(ctx); err != nil && ctx.Err() == nil {
			fault = err.Error()
		}
		if fault != "" && fault != last {
			n.log.Warn("the leader cannot do its duty", "error", fault)
		}
		last = fault
		select {
		case <-ctx.Done():
			return
		case <-n.raft.LeaderCh():
		case <-tick.C:
		}
	}
}

// duty takes over the leadership when it is new, begins the book of a new cluster, and writes a command
// when something is due. A leader that cannot read its own log leaves the place to another node.
func (n *Node) duty(ctx context.Context) error {
	if n.raft.State() != raft.Leader {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, leaderTime)
	defer cancel()
	if err := n.establish(ctx); err != nil {
		return err
	}
	switch _, _, broken := n.machine.at(); {
	case broken != nil:
		return errors.Join(broken, within(ctx, n.raft.LeadershipTransfer().Error))
	case !n.machine.founded():
		return n.found(ctx)
	}
	due := false
	n.machine.read(func(book *halts.Book) { due = book.Due(time.Now()) })
	if !due {
		return nil
	}
	_, err := n.write(ctx, halts.Command{})
	return err
}

// establish makes sure that this node has every command that earlier leaders have confirmed.
func (n *Node) establish(ctx context.Context) error {
	term := n.raft.CurrentTerm()
	if n.established.Load() == term {
		return nil
	}
	if err := within(ctx, func() error { return n.raft.Barrier(askTime).Error() }); err != nil {
		return fmt.Errorf("take over the leadership: %w", err)
	}
	if n.raft.CurrentTerm() != term {
		return errNotLeader // it was lost and won again; the next duty comes soon
	}
	n.established.Store(term)
	n.log.Info("leads the cluster", "node", n.settings.Node, "term", term)
	return nil
}

// Leads returns the term in which this node leads and has every command of earlier leaders, or zero. A
// node that cannot write leads nobody, even if raft does not know it yet.
func (n *Node) Leads() uint64 {
	term := n.raft.CurrentTerm()
	if n.raft.State() != raft.Leader || n.established.Load() != term || n.files.log.stuck() != nil {
		return 0
	}
	return term
}

// found begins the book of a new cluster.
func (n *Node) found(ctx context.Context) error {
	if !n.settings.Form.valid() {
		return errors.New("the permission to form a cluster has ended")
	}
	_, err := n.write(ctx, halts.Command{Found: &halts.Found{
		AfterLoss: n.settings.Form.AfterLoss, ID: wire.NewID(), Revoke: n.settings.Revoke,
		Origin: halts.Origin{Run: wire.NewID(), Purpose: halts.Purpose},
	}})
	return err
}

// write puts a command into the log. Its result counts only when a majority has it.
func (n *Node) write(ctx context.Context, command halts.Command) (applied, error) {
	switch stuck := n.files.log.stuck(); {
	case stuck != nil:
		return applied{}, stuck
	case n.Leads() == 0:
		return applied{}, errNotLeader
	case command.Found == nil && !n.machine.founded():
		return applied{}, errNotFormed
	}
	command.At, command.Form = wire.Now(), halts.Form
	text, err := json.Marshal(&command)
	if err != nil {
		return applied{}, fmt.Errorf("encode the command: %w", err)
	}
	written := n.raft.Apply(text, askTime)
	if err := within(ctx, written.Error); err != nil {
		return applied{}, fmt.Errorf("write the command: %w", err)
	}
	result, understood := written.Response().(applied)
	if !understood {
		return applied{}, fmt.Errorf("apply the command: %v", written.Response())
	}
	return result, nil
}

// verify says how far the log is. Only the leader knows, and only after a majority has confirmed that
// it still leads: everything that any node has confirmed to anybody is at or before that place.
func (n *Node) verify(ctx context.Context) (progress, error) {
	term := n.Leads()
	if term == 0 {
		return progress{}, errNotLeader
	}
	position, _, broken := n.machine.at()
	switch {
	case broken != nil:
		return progress{}, broken
	case !n.machine.founded():
		return progress{}, errNotFormed
	}
	if err := within(ctx, func() error { return n.raft.VerifyLeader().Error() }); err != nil {
		return progress{}, fmt.Errorf("confirm the leadership: %w", err)
	}
	if n.Leads() != term {
		return progress{}, errNotLeader
	}
	return progress{Cluster: n.name(), Position: position}, nil
}

// within waits for something that raft or the volume does, but not longer than the context lasts. Raft
// does one thing after the other, so each of them can take as long as a write that hangs.
func within(ctx context.Context, work func() error) error {
	done := make(chan error, 1)
	go func() { done <- work() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
