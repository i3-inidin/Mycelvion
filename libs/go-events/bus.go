// The connection of a unit to the event transport, and publishing.

package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// publishTime bounds how long publishing waits until the event is stored.
const publishTime = 5 * time.Second

// Bus is a unit's connection to the event transport. A unit does its work without it; the health
// report has a notice as long as the connection is missing or a followed event cannot be handled.
type Bus struct {
	own        *contract.Contract
	base       *unit.Base
	connection *nats.Conn
	stream     jetstream.JetStream
	measured   measured
	// closed ends when the connection has made its last report.
	closed chan struct{}

	mu     sync.Mutex
	faults map[string]error
}

// Connect prepares the connection from the settings of the unit and does not wait for it. The
// contract is the one whose events the unit publishes; nil for a unit that only follows others.
func Connect(base *unit.Base, own *contract.Contract) (*Bus, error) {
	address := base.Settings.Endpoint("EVENTS_ADDRESS")
	server := base.Settings.Optional("EVENTS_SERVER", "k18-nats")
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	bus := &Bus{
		own: own, base: base, measured: measure(base.Telemetry),
		closed: make(chan struct{}), faults: map[string]error{},
	}
	connection, err := transport.Dial(address, base.Name.Component, base.Identity.ClientTLS(server),
		nats.RetryOnFailedConnect(true), nats.MaxReconnects(-1), nats.IgnoreAuthErrorAbort(),
		nats.ConnectHandler(bus.connected), nats.ReconnectHandler(bus.connected),
		nats.DisconnectErrHandler(bus.disconnected), nats.ErrorHandler(bus.reported),
		nats.ClosedHandler(func(*nats.Conn) { close(bus.closed) }))
	if err != nil {
		return nil, fmt.Errorf("event transport: %w", err)
	}
	bus.connection = connection
	if bus.stream, err = jetstream.New(connection); err != nil {
		return nil, fmt.Errorf("event transport: %w", err)
	}
	base.Health.AddNotice("events", bus.Fault)
	base.Go("events", bus.run)
	return bus, nil
}

// run keeps the connection until the unit ends. The connection restores itself for ever, so a closed
// one is a defect that ends the unit.
func (b *Bus) run(ctx context.Context) error {
	select {
	case <-ctx.Done():
		b.connection.Close()
		<-b.closed
		return nil
	case <-b.closed:
		return fmt.Errorf("the event transport is closed: %w", reason(b.connection.LastError()))
	}
}

// New returns an event of this unit's contract.
func (b *Bus) New(id wire.ID, kind string, data any) (Event, error) {
	return New(b.own, b.base.Name.URI().String(), id, kind, data)
}

// Publish returns when the transport has stored the event. It is not repeated here: an event that
// must not get lost belongs in the unit's outbox, which publishes it again.
func (b *Bus) Publish(ctx context.Context, event Event) error {
	subject, text, err := event.form(b.own)
	if err != nil {
		return b.base.Catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	ctx, cancel := context.WithTimeout(ctx, publishTime)
	defer cancel()
	message := &nats.Msg{Subject: subject, Data: text, Header: nats.Header{"Content-Type": {MediaType}}}
	_, err = b.stream.PublishMsg(ctx, message, jetstream.WithMsgID(string(event.ID)),
		jetstream.WithExpectStream(b.own.Component()), jetstream.WithRetryAttempts(0))
	b.measured.published.Add(1, subject, outcome(err))
	if err != nil {
		return b.base.Catalogue.New("unavailable.provider", problem.WithCause(fmt.Errorf("event transport: %w", err)))
	}
	return nil
}

// Fault says what is wrong with the transport or with the events the unit follows; nil if nothing is.
func (b *Bus) Fault() error {
	if status := b.connection.Status(); status != nats.CONNECTED {
		return fmt.Errorf("the event transport is not connected (%s): %w", status, reason(b.connection.LastError()))
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var faults []error
	for _, subject := range slices.Sorted(maps.Keys(b.faults)) {
		faults = append(faults, fmt.Errorf("%s: %w", subject, b.faults[subject]))
	}
	return errors.Join(faults...)
}

// note keeps why the events of a subject do not move on, or that they do.
func (b *Bus) note(subject string, fault error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if fault == nil {
		delete(b.faults, subject)
		return
	}
	b.faults[subject] = fault
}

// connected, disconnected and reported tell the log what the connection does by itself.
func (b *Bus) connected(*nats.Conn) {
	b.base.Log.Info("event transport connected")
}

func (b *Bus) disconnected(connection *nats.Conn, err error) {
	if !connection.IsClosed() {
		b.base.Log.Warn("event transport disconnected", "error", reason(err))
	}
}

func (b *Bus) reported(_ *nats.Conn, subscription *nats.Subscription, err error) {
	attributes := []any{slog.Any("error", err)}
	if subscription != nil {
		attributes = append(attributes, slog.String("subject", subscription.Subject))
	}
	b.base.Log.Warn("event transport reports", attributes...)
}

// reason gives a missing error a text.
func reason(err error) error {
	if err == nil {
		return errors.New("no error is known")
	}
	return err
}
