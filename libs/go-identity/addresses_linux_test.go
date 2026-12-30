// Tests of hosts with several addresses.

package identity_test

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// places are the addresses of every host, in this order, as long as a test sets them.
var places atomic.Pointer[[]net.IP]

// TestMain gives the tests a name server of their own. It is there before the first connection and stays
// until the end, because an attempt to connect can go on when its test is over.
func TestMain(m *testing.M) {
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go serveNames(server)
	ask := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", server.LocalAddr().String())
	}
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: ask}
	os.Exit(m.Run())
}

// serveNames answers all questions for the address of a host.
func serveNames(server net.PacketConn) {
	question := make([]byte, 1500)
	for {
		size, from, err := server.ReadFrom(question)
		if err != nil {
			panic(err)
		}
		_, _ = server.WriteTo(answer(question[:size]), from)
	}
}

// answer returns the message of a name server with the addresses, or with none if the question is not
// for IPv4 addresses (RFC 1035, 4).
func answer(question []byte) []byte {
	const header = 12
	name := question[header : header+bytes.IndexByte(question[header:], 0)+1]
	asked := question[header : header+len(name)+4] // with the type and the class
	message := append([]byte{question[0], question[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, asked...)
	known := places.Load()
	if known == nil || asked[len(name)+1] != 1 {
		return message
	}
	for _, place := range *known {
		message[7]++
		message = append(message, 0xC0, header, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		message = append(message, place.To4()...)
	}
	return message
}

// listenAt opens an address. As long as nobody accepts its connections, they look as if the process
// behind them hung.
func listenAt(t *testing.T, address string) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// swallow leaves every attempt to connect to an address without an answer, as if its machine were gone.
// Linux does so when a listener has no place for one more connection.
func swallow(t *testing.T, address string) {
	t.Helper()
	listener := listenAt(t, address)
	raw, err := listener.(*net.TCPListener).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var refused error
	err = raw.Control(func(handle uintptr) { refused = syscall.Listen(int(handle), 0) })
	if err != nil || refused != nil {
		t.Fatal(err, refused)
	}
	for {
		one, err := net.DialTimeout("tcp", address, 200*time.Millisecond)
		if err != nil {
			return
		}
		t.Cleanup(func() { _ = one.Close() })
	}
}

// insist calls until there is an answer, and returns how long that took.
func insist(t *testing.T, client *http.Client, address string) time.Duration {
	t.Helper()
	for started := time.Now(); ; {
		response, err := client.Get(address)
		waited := time.Since(started)
		if err == nil {
			_ = response.Body.Close()
			return waited
		}
		if waited > 10*time.Second {
			t.Fatalf("no answer in %s: %v", waited, err)
		}
	}
}

// Of four addresses the last one is right: the machine of the first is gone, the process of the second
// hangs, and at the third another component answers. The caller has two seconds for every call, as a
// follower of the halt state; an attempt goes on when its call has ended. All names lead to these
// addresses, so no other test runs at the same time.
func TestAddressesOfAHost(t *testing.T) {
	authority := newAuthority(t, "test")
	listener := listen(t)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	swallow(t, "127.0.0.2:"+port)
	listenAt(t, "127.0.0.3:"+port)
	serveOn(t, listenAt(t, "127.0.0.4:"+port), newIdentity(t, authority, "k13").ServerTLS(true))
	serveOn(t, listener, newIdentity(t, authority, "k14").ServerTLS(true))
	places.Store(&[]net.IP{
		net.IPv4(127, 0, 0, 2), net.IPv4(127, 0, 0, 3), net.IPv4(127, 0, 0, 4), net.IPv4(127, 0, 0, 1),
	})
	t.Cleanup(func() { places.Store(nil) })
	client := &http.Client{Transport: newIdentity(t, authority, "k09").Transport("k14"), Timeout: 2 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	if waited := insist(t, client, "https://k14.test:"+port); waited < 4*time.Second {
		t.Errorf("an answer after %s, though two addresses give none", waited)
	}
}
