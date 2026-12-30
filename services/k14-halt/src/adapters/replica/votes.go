// Who may vote. Raft assumes that no node ever loses its files. A node that has lost them would help to
// elect a leader that lacks the last halts, so it stays out of elections until it has everything again.

package replica

import (
	"errors"
	"sync"

	"github.com/hashicorp/raft"
)

// errNoVote is the answer to a candidate. Raft counts it as a refusal.
var errNoVote = errors.New("this node has not yet got the data of the cluster")

// electorate is the transport of raft without elections as long as the node may not vote.
type electorate struct {
	*raft.NetworkTransport
	mayVote func() bool
	calls   chan raft.RPC
	closed  chan struct{}
	end     func()
}

// newElectorate returns the transport of a node.
func newElectorate(settings *raft.NetworkTransportConfig, mayVote func() bool) *electorate {
	created := &electorate{
		NetworkTransport: raft.NewNetworkTransportWithConfig(settings), mayVote: mayVote,
		calls: make(chan raft.RPC), closed: make(chan struct{}),
	}
	created.end = sync.OnceFunc(func() { close(created.closed) })
	go created.pass()
	return created
}

// Consumer implements raft.Transport.
func (e *electorate) Consumer() <-chan raft.RPC {
	return e.calls
}

// pass hands the calls of other nodes to raft, except for the votes that this node must not give.
func (e *electorate) pass() {
	for {
		select {
		case call := <-e.NetworkTransport.Consumer():
			if isElection(call) && !e.mayVote() {
				call.Respond(nil, errNoVote)
				continue
			}
			select {
			case e.calls <- call:
			case <-e.closed:
				return
			}
		case <-e.closed:
			return
		}
	}
}

// isElection reports whether another node asks for a vote.
func isElection(call raft.RPC) bool {
	switch call.Command.(type) {
	case *raft.RequestVoteRequest, *raft.RequestPreVoteRequest:
		return true
	}
	return false
}

// RequestVote implements raft.Transport.
func (e *electorate) RequestVote(
	id raft.ServerID, target raft.ServerAddress, request *raft.RequestVoteRequest, answer *raft.RequestVoteResponse,
) error {
	if !e.mayVote() {
		return errNoVote
	}
	return e.NetworkTransport.RequestVote(id, target, request, answer)
}

// RequestPreVote implements raft.WithPreVote.
func (e *electorate) RequestPreVote(
	id raft.ServerID, target raft.ServerAddress,
	request *raft.RequestPreVoteRequest, answer *raft.RequestPreVoteResponse,
) error {
	if !e.mayVote() {
		return errNoVote
	}
	return e.NetworkTransport.RequestPreVote(id, target, request, answer)
}

// Close implements raft.WithClose.
func (e *electorate) Close() error {
	e.end()
	e.CloseStreams()
	return e.NetworkTransport.Close()
}
