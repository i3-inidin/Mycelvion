package main

import (
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/replica/replicatest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/api"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// names are those of the instances in a cluster.
var names = []string{"1", "2", "3"}

// cluster is an installation with three instances of K14. Other components find them under one address
// that leads every new connection to the next instance, as the name k14 does.
type cluster struct {
	*installation
	network *replicatest.Network
	units   map[string]*trusttest.Unit
	volumes map[string]string
	special map[string]string
}

// newCluster starts three instances for the first time, as in a customer's installation.
func newCluster(t *testing.T, special map[string]string) *cluster {
	t.Helper()
	c := planCluster(t, special)
	c.form()
	return c
}

// planCluster returns a cluster in which no instance runs yet. The components that the instances call can
// be taken away.
func planCluster(t *testing.T, special map[string]string) *cluster {
	t.Helper()
	kernel, network := trusttest.New(t), replicatest.New(t, names...)
	c := &cluster{
		installation: answering(t, kernel, network.Front()), network: network,
		units: map[string]*trusttest.Unit{}, volumes: map[string]string{},
		special: map[string]string{
			"PROFILE":     "standard",
			"INSTANCES":   "k14-1:8443,k14-2:8443,k14-3:8443",
			"K02_ADDRESS": network.Reach(t, "k02", kernel.Issuer.Address),
			"K03_ADDRESS": network.Reach(t, "k03", kernel.Rules.Address),
			"K13_ADDRESS": network.Reach(t, "k13", kernel.Chain.Address),
			"K18_ADDRESS": network.Reach(t, "k18", kernel.Vault.Address),
		},
	}
	maps.Copy(c.special, special)
	return c
}

// form starts all instances for the first time. Without the operator's permission nothing would happen.
func (c *cluster) form() {
	c.Helper()
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, name := range names {
		c.volumes[name] = c.TempDir()
		c.start(name, map[string]string{"FORM": "first-start", "FORM_UNTIL": until})
	}
	c.Cleanup(func() { // before the volumes are taken away
		for name := range c.units {
			c.stop(name)
		}
	})
	c.ready(names...)
}

// start starts an instance with the volume it has.
func (c *cluster) start(name string, permission map[string]string) {
	c.Helper()
	nodes := c.network.Nodes(name)
	all := settings(c.T)
	maps.Copy(all, c.special)
	maps.Copy(all, permission)
	all["INSTANCE"], all["DATA_DIR"] = name, c.volumes[name]
	all["RAFT_INSTANCES"] = strings.Join([]string{nodes["1"], nodes["2"], nodes["3"]}, ",")
	c.units[name] = c.kernel.Start(component(), all)
	c.network.Place(name, c.units[name].Log.Attribute(c.T, "node of the cluster", "address"))
	c.network.Serve(name, c.units[name].Log.Attribute(c.T, "ready", "address"))
}

// stop ends instances in order.
func (c *cluster) stop(instances ...string) {
	c.Helper()
	for _, name := range instances {
		if err := c.units[name].Stop(); err != nil {
			c.Errorf("instance %s ended: %v", name, err)
		}
		delete(c.units, name)
	}
}

// ready waits until instances vouch for the halts.
func (c *cluster) ready(instances ...string) {
	c.Helper()
	for _, name := range instances {
		c.eventually("instance "+name+" is ready", func() (bool, any) {
			report := c.units[name].Report()
			return report.Ready, report.Reasons
		})
	}
}

// blind waits until an instance does not vouch for the halts any more, and says why.
func (c *cluster) blind(name string) {
	c.Helper()
	c.eventually("instance "+name+" does not vouch any more", func() (bool, any) {
		report := c.units[name].Report()
		return !report.Ready && strings.HasPrefix(report.Reasons[0], "majority: "), report.Reasons
	})
}

// crossing is a component that follows the halts with the library that all of them have.
type crossing struct {
	*halt.Follower
}

// follow starts crossings that read or, with actions, also act, and waits until they have the state.
func (c *cluster) follow(number int, actions bool) []crossing {
	c.Helper()
	started := make([]crossing, number)
	for index := range started {
		calls := c.kernel.Client("k09", halt.Provider(c.address), nil)
		log := slog.New(slog.DiscardHandler)
		started[index] = crossing{halt.NewFollower(calls, servicetest.Catalogue(c.T, "k09"), actions, log)}
		go func() { _ = started[index].Run(c.Context()) }()
	}
	c.eventually("every crossing has the state", func() (bool, any) {
		for _, each := range started {
			if err := each.Current(); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	return started
}

// answer returns the code with which a crossing refuses a call that uses a tool, or nothing.
func (c crossing) answer(tool string) string {
	refused := c.CheckUse(callctx.NewCall("answer"), halt.Use{Scope: halt.Tool, Target: tool})
	if refused == nil {
		return ""
	}
	return refused.Code
}

// answers waits until all crossings give the same answer to calls that use a tool.
func (c *cluster) answers(crossings []crossing, tool, want string) {
	c.Helper()
	c.eventually(fmt.Sprintf("every crossing answers a call with %s with %q", tool, want), func() (bool, any) {
		for _, each := range crossings {
			if found := each.answer(tool); found != want {
				return false, found
			}
		}
		return true, nil
	})
}

// unharmed checks until the end of the test that the crossings never halt for want of a current state.
func (c *cluster) unharmed(crossings []crossing) {
	stop, stopped := make(chan struct{}), make(chan struct{})
	c.Cleanup(func() {
		close(stop)
		<-stopped
	})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
			for number, each := range crossings {
				if err := each.Current(); err != nil {
					c.Errorf("crossing %d halts everything: %v", number, err)
					return
				}
			}
		}
	}()
}

// reaches lets a person halt a tool and waits until every crossing knows it. It writes down how long that
// took, for an instance has just gone.
func (c *cluster) reaches(crossings []crossing, tool string) {
	c.Helper()
	gone := time.Now()
	c.insist(anna, tool)
	taken := time.Since(gone)
	c.answers(crossings, tool, halted)
	c.Logf("%s: the order is taken after %.1f s, and every crossing knows it after %.1f s",
		tool, taken.Seconds(), time.Since(gone).Seconds())
}

// rule lets K21 halt a tool. There is no person behind it, and so no token.
func (c *cluster) rule(tool string) {
	c.Helper()
	ctx, cancel := callctx.With(c.Context(), callctx.NewCall("system.incidents"))
	defer cancel()
	calls := c.kernel.Client("k21", client.Provider{Workload: "k14", Address: c.address, Contract: api.Halt}, nil)
	order := wish(halts.Tool, tool)
	input := client.Input{Body: order, Header: http.Header{"Idempotency-Key": {order.Key}}}
	var found halts.Halt
	if _, err := calls.Call(ctx, "orderHalt", input, &found); err != nil || found.State != halts.Active {
		c.Errorf("K21 halts %s: %+v, %v", tool, found, err)
	}
}

// insist lets a person order to halt a tool until K14 has taken the order, always with the same key.
func (c *cluster) insist(person wire.Pseudonym, tool string) {
	c.Helper()
	order := wish(halts.Tool, tool)
	input := client.Input{Body: order, Header: http.Header{"Idempotency-Key": {order.Key}}}
	c.eventually("K14 halts "+tool, func() (bool, any) {
		var found halts.Halt
		_, err := c.people[person].Call(c.signedIn(person), "orderHalt", input, &found)
		return err == nil && found.State == halts.Active, err
	})
}
