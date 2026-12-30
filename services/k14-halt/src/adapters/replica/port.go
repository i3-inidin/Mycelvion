// The port between the nodes of K14. Raft's messages and the questions of peers.go share it; the
// protocol on which both sides agree during the handshake tells them apart.

package replica

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

const (
	raftProtocol = "mycelvion-k14-raft"
	askProtocol  = "http/1.1"

	handshakeTime = 10 * time.Second
	// connectionLife ends every connection, so that a certificate revoked since then loses its place.
	connectionLife = time.Hour
	// maxConnections is far above what four other nodes need.
	maxConnections = 64
	acceptPause    = 100 * time.Millisecond
)

// member is a node of a cluster; a node that belongs to none has no name for it. A connection of raft
// says for which member it is, and the files of a node whose they are, so that a mistake in the numbers
// or addresses of the nodes never makes one node count for two.
type member struct {
	node, cluster string
}

// String returns the member as the name of a server.
func (m member) String() string {
	return m.node + "." + m.cluster
}

// parseMember reads the name of a server.
func parseMember(text string) member {
	node, cluster, _ := strings.Cut(text, ".")
	return member{node, cluster}
}

// port accepts the connections of other nodes.
type port struct {
	listener net.Listener
	settings *tls.Config
	workload string
	// self says which node of which cluster this is now.
	self      func() member
	log       *slog.Logger
	raft      *lane
	questions *lane

	mu     sync.Mutex
	open   map[*connection]struct{}
	closed bool
}

// openPort listens for the other nodes, which have the same name in their certificates.
func openPort(own Own, address string, self func() member) (*port, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen for other nodes: %w", err)
	}
	settings := own.Identity.ServerTLS(true)
	settings.NextProtos = []string{raftProtocol, askProtocol}
	node := self().node
	opened := &port{
		listener: listener, settings: settings, workload: own.Identity.Name().Component,
		self: self, log: own.Log, raft: newLane(node), questions: newLane(node),
		open: map[*connection]struct{}{},
	}
	go opened.accept()
	return opened, nil
}

// accept takes connections until the port is closed.
func (p *port) accept() {
	for {
		raw, err := p.listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			p.log.Warn("connection of another node not accepted", "error", err)
			time.Sleep(acceptPause)
			continue
		}
		go p.admit(raw)
	}
}

// admit lets a node in and hands its connection to the part that speaks its protocol.
func (p *port) admit(raw net.Conn) {
	bounded, err := p.bound(raw)
	if err != nil {
		_ = raw.Close()
		p.log.Warn("connection of another node refused", "error", err)
		return
	}
	secured := tls.Server(bounded, p.settings)
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTime)
	defer cancel()
	lane, err := p.check(ctx, secured)
	if err != nil {
		_ = secured.Close()
		p.log.Warn("connection of another node refused", "error", err)
		return
	}
	lane.take(secured)
}

// check finds out who is calling, in which protocol and for whom. A node with the data of another
// cluster must not bring them in, for example after its disk was away while a new cluster was formed.
func (p *port) check(ctx context.Context, secured *tls.Conn) (*lane, error) {
	if err := secured.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	state, self := secured.ConnectionState(), p.self()
	peer, known := identity.Peer(&state)
	target := parseMember(state.ServerName)
	switch {
	case !known || peer.Component != p.workload:
		return nil, fmt.Errorf("%q is not a node of %s", peer.Component, p.workload)
	case state.NegotiatedProtocol == askProtocol:
		return p.questions, nil
	case state.NegotiatedProtocol != raftProtocol:
		return nil, errors.New("no common protocol")
	case target.node != self.node, self.cluster != "" && target.cluster != self.cluster:
		return nil, fmt.Errorf("it is for %q, this is %q", target, self)
	}
	return p.raft, nil
}

// connection is a connection of the port that ends by itself.
type connection struct {
	net.Conn
	port *port
	end  *time.Timer
}

// bound gives a connection one of the places and an end.
func (p *port) bound(raw net.Conn) (*connection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || len(p.open) >= maxConnections {
		return nil, fmt.Errorf("%d connections are open", len(p.open))
	}
	bounded := &connection{Conn: raw, port: p}
	bounded.end = time.AfterFunc(connectionLife, func() { _ = bounded.Close() })
	p.open[bounded] = struct{}{}
	return bounded, nil
}

// Close implements net.Conn.
func (c *connection) Close() error {
	c.port.mu.Lock()
	c.end.Stop()
	delete(c.port.open, c)
	c.port.mu.Unlock()
	return c.Conn.Close()
}

// close ends the port with all its connections.
func (p *port) close() error {
	err := p.listener.Close()
	p.mu.Lock()
	p.closed = true
	left := make([]*connection, 0, len(p.open))
	for each := range p.open {
		left = append(left, each)
	}
	p.mu.Unlock()
	for _, each := range left {
		_ = each.Close()
	}
	return errors.Join(err, p.raft.Close(), p.questions.Close())
}

// lane is a listener for the connections of one protocol. Its address is the name of the node, so
// that raft knows every node by the same name on all machines.
type lane struct {
	waiting chan net.Conn
	node    nodeName
	closed  chan struct{}
	end     func()
}

// nodeName is a net.Addr.
type nodeName string

// Network implements net.Addr.
func (n nodeName) Network() string { return "k14" }

// String implements net.Addr.
func (n nodeName) String() string { return string(n) }

// newLane returns a lane without connections.
func newLane(node string) *lane {
	created := &lane{waiting: make(chan net.Conn), node: nodeName(node), closed: make(chan struct{})}
	created.end = sync.OnceFunc(func() { close(created.closed) })
	return created
}

// take hands over a connection.
func (l *lane) take(secured net.Conn) {
	select {
	case l.waiting <- secured:
	case <-l.closed:
		_ = secured.Close()
	}
}

// Accept implements net.Listener.
func (l *lane) Accept() (net.Conn, error) {
	select {
	case secured := <-l.waiting:
		return secured, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close implements net.Listener.
func (l *lane) Close() error {
	l.end()
	return nil
}

// Addr implements net.Listener.
func (l *lane) Addr() net.Addr { return l.node }

// stream is the lane of raft, with the way to the other nodes.
type stream struct {
	*lane
	settings *tls.Config
	nodes    map[string]string
	self     func() member
}

// newStream returns the raft.StreamLayer of a node.
func newStream(own Own, opened *port, nodes map[string]string) *stream {
	settings := own.Identity.ClientTLS(own.Identity.Name().Component)
	settings.NextProtos = []string{raftProtocol}
	return &stream{lane: opened.raft, settings: settings, nodes: nodes, self: opened.self}
}

// Dial implements raft.StreamLayer. The address is the name of a node; where it is now is in the
// settings of this node.
func (s *stream) Dial(node raft.ServerAddress, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	settings := s.settings.Clone()
	settings.ServerName = member{string(node), s.self().cluster}.String()
	return (&tls.Dialer{Config: settings}).DialContext(ctx, "tcp", s.nodes[string(node)])
}
