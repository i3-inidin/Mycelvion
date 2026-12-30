// Tests of what the transport lets a workload do.

package events_test

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// refusal is how long a test waits for an answer that must not come: NATS does not answer a request
// without a right, it only reports it.
const refusal = time.Second

func marshal(t *testing.T, event events.Event) string {
	t.Helper()
	text, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTheConnectionIsPostQuantum(t *testing.T) {
	installation := servicetest.New(t)
	stream := eventstest.Start(t, installation, acceptor, halt).Connect(t, "k13-acceptor")
	channel, err := stream.Conn().TLSConnectionState()
	if err != nil {
		t.Fatal(err)
	}
	if channel.Version != tls.VersionTLS13 || channel.CurveID != tls.X25519MLKEM768 {
		t.Errorf("version %x, group %s", channel.Version, channel.CurveID)
	}
}

func TestAWorkloadHasOnlyTheRightsOfItsContracts(t *testing.T) {
	installation := servicetest.New(t)
	server := eventstest.Start(t, installation, acceptor, halt)
	if !server.Refuses(t, "k09") {
		t.Error("a workload without a place on the transport can connect")
	}
	publisher, follower := server.Connect(t, "k13-acceptor"), server.Connect(t, "k14-halt")
	for name, attempt := range map[string]func(ctx context.Context) error{
		"publish the events of another component": func(ctx context.Context) error {
			_, err := publisher.Publish(ctx, "mycelvion.k14.halts", []byte("{}"))
			return err
		},
		"publish the events it follows": func(ctx context.Context) error {
			_, err := follower.Publish(ctx, checkpoints, []byte("{}"))
			return err
		},
		"create a consumer": func(ctx context.Context) error {
			_, err := publisher.CreateConsumer(ctx, "k14", jetstream.ConsumerConfig{Durable: "k13-acceptor_halts"})
			return err
		},
		"create a stream": func(ctx context.Context) error {
			_, err := publisher.CreateStream(ctx, jetstream.StreamConfig{Name: "own", Subjects: []string{"own"}})
			return err
		},
		"use the place of another unit": func(ctx context.Context) error {
			_, err := publisher.Consumer(ctx, "k13", transport.Durable("k14-halt", checkpoints))
			return err
		},
		"delete a stream": func(ctx context.Context) error { return follower.DeleteStream(ctx, "k13") },
	} {
		ctx, cancel := context.WithTimeout(t.Context(), refusal)
		if err := attempt(ctx); err == nil {
			t.Errorf("a unit can %s", name)
		}
		cancel()
	}
	if stored := server.Stored(t, "k13") + server.Stored(t, "k14"); stored != 0 {
		t.Errorf("%d events are stored", stored)
	}
}

func TestAConfigurationFollowsTheContracts(t *testing.T) {
	server := transport.Server{Installation: "test", Administrator: "k18-setup"}
	for name, unit := range map[string]transport.Unit{
		"publishes for another component": {Workload: "k14-halt", Publishes: chain},
		"follows without being a consumer": {
			Workload: "k09-ingest", Follows: []transport.Follow{{Provider: chain, Subject: checkpoints}},
		},
		"watches a subject that does not exist": {
			Workload: "k14-halt", Watches: []transport.Follow{{Provider: chain, Subject: "mycelvion.k13.>"}},
		},
		"has no valid name": {Workload: "halt", Publishes: nil},
	} {
		if _, err := transport.Configuration(server, []transport.Unit{unit}); err == nil {
			t.Errorf("a unit that %s gets rights", name)
		}
	}
}
