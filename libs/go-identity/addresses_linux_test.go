// Tests of hosts with several addresses.

package identity_test

import (
	"bytes"
	"context"
	"net"
	"syscall"
	"testing"
	"time"
)

// swallow leaves every attempt to connect to an address without an answer, as if its machine were gone.
// Linux does so when a listener has no place for one more connection.
func swallow(t *testing.T, address string) {
	t.Helper()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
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

// resolve gives every host these addresses, in this order.
func resolve(t *testing.T, places ...net.IP) {
	t.Helper()
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		question := make([]byte, 1500)
		for {
			size, from, err := server.ReadFrom(question)
			if err != nil {
				return // the test is over
			}
			_, _ = server.WriteTo(answer(question[:size], places), from)
		}
	}()
	usual := net.DefaultResolver
	t.Cleanup(func() {
		net.DefaultResolver = usual
		_ = server.Close()
	})
	ask := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", server.LocalAddr().String())
	}
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: ask}
}

// answer returns the message of a name server with the addresses, or with none if the question is not
// for IPv4 addresses (RFC 1035, 4).
func answer(question []byte, places []net.IP) []byte {
	const header = 12
	name := question[header : header+bytes.IndexByte(question[header:], 0)+1]
	asked := question[header : header+len(name)+4] // with the type and the class
	message := append([]byte{question[0], question[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, asked...)
	for _, place := range places {
		if asked[len(name)+1] == 1 {
			message[7]++
			message = append(message, 0xC0, header, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
			message = append(message, place.To4()...)
		}
	}
	return message
}

// An address whose machine is gone without a word does not hide the others. While this test runs, all
// names lead to its addresses, so no other test runs at the same time.
func TestSilentAddress(t *testing.T) {
	authority := newAuthority(t, "test")
	listener := listen(t)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	swallow(t, "127.0.0.2:"+port)
	serveOn(t, listener, newIdentity(t, authority, "k14").ServerTLS(true))
	resolve(t, net.IPv4(127, 0, 0, 2), net.IPv4(127, 0, 0, 1))
	started := time.Now()
	_, _, err = get("https://k14.test:"+port, newIdentity(t, authority, "k09").Transport("k14"))
	if waited := time.Since(started); err != nil || waited < time.Second {
		t.Fatalf("after %s, though the first address does not answer: %v", waited, err)
	}
}
