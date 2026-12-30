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
	// proposeTime is how long a command waits for a leader, and proposePause the time between two
	// attempts.
	proposeTime  = 5 * time.Second
	proposePause = 100 * time.Millisecond
)

// ErrNoMajority is returned while this node cannot know whether its book is current.
var ErrNoMajority = errors.New("no majority of the nodes confirms the halts")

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
	logger := raftLog(own.Log)
	opened, err := openFiles(settings.Directory, logger)
	if err != nil {
		return nil, err
	}
	n := &Node{
		settings: settings, log: own.Log, machine: newMachine(), files: opened,
		peers: newPeers(own, settings.Nodes), fault: errNoLeader, warned: time.Now(),
	}
	if err := n.recall(); err != nil {
		return nil, errors.Join(err, opened.close())
	}
	n.port, err = openPort(own, settings.Listen, n.self)
	if err != nil {
		return nil, errors.Join(err, opened.close())
	}
	transport := newElectorate(&raft.NetworkTransportConfig{
		Logger: logger, Stream: newStream(own, n.port, settings.Nodes), MaxPool: 3, Timeout: askTime,
	}, func() bool { return n.name() != "" })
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

// close hands over the leadership, so that the others need no election, and releases everything.
func (n *Node) close() error {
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

// State returns the halts in force, if this node can vouch for them.
func (n *Node) State() (halts.State, error) {
	confirmed, err := n.vouched()
	if err != nil {
		return halts.State{}, err
	}
	var state halts.State
	n.machine.read(func(book *halts.Book) { state = book.State(wire.At(confirmed)) })
	return state, nil
}

// Propose has a command written into the log of the cluster and returns what it has led to. Every
// command can be repeated without a second effect, so one that gets lost in a change of the leader is
// sent again.
func (n *Node) Propose(ctx context.Context, command halts.Command) (halts.Outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, proposeTime)
	defer cancel()
	for {
		result, err := n.submit(ctx, command)
		if err == nil {
			// It counts already. This node only waits so that the caller finds it in the book.
			_ = n.machine.wait(ctx, result.Position)
			return result.Outcome, nil
		}
		select {
		case <-ctx.Done():
			return halts.Outcome{}, fmt.Errorf("%w: %w", ErrNoMajority, err)
		case <-time.After(proposePause):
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
		return n.write(command)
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
