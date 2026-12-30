// Tests of connections whose other end is gone.

package identity_test

import (
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fading accepts connections that can go silent: nothing that arrives is read any more and nothing is
// sent, but they stay open. So a connection looks whose other end has lost its power.
type fading struct {
	net.Listener

	mu       sync.Mutex
	accepted []*silent
}

// silent is a connection of fading.
type silent struct {
	net.Conn
	gone atomic.Bool
}

// Accept implements net.Listener.
func (f *fading) Accept() (net.Conn, error) {
	raw, err := f.Listener.Accept()
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	accepted := &silent{Conn: raw}
	f.accepted = append(f.accepted, accepted)
	return accepted, nil
}

// fade makes all connections silent that are open now, and returns their number.
func (f *fading) fade() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, each := range f.accepted {
		each.gone.Store(true)
	}
	return len(f.accepted)
}

// Read implements net.Conn.
func (s *silent) Read(into []byte) (int, error) {
	for {
		count, err := s.Conn.Read(into)
		if err != nil || !s.gone.Load() {
			return count, err
		}
	}
}

// Write implements net.Conn. The server does not learn that nobody gets this.
func (s *silent) Write(from []byte) (int, error) {
	if s.gone.Load() {
		return len(from), nil
	}
	return s.Conn.Write(from)
}

// Calls do not wait for an instance that is gone without a word; they soon take a new connection.
func TestSilentConnection(t *testing.T) {
	t.Parallel()
	authority := newAuthority(t, "test")
	listener := &fading{Listener: listen(t)}
	address := serveOn(t, listener, newIdentity(t, authority, "k14").ServerTLS(true))
	transport := newIdentity(t, authority, "k09").Transport("k14")
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	call := func() error {
		response, err := client.Get(address)
		if err == nil {
			err = response.Body.Close()
		}
		return err
	}
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if number := listener.fade(); number != 1 {
		t.Fatalf("%d connections instead of one", number)
	}
	gone := time.Now()
	if err := call(); err == nil {
		t.Fatal("a silent connection answers")
	}
	for call() != nil {
		if waited := time.Since(gone); waited > 15*time.Second {
			t.Fatalf("calls still wait for a silent connection after %s", waited)
		}
	}
}
