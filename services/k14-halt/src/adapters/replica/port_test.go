package replica

import (
	"crypto/tls"
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

// Only nodes of the same cluster get to raft.
func TestPort(t *testing.T) {
	c := formed(t, "1")
	self := c.nodes["1"].self()
	cases := map[string]struct {
		component, protocol string
		target              member
		kept                bool
	}{
		"node of the cluster":        {"k14", raftProtocol, self, true},
		"question of a node":         {"k14", askProtocol, member{}, true},
		"other component":            {"k13", raftProtocol, self, false},
		"question of a component":    {"k13", askProtocol, member{}, false},
		"for another node":           {"k14", raftProtocol, member{"2", self.cluster}, false},
		"node of an earlier cluster": {"k14", raftProtocol, member{"1", "first-start-of-1-20200101t000000z"}, false},
		"node without a cluster":     {"k14", raftProtocol, member{"1", ""}, false},
		"no protocol":                {"k14", "", self, false},
	}
	for name, example := range cases {
		t.Run(name, func(t *testing.T) {
			settings := c.installation.Identity(example.component).ClientTLS("k14")
			settings.ServerName = example.target.String()
			if example.protocol != "" {
				settings.NextProtos = []string{example.protocol}
			}
			raw, err := net.Dial("tcp", c.nodes["1"].Address())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = raw.Close() }()
			if kept := isKept(t, tls.Client(raw, settings)); kept != example.kept {
				t.Errorf("connection kept: %v", kept)
			}
		})
	}
}

// isKept reports whether the other side keeps a connection open.
func isKept(t *testing.T, connection *tls.Conn) bool {
	t.Helper()
	if err := connection.Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	_, err := connection.Read(make([]byte, 1))
	return errors.Is(err, os.ErrDeadlineExceeded)
}
