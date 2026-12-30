// Package eventstest gives tests a real event transport: a NATS server in a container with the
// rights, streams and consumers that the contracts give the units of the test. Docker must be on the
// machine; without it the tests fail.
package eventstest

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	image = "nats:2.15.4-alpine3.25@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523"
	// server is the name in the server's certificate, administrator the workload that creates
	// streams and consumers.
	server, administrator = "k18-nats", "k18-setup"
	startWait             = 20 * time.Second
	// room is the size of a stream; the default would reserve too much for a test.
	room = 16 << 20
)

// Transport is a server that carries the events of the given units.
type Transport struct {
	*containertest.Container

	installation *servicetest.Installation
}

// Start runs a server for the units of a test until the test ends.
func Start(t *testing.T, installation *servicetest.Installation, units ...transport.Unit) *Transport {
	t.Helper()
	configuration, err := transport.Configuration(transport.Server{
		Installation: "test", Administrator: administrator,
		Certificate: "/input/server.crt", Key: "/input/server.key", Anchor: "/input/anchor.crt", Store: "/data",
	}, units)
	if err != nil {
		t.Fatal(err)
	}
	files := installation.Files(server)
	container, err := containertest.Run(containertest.Program{
		Image: image, Port: 4222,
		Files: map[string][]byte{
			"server.crt": files.Certificate, "server.key": files.Key, "anchor.crt": files.Anchor,
			"nats.json": configuration,
		},
		Options:   []string{"--volume", "/data"},
		Arguments: []string{"--config", "/input/nats.json"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := container.Remove(); err != nil {
			t.Error(err)
		}
	})
	started := &Transport{Container: container, installation: installation}
	limits := transport.Defaults()
	limits.Bytes = room
	stream := started.Connect(t, administrator)
	if err := transport.Prepare(t.Context(), stream, units, limits); err != nil {
		t.Fatal(err)
	}
	return started
}

// Settings returns the settings with which a unit reaches the transport.
func (s *Transport) Settings() map[string]string {
	return map[string]string{"EVENTS_ADDRESS": s.Address, "EVENTS_SERVER": server}
}

// Connect opens a connection of a workload without the frame of a unit, as soon as the server takes
// it. With it a test does what a unit never would.
func (s *Transport) Connect(t *testing.T, workload string) jetstream.JetStream {
	t.Helper()
	var last error
	for end := time.Now().Add(startWait); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		connection, err := s.dial(t, workload)
		if last = err; err != nil {
			continue
		}
		t.Cleanup(connection.Close)
		stream, err := jetstream.New(connection)
		if err != nil {
			t.Fatal(err)
		}
		return stream
	}
	t.Fatalf("the event transport does not answer: %v\n%s", last, s.Log())
	return nil
}

// Refuses reports whether the server refuses the connection of a workload.
func (s *Transport) Refuses(t *testing.T, workload string) bool {
	t.Helper()
	connection, err := s.dial(t, workload)
	if err != nil {
		return true
	}
	connection.Close()
	return false
}

// Stored returns the number of events in the stream of a component.
func (s *Transport) Stored(t *testing.T, component string) uint64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), startWait)
	defer cancel()
	stream, err := s.Connect(t, administrator).Stream(ctx, component)
	if err != nil {
		t.Fatal(err)
	}
	return stream.CachedInfo().State.Msgs
}

// dial opens one connection.
func (s *Transport) dial(t *testing.T, workload string) (*nats.Conn, error) {
	t.Helper()
	return transport.Dial(s.Address, workload, s.installation.Identity(workload).ClientTLS(server))
}
