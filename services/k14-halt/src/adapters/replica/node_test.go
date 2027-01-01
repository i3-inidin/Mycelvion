package replica

import (
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// One node is enough for development. What it knows survives a restart, from the log and from a
// snapshot.
func TestAlone(t *testing.T) {
	c := formed(t, "1")
	c.propose("1", newOrder("mail-gateway"))
	before, err := c.nodes["1"].State()
	if err != nil || len(before.Halts) != 1 {
		t.Fatalf("state %+v, %v", before, err)
	}
	for _, from := range []string{"log", "snapshot"} {
		if from == "snapshot" {
			if err := c.nodes["1"].raft.Snapshot().Error(); err != nil {
				t.Fatal(err)
			}
		}
		c.stop("1")
		c.start("1", Form{})
		c.vouched("1")
		after, err := c.nodes["1"].State()
		if err != nil || after.Version != before.Version || len(after.Halts) != 1 {
			t.Errorf("after a restart from the %s: %+v, %v", from, after, err)
		}
	}
}

// The leader lets happen what time alone brings about.
func TestDue(t *testing.T) {
	c := formed(t, "1")
	halt := c.propose("1", newOrder("mail-gateway"))
	c.propose("1", halts.Command{Approve: &halts.Approve{
		Halt: halt.ID, Revision: halt.Revision,
		Approval:  halts.Approval{Author: halts.Rule, Justification: "corrected", Approved: wire.Now()},
		Statement: jsontext.Value(`{}`), Cause: cause(),
	}})
	c.eventually("the observation ends", func() bool {
		state, err := c.nodes["1"].State()
		return err == nil && len(state.Halts) == 0
	})
}

// A first start needs every node. Afterwards every node takes commands, and all have the same book.
func TestFirstStart(t *testing.T) {
	c := newCluster(t, "1", "2", "3")
	form := Form{Until: time.Now().Add(time.Hour)}
	c.start("1", form)
	c.start("2", form)
	c.silent("1", "2")
	c.start("3", form)
	c.vouched(c.names...)
	for _, name := range c.names {
		halt := c.propose(name, newOrder("tool-"+name))
		c.reads(halt.ID, c.names...)
		c.sees("tool-"+name, c.names...)
	}
	if _, err := c.nodes["1"].Propose(t.Context(), newOrder("tool-1")); err != nil {
		t.Error("a repeat fails:", err)
	}
	if state, err := c.nodes["2"].State(); err != nil || len(state.Halts) != 3 {
		t.Errorf("state %+v, %v", state, err)
	}
}

// Without the operator's permission nothing is formed, because an empty book releases everything.
// Nodes with different permissions do not come together either.
func TestNoPermission(t *testing.T) {
	c := newCluster(t, "1", "2", "3")
	c.start("1", Form{})
	c.start("2", Form{Until: time.Now().Add(time.Hour)})
	c.start("3", Form{Until: time.Now().Add(2 * time.Hour)})
	c.silent(c.names...)
}

// A mistake in the addresses must not make one node count for two.
func TestMixedUpAddresses(t *testing.T) {
	c := newCluster(t, "1", "2", "3")
	form := Form{Until: time.Now().Add(time.Hour)}
	c.start("1", form)
	c.start("2", form)
	c.network.Place("3", c.nodes["2"].Address())
	c.silent("1", "2")
}

// Files must not get to another node: it would vote a second time in the name of the first one.
func TestMixedUpFiles(t *testing.T) {
	c := formed(t, "1")
	c.stop("1")
	node, err := Open(Own{Identity: c.installation.Identity("k14"), Log: slog.New(slog.DiscardHandler)}, Settings{
		Node: "2", Nodes: map[string]string{"1": "", "2": "", "3": ""}, Listen: "127.0.0.1:0", Directory: c.files("1"),
	})
	if err == nil {
		t.Errorf("node 2 opens the files of node 1: %v", node.close())
	}
}

// When the leader stops, another node takes over, and commands wait for it. The first one gets what it
// has missed when it is back.
func TestLeaderStops(t *testing.T) {
	c := formed(t, "1", "2", "3")
	leader, others := c.leader()
	c.stop(leader)
	c.propose(others[0], newOrder("mail-gateway"))
	c.sees("mail-gateway", others...)
	c.start(leader, Form{})
	c.sees("mail-gateway", leader)
}

// A leader without the others vouches for nothing and takes no commands; the others go on.
func TestLeaderCutOff(t *testing.T) {
	c := formed(t, "1", "2", "3")
	leader, others := c.leader()
	c.network.Cut(leader, true)
	cut := time.Now()
	c.eventually("the leader stops vouching", func() bool { return c.nodes[leader].Current() != nil })
	if took := time.Since(cut); took > maxAge+2*time.Second {
		t.Errorf("the leader vouched for %s", took)
	}
	if _, err := c.nodes[leader].Propose(t.Context(), newOrder("crm-gateway")); !errors.Is(err, halts.ErrNoMajority) {
		t.Errorf("without a majority: %v", err)
	}
	if err := c.nodes[leader].Read(t.Context(), func(*halts.Book) {}); !errors.Is(err, halts.ErrNoMajority) {
		t.Errorf("a reader without a majority: %v", err)
	}
	c.propose(others[0], newOrder("mail-gateway"))
	c.sees("mail-gateway", others...)
	c.network.Cut(leader, false)
	c.sees("mail-gateway", leader)
}

// A node that has lost its files must not help an older book to a majority.
func TestLostFiles(t *testing.T) {
	c := formed(t, "1", "2", "3")
	c.stop("3")
	c.propose("1", newOrder("mail-gateway"))
	c.stop("1", "2")
	c.wipe("2")
	c.start("2", Form{})
	c.start("3", Form{})
	c.silent("2", "3")
	c.start("1", Form{})
	c.sees("mail-gateway", c.names...)
	c.stop("1") // node 2 has everything again, so it votes
	c.propose("2", newOrder("crm-gateway"))
	c.sees("crm-gateway", "2", "3")
}

// After a loss everything is halted, and files of the lost cluster that come back change nothing.
func TestAfterLoss(t *testing.T) {
	c := formed(t, "1", "2", "3")
	c.propose("1", newOrder("mail-gateway"))
	c.sees("mail-gateway", c.names...)
	c.stop(c.names...)
	c.wipe("1", "2")
	form := Form{AfterLoss: true, Until: time.Now().Add(2 * time.Hour)}
	c.start("1", form)
	c.start("2", form)
	c.vouched("1", "2")
	c.start("3", Form{})
	c.silent("3")
	state, err := c.nodes["1"].State()
	if err != nil || len(state.Halts) != 1 || state.Halts[0].Scope != halts.Installation ||
		state.Halts[0].Reason.Code != halts.StateLost {
		t.Errorf("state %+v, %v", state, err)
	}
	var open []halts.Revocation
	err = c.nodes["1"].Read(t.Context(), func(book *halts.Book) { open = book.Revocations() })
	if err != nil || len(open) != 1 || open[0].Scope != halts.Installation {
		t.Errorf("to be revoked %+v, %v", open, err)
	}
}
