// How a node comes to a book it can vouch for: it forms a cluster if the operator allows that, or gets
// the data from the others, and from then on asks the leader again and again.

package replica

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Form is the operator's permission to form a new cluster, the same on every node (K14 LLD 3.8).
// Without it a node without data waits for the others, because an empty book releases everything.
type Form struct {
	// AfterLoss says that there was a cluster and that its data are lost.
	AfterLoss bool
	// Until is the end of the permission; the zero time means that there is none.
	Until time.Time
}

// valid reports whether the permission counts now.
func (f Form) valid() bool {
	return time.Now().Before(f.Until)
}

// permitted returns the name of the cluster that the permission is for. Nodes that know another number
// of nodes have another name for it, so they do not come together. A later permission has another end,
// so no two clusters have the same name.
func (n *Node) permitted() string {
	form, reason := n.settings.Form, "first-start"
	if form.AfterLoss {
		reason = "after-loss"
	}
	return fmt.Sprintf("%s-of-%d-%s", reason, len(n.settings.Nodes), form.Until.UTC().Format("20060102t150405z"))
}

// recall finds out to which cluster the data on the volume belong. The name of a cluster without data
// was written just before it should have been formed; it counts only for the same permission.
func (n *Node) recall() error {
	owner, err := n.files.member()
	if err != nil {
		return err
	}
	if owner.node != "" && owner.node != n.settings.Node {
		return fmt.Errorf("the files belong to node %s, but the settings say that this is node %s",
			owner.node, n.settings.Node)
	}
	if n.data, err = n.files.hasCommands(); err != nil {
		return fmt.Errorf("read the log: %w", err)
	}
	if !n.data && owner.cluster != n.permitted() {
		owner.cluster = ""
	}
	n.cluster.Store(&owner.cluster)
	return nil
}

// standing says what this node knows of a cluster.
func (n *Node) standing() standing {
	own := standing{Data: n.data || n.machine.founded()}
	if n.settings.Form.valid() {
		own.Permission = n.permitted()
	}
	return own
}

// follow asks the leader again and again whether the book is current.
func (n *Node) follow(ctx context.Context) {
	tick := time.NewTicker(askEvery)
	defer tick.Stop()
	for {
		asked := time.Now()
		n.note(asked, n.confirm(ctx))
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// confirm returns nil if the book has everything that was decided before now. Without any data it tries
// to form a cluster.
func (n *Node) confirm(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	if !n.standing().Data {
		return errors.Join(errNotFormed, n.form(ctx))
	}
	err := n.catchUp(ctx)
	if trouble := n.files.log.trouble(); err != nil && trouble != nil {
		return fmt.Errorf("%w (%w)", trouble, err)
	}
	return err
}

// catchUp waits until the book has everything that the leader knows now.
func (n *Node) catchUp(ctx context.Context) error {
	reached, err := n.askLeader(ctx)
	if err != nil {
		return err
	}
	if err := n.machine.wait(ctx, reached.Position); err != nil {
		return err
	}
	return n.join(ctx, reached.Cluster)
}

// askLeader returns how far the log of the cluster is.
func (n *Node) askLeader(ctx context.Context) (progress, error) {
	var reached progress
	switch leader, err := n.leader(); {
	case err != nil:
		return reached, err
	case leader == n.settings.Node:
		return n.verify(ctx)
	default:
		return reached, n.peers.ask(ctx, leader, pathProgress, nil, &reached)
	}
}

// join makes the node a member of a cluster whose data it has. From then on it votes.
func (n *Node) join(ctx context.Context, cluster string) error {
	switch own := n.name(); own {
	case cluster:
		return nil
	case "":
		owner := member{n.settings.Node, cluster}
		if err := within(ctx, func() error { return n.files.keepMember(owner) }); err != nil {
			return err
		}
		n.cluster.Store(&cluster)
		n.log.Info("belongs to a cluster", "node", n.settings.Node, "cluster", cluster)
		return nil
	default:
		return fmt.Errorf("the leader belongs to the cluster %q, this node to %q", cluster, own)
	}
}

// form begins a new cluster if the operator allows it and nobody has the data of one. For the first
// start every node has to say so; after a loss a majority is enough, because the new cluster halts
// everything.
func (n *Node) form(ctx context.Context) error {
	form := n.settings.Form
	if !form.valid() {
		return errors.New("this node has no data and no permission to form a cluster")
	}
	agree, needed := 0, len(n.settings.Nodes)
	if form.AfterLoss {
		needed = needed/2 + 1
	}
	var missing error
	for reply := range n.askAll(ctx) {
		switch {
		case reply.err != nil:
			missing = reply.err
		case reply.Data:
			return fmt.Errorf("node %s has the data of a cluster; this node waits for them", reply.node)
		case reply.Permission != n.permitted():
			return fmt.Errorf("node %s may form %q, this node %q", reply.node, reply.Permission, n.permitted())
		default:
			agree++
		}
	}
	if agree < needed {
		return fmt.Errorf("%d of %d nodes are ready to form a cluster: %w", agree, needed, missing)
	}
	return n.begin(ctx)
}

// reply is what a node says about itself, or why it says nothing.
type reply struct {
	standing
	node string
	err  error
}

// askAll returns the replies of all nodes, this one included.
func (n *Node) askAll(ctx context.Context) <-chan reply {
	replies := make(chan reply, len(n.settings.Nodes))
	var asked sync.WaitGroup
	for node := range n.settings.Nodes {
		asked.Go(func() {
			found := reply{node: node, standing: n.standing()}
			if node != n.settings.Node {
				found.standing = standing{}
				found.err = n.peers.ask(ctx, node, pathStanding, nil, &found.standing)
			}
			replies <- found
		})
	}
	go func() {
		asked.Wait()
		close(replies)
	}()
	return replies
}

// begin gives raft the nodes of the new cluster. Every node does so with the same list.
func (n *Node) begin(ctx context.Context) error {
	if err := n.join(ctx, n.permitted()); err != nil {
		return err
	}
	var cluster raft.Configuration
	for _, node := range slices.Sorted(maps.Keys(n.settings.Nodes)) {
		server := raft.Server{ID: raft.ServerID(node), Address: raft.ServerAddress(node)}
		cluster.Servers = append(cluster.Servers, server)
	}
	err := within(ctx, func() error { return n.raft.BootstrapCluster(cluster).Error() })
	if err != nil && !errors.Is(err, raft.ErrCantBootstrap) { // another node was faster
		return fmt.Errorf("form a cluster: %w", err)
	}
	return nil
}

// note remembers the answer of the leader. A lasting fault is logged once a minute.
func (n *Node) note(asked time.Time, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case err == nil && n.fault != nil:
		n.log.Info("vouches for the halts", "node", n.settings.Node)
	case err != nil && (n.fault == nil || time.Since(n.warned) > repeatTime):
		n.warned = time.Now()
		n.log.Warn("cannot confirm the halts", "node", n.settings.Node, "error", err)
	}
	if err == nil {
		n.confirmed = asked
	}
	n.fault = err
}

// vouched returns the time for which the book is known to be current.
func (n *Node) vouched() (time.Time, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.confirmed.IsZero() || time.Since(n.confirmed) > maxAge {
		return time.Time{}, fmt.Errorf("%w: %v", halts.ErrNoMajority, n.fault)
	}
	return n.confirmed, nil
}
