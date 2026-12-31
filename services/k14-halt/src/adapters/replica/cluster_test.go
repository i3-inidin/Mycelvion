package replica

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/replica/replicatest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// patience is how long a test waits for something that must happen, and doubt how long it watches that
// something does not happen; an election is over sooner.
const (
	patience = 30 * time.Second
	doubt    = 4 * time.Second
)

// cluster is a number of nodes in one process.
type cluster struct {
	*testing.T
	installation *servicetest.Installation
	network      *replicatest.Network
	names        []string
	directory    string
	nodes        map[string]*running
	volumes      map[string]*weary
	log          *output
}

// running is a node with its end.
type running struct {
	*Node
	stop  context.CancelFunc
	ended chan error
}

// output keeps what the nodes log; it is shown when a test fails.
type output struct {
	mu   sync.Mutex
	text strings.Builder
}

func (o *output) Write(line []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(line)
}

// String returns everything until now. Some connections of raft end, and log it, only after their node.
func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

// newCluster returns a cluster in which no node runs yet.
func newCluster(t *testing.T, names ...string) *cluster {
	t.Helper()
	t.Parallel()
	c := &cluster{
		T: t, installation: servicetest.New(t), network: replicatest.New(t, names...), names: names,
		directory: t.TempDir(), nodes: map[string]*running{}, volumes: map[string]*weary{}, log: &output{},
	}
	t.Cleanup(func() {
		for name := range c.nodes {
			c.stop(name)
		}
		if t.Failed() {
			t.Log(c.log)
		}
	})
	return c
}

// formed returns a cluster that has been formed by a first start.
func formed(t *testing.T, names ...string) *cluster {
	t.Helper()
	c := newCluster(t, names...)
	form := Form{Until: time.Now().Add(time.Hour)}
	for _, name := range names {
		c.start(name, form)
	}
	c.vouched(names...)
	return c
}

// start starts a node with the files it has.
func (c *cluster) start(name string, form Form) {
	c.Helper()
	log := slog.New(slog.NewTextHandler(c.log, nil)).With("on", name)
	opened, err := openFiles(c.files(name), raftLog(log))
	if err != nil {
		c.Fatal(err)
	}
	c.volumes[name] = newWeary(opened.log.store)
	opened.log.store = c.volumes[name]
	node, err := start(Own{Identity: c.installation.Identity("k14"), Log: log}, Settings{
		Node: name, Nodes: c.network.Nodes(name), Listen: "127.0.0.1:0", Form: form, Revoke: true,
	}, opened)
	if err != nil {
		c.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	started := &running{Node: node, stop: stop, ended: make(chan error, 1)}
	go func() { started.ended <- node.Run(ctx) }()
	c.network.Place(name, node.Address())
	c.nodes[name] = started
}

// files is the directory of a node.
func (c *cluster) files(name string) string {
	return filepath.Join(c.directory, name)
}

// stop ends nodes in order.
func (c *cluster) stop(names ...string) {
	c.Helper()
	for _, name := range names {
		c.nodes[name].stop()
		if err := <-c.nodes[name].ended; err != nil {
			c.Errorf("node %s ended: %v", name, err)
		}
		delete(c.nodes, name)
	}
}

// wipe takes the files of nodes that do not run.
func (c *cluster) wipe(names ...string) {
	c.Helper()
	for _, name := range names {
		if err := os.RemoveAll(c.files(name)); err != nil {
			c.Fatal(err)
		}
	}
}

// eventually waits until something holds.
func (c *cluster) eventually(what string, holds func() bool) {
	c.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if holds() {
			return
		}
	}
	c.Fatalf("not within %s: %s", patience, what)
}

// vouched waits until nodes vouch for their books.
func (c *cluster) vouched(names ...string) {
	c.Helper()
	for _, name := range names {
		c.eventually("node "+name+" vouches", func() bool { return c.nodes[name].Current() == nil })
	}
}

// silent checks that nodes do not vouch for a while.
func (c *cluster) silent(names ...string) {
	c.Helper()
	for end := time.Now().Add(doubt); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		for _, name := range names {
			if c.nodes[name].Current() == nil {
				c.Fatalf("node %s vouches for its book", name)
			}
		}
	}
}

// reads checks that a reader finds a halt on nodes at once, whichever node has taken it.
func (c *cluster) reads(id wire.ID, names ...string) {
	c.Helper()
	for _, name := range names {
		known := false
		err := c.nodes[name].Read(c.Context(), func(book *halts.Book) { _, known = book.Halt(id) })
		if err != nil || !known {
			c.Errorf("node %s reads the halt: %v, %v", name, known, err)
		}
	}
}

// sees waits until a halt is in force on nodes.
func (c *cluster) sees(target string, names ...string) {
	c.Helper()
	for _, name := range names {
		c.eventually("node "+name+" sees the halt of "+target, func() bool {
			state, err := c.nodes[name].State()
			return err == nil && slices.ContainsFunc(state.Halts, func(halt halts.CurrentHalt) bool {
				return halt.Target == target
			})
		})
	}
}

// leader returns the node that leads, and the others.
func (c *cluster) leader() (leader string, others []string) {
	c.Helper()
	c.eventually("a node leads", func() bool {
		for name, node := range c.nodes {
			if node.Leads() != 0 {
				leader = name
			}
		}
		return leader != ""
	})
	return leader, slices.DeleteFunc(slices.Clone(c.names), func(name string) bool { return name == leader })
}

// cause is somebody who may order halts.
func cause() halts.Cause {
	origin := halts.Origin{Run: wire.NewID(), Purpose: "operations"}
	return halts.Cause{Origin: origin, Principal: halts.Rule, Authority: halts.ByRule}
}

// newOrder returns the order to halt a tool.
func newOrder(target string) halts.Command {
	return halts.Command{Order: &halts.Order{
		ID: wire.NewID(), Key: "k01/" + target, Content: wire.SHA256([]byte(target)),
		Scope: halts.Tool, Target: target, Effect: halts.Stop, Reason: halts.Reason{Code: "test"}, Cause: cause(),
	}}
}

// propose has a command written at a node; it must succeed.
func (c *cluster) propose(name string, command halts.Command) halts.Halt {
	c.Helper()
	outcome, err := c.nodes[name].Propose(c.Context(), command)
	if err != nil || outcome.Fault != "" {
		c.Fatalf("outcome %+v, %v", outcome, err)
	}
	return outcome.Halt
}
