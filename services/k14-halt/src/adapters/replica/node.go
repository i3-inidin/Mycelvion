// Package replica keeps the book of halts the same on every node of K14 and vouches for it only while
// it is current (K14 LLD 3.1 and 3.8). Raft orders the commands of the nodes. This package gives raft
// its connections and its files, and decides who may form a cluster and who may vote.
package replica

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The times of a node (K14 LLD 3.1).
const (
	// askEvery is how often a node asks the leader whether its book is current, and askTime how long
	// the answer may take.
	askEvery = 500 * time.Millisecond
	askTime  = 2 * time.Second
	// maxAge is how long an answer counts.
	maxAge = 3 * time.Second
	// leaderTime is how long a command or a reader waits for a leader, and leaderPause the time between
	// two attempts.
	leaderTime  = 5 * time.Second
	leaderPause = 100 * time.Millisecond
)

var (
	errNoLeader  = errors.New("no node leads the cluster")
	errNotLeader = errors.New("this node does not lead the cluster")
	errNotFormed = errors.New("the cluster is not formed yet")
)

// Own is what a node has from its unit.
type Own struct {
	Identity *identity.Identity
	Log      *slog.Logger
}

// Settings describe a node and its cluster.
type Settings struct {
	// Node is the name of this node, and Nodes the addresses of all nodes by their names.
	Node  string
	Nodes map[string]string
	// Listen is the address for the other nodes.
	Listen string
	// Directory is on the volume of this node.
	Directory string
	Form      Form
	// Revoke says that K19 belongs to the installation (halts.Found).
	Revoke bool
}

// Node is one node of K14.
type Node struct {
	settings Settings
	log      *slog.Logger
	machine  *machine
	files    *files
	port     *port
	raft     *raft.Raft
	peers    *peers
	answers  *http.Server

	// cluster is the name of the cluster to which the data of this node belong; a node without one
	// does not vote.
	cluster atomic.Pointer[string]
	// data says that there were commands on the volume at the start.
	data bool
	// established is the term in which this node leads and has every command of earlier leaders.
	established atomic.Uint64

	mu sync.Mutex
	// confirmed is the time for which the book is known to be current, and fault why it is not known
	// for a later time.
	confirmed time.Time
	fault     error
	// warned is when the fault was logged last. A start without a fault takes some seconds, too.
	warned time.Time
}

// Open starts a node with the data on its volume. Run has to follow.
func Open(own Own, settings Settings) (*Node, error) {
	opened, err := openFiles(settings.Directory, raftLog(own.Log))
	if err != nil {
		return nil, err
	}
	return start(own, settings, opened)
}

// start starts a node with its files.
func start(own Own, settings Settings, opened *files) (*Node, error) {
	n := &Node{
		settings: settings, log: own.Log, machine: newMachine(), files: opened,
		peers: newPeers(own, settings.Nodes), fault: errNoLeader, warned: time.Now(),
	}
	if err := n.recall(); err != nil {
		return nil, errors.Join(err, opened.close())
	}
	opening, err := openPort(own, settings.Listen, n.self)
	if err != nil {
		return nil, errors.Join(err, opened.close())
	}
	n.port = opening
	logger := raftLog(own.Log)
	transport := newElectorate(&raft.NetworkTransportConfig{
		Logger: logger, Stream: newStream(own, n.port, settings.Nodes), MaxPool: 3, Timeout: askTime,
	}, office{vote: n.mayVote, lead: opened.log.stuck})
	options := raft.DefaultConfig()
	options.LocalID, options.Logger = raft.ServerID(settings.Node), logger
	// A snapshot at least every two hours, with nothing left in the log: what K14 has deleted, such as
	// the text of an old halt, leaves the volume too.
	options.SnapshotInterval, options.SnapshotThreshold, options.TrailingLogs = time.Hour, 1, 0
	n.raft, err = raft.NewRaft(options, n.machine, opened.log, opened.log, opened.snapshots, transport)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("start raft: %w", err), transport.Close(), n.port.close(), opened.close())
	}
	n.answers = n.newAnswers()
	go func() { _ = n.answers.Serve(n.port.questions) }() // ends with the port
	n.log.Info("node of the cluster", "node", settings.Node, "address", n.Address(), "cluster", n.name())
	return n, nil
}

// Address is where the node listens for the others.
func (n *Node) Address() string {
	return n.port.listener.Addr().String()
}

