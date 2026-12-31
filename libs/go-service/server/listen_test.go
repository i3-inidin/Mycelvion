// Tests of the orderly end of a server, and of what the listener without TLS takes.

package server_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// opening is what an HTTP/2 client sends first: the preface and an empty SETTINGS frame.
const opening = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n" + "\x00\x00\x00\x04\x00\x00\x00\x00\x00"

func TestAConnectionSetUpDuringTheEndDoesNotHoldTheServer(t *testing.T) {
	installation := servicetest.New(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() {
		ended <- server.Listen(ctx, listener, installation.Identity("k13").ServerTLS(true),
			http.NotFoundHandler(), slog.New(slog.DiscardHandler))
	}()
	plain, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = plain.Close() }()
	time.Sleep(100 * time.Millisecond) // the server has accepted the connection
	stop()
	time.Sleep(100 * time.Millisecond) // the end has begun, the TLS handshake has not
	settings := installation.Identity("k09").ClientTLS("k13")
	settings.NextProtos = []string{"h2"}
	secured := tls.Client(plain, settings)
	if _, err := io.WriteString(secured, opening); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the server waits for a connection without a request")
	}
}

func TestTheListenerWithoutTLSTakesOnlyRequests(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	taken := make(chan string, 2)
	go func() {
		ended <- server.ListenPlain(ctx, listener, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			taken <- r.Method
		}), slog.New(slog.DiscardHandler))
	}()
	for sent, want := range map[string]int{
		opening: http.StatusHTTPVersionNotSupported,
		"GET / HTTP/1.1\r\nHost: companion\r\nConnection: close\r\n\r\n": http.StatusOK,
	} {
		connection, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(connection, sent); err != nil {
			t.Fatal(err)
		}
		answer, err := http.ReadResponse(bufio.NewReader(connection), nil)
		if err != nil {
			t.Fatal(err)
		}
		if answer.StatusCode != want {
			t.Errorf("the answer to %.3s is %d, want %d", sent, answer.StatusCode, want)
		}
		_, _ = answer.Body.Close(), connection.Close()
	}
	stop()
	if err := <-ended; err != nil {
		t.Error(err)
	}
	close(taken)
	for method := range taken {
		if method != http.MethodGet {
			t.Errorf("the handler got a request with the method %s", method)
		}
	}
}
