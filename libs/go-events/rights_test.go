// Tests of what the transport lets a workload do.

package events_test

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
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

// refused fails the test for every attempt that succeeds.
func refused(t *testing.T, attempts map[string]func(ctx context.Context) error) {
	t.Helper()
	for name, attempt := range attempts {
		ctx, cancel := context.WithTimeout(t.Context(), refusal)
		if err := attempt(ctx); err == nil {
			t.Errorf("a unit can %s", name)
		}
		cancel()
	}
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
	refused(t, map[string]func(ctx context.Context) error{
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
	})
	if stored := server.Stored(t, "k13") + server.Stored(t, "k14"); stored != 0 {
		t.Errorf("%d events are stored", stored)
	}
}

// The server sends an answer with its own rights. An order to the server must not be a subject for answers.
func TestAnAnswerIsNoOrderToTheServer(t *testing.T) {
	server := eventstest.Start(t, servicetest.New(t), acceptor, halt)
	publisher := server.Connect(t, "k13-acceptor").Conn()
	for _, order := range []string{"$JS.API.STREAM.DELETE.k13", "$JS.API.STREAM.PURGE.k13"} {
		if err := publisher.PublishRequest(state, order, []byte("{}")); err != nil {
			t.Fatal(err)
		}
		if err := publisher.Flush(); err != nil {
			t.Fatal(err)
		}
		if err := publisher.LastError(); !errors.Is(err, nats.ErrPermissionViolation) {
			t.Errorf("for an answer to %s the server says %v", order, err)
		}
	}
	if stored := server.Stored(t, "k13"); stored != 0 {
		t.Errorf("%d events are stored", stored)
	}
}

// The server takes an empty list of subjects for no limit, so a unit without any right to publish is
// the one that could do everything.
func TestAUnitThatOnlyWatchesCanDoNothingElse(t *testing.T) {
	installation := servicetest.New(t)
	server := eventstest.Start(t, installation, acceptor, transport.Unit{Workload: "k14-halt", Watches: halt.Watches})
	publisher, watcher := server.Connect(t, "k13-acceptor"), server.Connect(t, "k14-halt")
	if _, err := publisher.Publish(t.Context(), state, []byte("before")); err != nil {
		t.Fatal(err)
	}
	watched, err := watcher.Conn().SubscribeSync(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := watcher.Conn().Flush(); err != nil {
		t.Fatal(err)
	}
	refused(t, map[string]func(ctx context.Context) error{
		"publish the events it watches": func(ctx context.Context) error {
			_, err := watcher.Publish(ctx, state, []byte("forged"))
			return err
		},
		"ask for a stream": func(ctx context.Context) error {
			_, err := watcher.Stream(ctx, "k13")
			return err
		},
		"read a stored event": func(ctx context.Context) error {
			_, err := watcher.Conn().RequestWithContext(ctx, "$JS.API.STREAM.MSG.GET.k13", []byte(`{"seq":1}`))
			return err
		},
		"create a stream": func(ctx context.Context) error {
			_, err := watcher.CreateStream(ctx, jetstream.StreamConfig{Name: "own", Subjects: []string{"own"}})
			return err
		},
		"delete a stream": func(ctx context.Context) error { return watcher.DeleteStream(ctx, "k13") },
	})
	if stored := server.Stored(t, "k13"); stored != 1 {
		t.Errorf("%d events are stored", stored)
	}
	if _, err := publisher.Publish(t.Context(), state, []byte("after")); err != nil {
		t.Fatal(err)
	}
	if message, err := watched.NextMsg(patience); err != nil || string(message.Data) != "after" {
		t.Errorf("the unit does not receive what it watches: %v, error %v", message, err)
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
