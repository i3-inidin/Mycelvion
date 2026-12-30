// Package replicatest gives tests a network between the nodes of K14 that they can cut.
package replicatest

import (
	"io"
	"net"
	"sync"
	"testing"
)

// Network connects nodes in one process. Every way from one node to another has a gate of its own, so
// that a test can take a node away from the others without stopping it.
type Network struct {
	names []string
	gates map[way]*gate
}

// way is the way from one node to another.
type way struct {
	from, to string
}

// New returns a network for the named nodes; it ends with the test.
func New(t *testing.T, names ...string) *Network {
	t.Helper()
	network := &Network{names: names, gates: map[way]*gate{}}
	for _, from := range names {
		for _, to := range names {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			opened := &gate{listener: listener, open: map[net.Conn]struct{}{}}
			network.gates[way{from, to}] = opened
			go opened.accept()
			t.Cleanup(func() {
				_ = listener.Close()
				opened.cut(true)
			})
		}
	}
	return network
}

// Nodes returns the addresses of all nodes as one of them has to use them.
func (n *Network) Nodes(from string) map[string]string {
	addresses := map[string]string{}
	for _, to := range n.names {
		addresses[to] = n.gates[way{from, to}].listener.Addr().String()
	}
	return addresses
}

// Place says where a node listens now.
func (n *Network) Place(node, address string) {
	for _, from := range n.names {
		n.gates[way{from, node}].place(address)
	}
}

// Cut takes a node away from the others or, with false, brings it back.
func (n *Network) Cut(node string, away bool) {
	for between, each := range n.gates {
		if between.from == node || between.to == node {
			each.cut(away)
		}
	}
}

// gate passes connections on to a node.
type gate struct {
	listener net.Listener

	mu     sync.Mutex
	target string
	closed bool
	open   map[net.Conn]struct{}
}

// place sets where the node listens.
func (g *gate) place(address string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.target = address
}

// cut closes or opens the gate. With a closed one no connection survives.
func (g *gate) cut(away bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = away
	for each := range g.open {
		_ = each.Close()
	}
	clear(g.open)
}

// accept takes connections until the test ends.
func (g *gate) accept() {
	for {
		incoming, err := g.listener.Accept()
		if err != nil {
			return
		}
		go g.connect(incoming)
	}
}

// connect passes one connection on.
func (g *gate) connect(incoming net.Conn) {
	outgoing, connected := g.dial(incoming)
	if !connected {
		_ = incoming.Close()
		return
	}
	go pass(incoming, outgoing)
	pass(outgoing, incoming)
}

// dial connects to the node if the gate is open.
func (g *gate) dial(incoming net.Conn) (net.Conn, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.target == "" {
		return nil, false
	}
	outgoing, err := net.Dial("tcp", g.target)
	if err != nil {
		return nil, false
	}
	g.open[incoming], g.open[outgoing] = struct{}{}, struct{}{}
	return outgoing, true
}

// pass copies one direction and closes both ends with its end.
func pass(to, from net.Conn) {
	_, _ = io.Copy(to, from)
	_ = to.Close()
	_ = from.Close()
}