// Run does the work of the node until the context ends, and then closes it.
func (n *Node) Run(ctx context.Context) error {
	var loops sync.WaitGroup
	loops.Go(func() { n.follow(ctx) })
	loops.Go(func() { n.lead(ctx) })
	loops.Wait()
	return n.close()
}

// close ends raft and releases everything. Raft does not end as long as its volume takes nothing; then
// the end of the process has to do.
func (n *Node) close() error {
	ended := make(chan error, 1)
	go func() { ended <- n.end() }()
	for {
		select {
		case err := <-ended:
			return err
		case <-time.After(stuckPause):
			if stuck := n.files.log.stuck(); stuck != nil {
				return stuck
			}
		}
	}
}

// end hands over the leadership, so that the others need no election, and releases everything.
func (n *Node) end() error {
	if len(n.settings.Nodes) > 1 && n.raft.State() == raft.Leader {
		if err := n.raft.LeadershipTransfer().Error(); err != nil {
			n.log.Info("leadership not handed over", "error", err)
		}
	}
	n.peers.client.CloseIdleConnections()
	return errors.Join(n.raft.Shutdown().Error(), n.answers.Close(), n.port.close(), n.files.close())
}

// name returns the name of the cluster to which this node belongs, or nothing.
func (n *Node) name() string {
	return *n.cluster.Load()
}

// mayVote returns why this node must stay out of elections, or nothing.
func (n *Node) mayVote() error {
	if n.name() == "" {
		return errNoVote
	}
	return n.files.log.stuck()
}

// self returns which node of which cluster this is.
func (n *Node) self() member {
	return member{n.settings.Node, n.name()}
}

// Current returns why this node cannot vouch for its book; it is a condition for readiness.
func (n *Node) Current() error {
	_, err := n.vouched()
	return err
}

// Changed returns a channel that is closed with the next change of the book. Whoever takes it before
// reading the state misses nothing.
func (n *Node) Changed() <-chan struct{} {
	_, changed, _ := n.machine.at()
	return changed
}

// State returns the halts in force, if this node can vouch for them. It asks nobody, so that thousands
// can follow the state.
func (n *Node) State() (halts.State, error) {
	confirmed, err := n.vouched()
	if err != nil {
		return halts.State{}, err
	}
	var state halts.State
	n.machine.read(func(book *halts.Book) { state = book.State(wire.At(confirmed)) })
	return state, nil
}

// Look gives the book of this node to a function, which must neither keep nor change it, if the node can
// vouch for it. It asks nobody.
func (n *Node) Look(read func(book *halts.Book)) error {
	_, err := n.vouched()
	if err == nil {
		n.machine.read(read)
	}
	return err
}

// Read gives the book to a function, which must neither keep nor change it. The book has everything
// that any node has confirmed to anybody before.
func (n *Node) Read(ctx context.Context, read func(book *halts.Book)) error {
	ctx, cancel := context.WithTimeout(ctx, leaderTime)
	defer cancel()
	if err := insist(ctx, n.catchUp); err != nil {
		return err
	}
	n.machine.read(read)
	return nil
}

// Propose has a command written into the log of the cluster and returns what it has led to. Every
// command can be repeated without a second effect, so one that gets lost in a change of the leader is
// sent again.
func (n *Node) Propose(ctx context.Context, command halts.Command) (halts.Outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, leaderTime)
	defer cancel()
	var result applied
	err := insist(ctx, func(ctx context.Context) (err error) {
		result, err = n.submit(ctx, command)
		return err
	})
	if err != nil {
		return halts.Outcome{}, err
	}
	// It counts already. This node only waits so that the caller finds it in the book.
	_ = n.machine.wait(ctx, result.Position)
	return result.Outcome, nil
}

// insist repeats something that needs the leader, because after the loss of one it takes a moment until
// there is another.
func insist(ctx context.Context, attempt func(ctx context.Context) error) error {
	for {
		once, cancel := context.WithTimeout(ctx, askTime)
		err := attempt(once)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", halts.ErrNoMajority, err)
		case <-time.After(leaderPause):
		}
	}
}

// submit gives a command to the leader.
func (n *Node) submit(ctx context.Context, command halts.Command) (applied, error) {
	var result applied
	switch leader, err := n.leader(); {
	case err != nil:
		return result, err
	case leader == n.settings.Node:
		return n.write(ctx, command)
	default:
		return result, n.peers.ask(ctx, leader, pathCommands, &command, &result)
	}
}

// leader returns the name of the node that leads.
func (n *Node) leader() (string, error) {
	if _, id := n.raft.LeaderWithID(); id != "" {
		return string(id), nil
	}
	return "", errNoLeader
}
