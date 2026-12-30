// The gates of the network: each passes connections on, refuses them or loses what comes over them.

package replicatest

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
)

// maxPiece is how much a gate passes on at once.
const maxPiece = 32 << 10

// gate passes connections on to one address.
type gate struct {
	mu     sync.Mutex
	target string
	// closed gates refuse connections. When one of the ends is gone, connections are taken, but nothing
	// comes over them.
	closed, gone bool
	open         map[*link]struct{}
}

// link is a connection that a gate passes on. It has no other end when that was gone at its start.
type link struct {
	incoming, outgoing net.Conn
	silent             atomic.Bool
}

// newGate returns a gate that leads nowhere yet. No connection survives the test.
func newGate(t *testing.T) *gate {
	opened := &gate{open: map[*link]struct{}{}}
	t.Cleanup(func() { opened.cut(true) })
	return opened
}

// place sets where the gate leads.
func (g *gate) place(address string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.target, g.gone = address, false
}

// cut closes or opens the gate. With a closed one no connection survives.
func (g *gate) cut(away bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = away
	for each := range g.open {
		each.close()
	}
	clear(g.open)
}

// vanish makes the open connections and all new ones silent or, with false, only lets new ones through.
func (g *gate) vanish(gone bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gone = gone; !gone {
		return
	}
	for each := range g.open {
		each.silent.Store(true)
	}
}

// connect passes a connection on until it ends. It returns false at once if nobody takes it.
func (g *gate) connect(incoming net.Conn) bool {
	passed, taken := g.dial(incoming)
	if !taken {
		return false
	}
	if passed.outgoing != nil {
		go passed.pass(passed.incoming, passed.outgoing)
	}
	passed.pass(passed.outgoing, passed.incoming)
	return true
}

// dial opens the other half of a connection.
func (g *gate) dial(incoming net.Conn) (*link, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	passed := &link{incoming: incoming}
	switch {
	case g.closed || g.target == "":
		return nil, false
	case g.gone:
		passed.silent.Store(true)
	default:
		outgoing, err := net.Dial("tcp", g.target)
		if err != nil {
			return nil, false
		}
		passed.outgoing = outgoing
	}
	g.open[passed] = struct{}{}
	return passed, true
}

// pass copies one direction until it ends, and then ends the other one too. Over a silent connection
// nothing comes, not even its end.
func (l *link) pass(to, from net.Conn) {
	piece := make([]byte, maxPiece)
	for {
		count, err := from.Read(piece)
		if err == nil && !l.silent.Load() {
			_, err = to.Write(piece[:count])
		}
		if err != nil {
			break
		}
	}
	_ = from.Close()
	if !l.silent.Load() {
		_ = to.Close()
	}
}

// close ends the connection on both sides.
func (l *link) close() {
	_ = l.incoming.Close()
	if l.outgoing != nil {
		_ = l.outgoing.Close()
	}
}
