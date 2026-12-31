// Package replicatest gives tests a network between the nodes of K14, their callers and the components
// they call, from which a test can take each of them away.
package replicatest

import (
	"net"
	"strings"
	"sync/atomic"
	"testing"
)

// Where connections come from that no single node opens.
const (
	callers = "callers"
	nodes   = "nodes"
)

const scheme = "https://"

// Network connects nodes in one process. Every way to a node has a gate of its own, so that a test can
// take a node away without stopping it.
type Network struct {
	names []string
	gates map[way]*gate
	// between has the addresses at which the nodes reach each other, and front is the one for callers.
	between map[way]string
	front   string
}

// way is the way from one node, or from the callers, to a node or another component.
type way struct {
	from, to string
}

// New returns a network for the named nodes; it ends with the test.
func New(t *testing.T, names ...string) *Network {
	t.Helper()
	network := &Network{names: names, gates: map[way]*gate{}, between: map[way]string{}}
	var doors []*gate
	for _, to := range names {
		door := newGate(t)
		network.gates[way{callers, to}], doors = door, append(doors, door)
		for _, from := range names {
			network.between[way{from, to}] = network.open(t, way{from, to})
		}
	}
	network.front = listen(t, inTurn(doors))
	return network
}

// open makes a gate with an address of its own.
func (n *Network) open(t *testing.T, between way) string {
	t.Helper()
	opened := newGate(t)
	n.gates[between] = opened
	return listen(t, func(incoming net.Conn) {
		if !opened.connect(incoming) {
			_ = incoming.Close()
		}
	})
}

// listen gives every connection to a new port to a function, until the test ends.
func listen(t *testing.T, take func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			incoming, err := listener.Accept()
			if err != nil {
				return
			}
			go take(incoming)
		}
	}()
	return listener.Addr().String()
}

// inTurn leads every caller to the next node, as a name does that stands for all of them. Like a client
// that knows several addresses for a name, it passes over a node that refuses the connection.
func inTurn(doors []*gate) func(net.Conn) {
	var turn atomic.Int64
	return func(incoming net.Conn) {
		next := int(turn.Add(1))
		for index := range doors {
			if doors[(next+index)%len(doors)].connect(incoming) {
				return
			}
		}
		_ = incoming.Close()
	}
}

// Nodes returns the addresses of all nodes as one of them has to use them.
func (n *Network) Nodes(from string) map[string]string {
	addresses := map[string]string{}
	for _, to := range n.names {
		addresses[to] = n.between[way{from, to}]
	}
	return addresses
}

// Front returns the address at which other components find the nodes.
func (n *Network) Front() string {
	return scheme + n.front
}

// Reach returns the address at which the nodes find another component, so that Cut can take that one
// away too. It has to come before the nodes start.
func (n *Network) Reach(t *testing.T, component, address string) string {
	t.Helper()
	between := way{nodes, component}
	entrance := n.open(t, between)
	n.gates[between].place(strings.TrimPrefix(address, scheme))
	return scheme + entrance
}

// Place says where a node listens for the others now. A node that has vanished is there again.
func (n *Network) Place(node, address string) {
	for between, each := range n.gates {
		switch {
		case between.from == callers:
		case between.to == node:
			each.place(address)
		case between.from == node:
			each.vanish(false)
		}
	}
}

// Serve says where a node listens for callers now.
func (n *Network) Serve(node, address string) {
	n.gates[way{callers, node}].place(strings.TrimPrefix(address, scheme))
}

// Cut takes a node away from the others, or another component away from the nodes; with false it brings
// it back. Callers still reach a node.
func (n *Network) Cut(name string, away bool) {
	for between, each := range n.gates {
		if between.from != callers && (between.from == name || between.to == name) {
			each.cut(away)
		}
	}
}

// Vanish takes a node away as a loss of power does: its connections stay open, but nothing comes over
// them any more, and new ones lead to nothing. Place and Serve bring a node with this name back.
func (n *Network) Vanish(node string) {
	for between, each := range n.gates {
		if between.from == node || between.to == node {
			each.vanish(true)
		}
	}
}
