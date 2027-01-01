package transport

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"testing"

	"github.com/nats-io/nats.go"
)

// mute returns the address of a server that lets one client in and then reads, but never answers again.
func mute(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- letIn(listener) }()
	t.Cleanup(func() {
		if err := errors.Join(listener.Close(), <-ended); err != nil {
			t.Error(err)
		}
	})
	return listener.Addr().String()
}

// letIn answers the first question of one client, which ends its connection when it has enough.
func letIn(listener net.Listener) error {
	connection, err := listener.Accept()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(connection, "INFO {\"max_payload\": 1024}\r\n"); err != nil {
		return errors.Join(err, connection.Close())
	}
	answered := false
	for lines := bufio.NewScanner(connection); lines.Scan(); {
		if answered || lines.Text() != "PING" {
			continue
		}
		answered = true
		if _, err := io.WriteString(connection, "PONG\r\n"); err != nil {
			return errors.Join(err, connection.Close())
		}
	}
	return connection.Close()
}

// Nobody may read a right from a server that has not answered. The context has no end of its own.
func TestRightsThatNobodyCouldCheckAreUnknown(t *testing.T) {
	connection, err := nats.Connect("nats://"+mute(t), nats.NoReconnect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(connection.Close)
	server := Server{Installation: "test", Administrator: "k18-setup"}
	unknown := func(expected error) {
		t.Helper()
		item, err := CheckRights(context.WithoutCancel(t.Context()), connection, server, nil)
		if !errors.Is(err, expected) {
			t.Errorf("the error is %v, not %v", err, expected)
		}
		if item.Name != Rights || item.State != Unknown {
			t.Errorf("with the error %v the item says %s", err, item)
		}
	}
	unknown(context.DeadlineExceeded)
	connection.Close()
	unknown(nats.ErrConnectionClosed)
}
