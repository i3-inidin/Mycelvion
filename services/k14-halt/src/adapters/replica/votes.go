// Who may vote, and who may lead. Raft assumes that no node ever loses its files. A node that has lost
// them would help to elect a leader that lacks the last halts, so it stays out of elections until it has
// everything again. Raft also assumes that a leader can write. One that cannot goes silent, so that the
// others elect another one.

package replica

import (
	"errors"
	"sync"

	"github.com/hashicorp/raft"
)

// errNoVote is the answer to a candidate. Raft counts it as a refusal.
var errNoVote = errors.New("this node has not yet got the data of the cluster")

// office says what a node may do for the cluster. An error is why it may not.
type office struct {
	vote, lead func() error
}

// electorate is the transport of raft without what the node may not do.
type electorate struct {
	*raft.NetworkTransport
	office office
	calls  chan raft.RPC
	closed chan struct{}
	end    func()
}

// newElectorate returns the transport of a node.
func newElectorate(settings *raft.NetworkTransportConfig, may office) *electorate {
	created := &electorate{
		NetworkTransport: raft.NewNetworkTransportWithConfig(settings), office: may,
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
			if err := e.office.vote(); err != nil && isElection(call) {
				call.Respond(nil, err)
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
	if err := e.office.vote(); err != nil {
		return err
	}
	return e.NetworkTransport.RequestVote(id, target, request, answer)
}

// RequestPreVote implements raft.WithPreVote.
func (e *electorate) RequestPreVote(
	id raft.ServerID, target raft.ServerAddress,
	request *raft.RequestPreVoteRequest, answer *raft.RequestPreVoteResponse,
) error {
	if err := e.office.vote(); err != nil {
		return err
	}
	return e.NetworkTransport.RequestPreVote(id, target, request, answer)
}

// AppendEntries implements raft.Transport. The heartbeats of a leader are entries, too.
func (e *electorate) AppendEntries(
	id raft.ServerID, target raft.ServerAddress,
	request *raft.AppendEntriesRequest, answer *raft.AppendEntriesResponse,
) error {
	if err := e.office.lead(); err != nil {
		return err
	}
	return e.NetworkTransport.AppendEntries(id, target, request, answer)
}

// AppendEntriesPipeline implements raft.Transport.
func (e *electorate) AppendEntriesPipeline(
	id raft.ServerID, target raft.ServerAddress,
) (raft.AppendPipeline, error) {
	opened, err := e.NetworkTransport.AppendEntriesPipeline(id, target)
	if err != nil {
		return nil, err
	}
	return pipeline{opened, e.office.lead}, nil
}

// pipeline sends entries one after the other without waiting for the answers.
type pipeline struct {
	raft.AppendPipeline
	lead func() error
}

// AppendEntries implements raft.AppendPipeline.
func (p pipeline) AppendEntries(
	request *raft.AppendEntriesRequest, answer *raft.AppendEntriesResponse,
) (raft.AppendFuture, error) {
	if err := p.lead(); err != nil {
		return nil, err
	}
	return p.AppendPipeline.AppendEntries(request, answer)
}

// Close implements raft.WithClose.
func (e *electorate) Close() error {
	e.end()
	e.CloseStreams()
	return e.NetworkTransport.Close()
}
