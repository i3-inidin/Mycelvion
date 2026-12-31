// Following the events of other components: every one in order, or only those of this moment.

package events

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// handleTime bounds the handling of one event; it ends before the transport sends the event again.
	handleTime = transport.AcknowledgeWithin - 5*time.Second
	// again is the pause before a failed event comes again, and between attempts to reach the events.
	again = 2 * time.Second
	// remembered is the number of handled events a repeat is recognised for.
	remembered = 1000
)

// Handler handles one event. After an error the same event comes again; later ones wait for it.
type Handler func(ctx context.Context, event Event) error

// Follow handles every event of a subject, in order and at least once, also those from the time in
// which the unit did not run (up to the retention of the transport). An event that does not match
// the contract is refused, and the health report says so until the unit starts again.
func (b *Bus) Follow(provider *contract.Contract, subject string, handle Handler) error {
	if err := b.mayFollow(provider, subject); err != nil {
		return err
	}
	one := &following{bus: b, provider: provider, subject: subject, handle: handle}
	b.base.Go("events of "+subject, one.run)
	return nil
}

// Watch handles the events of a subject from now on. Events from the time in which the unit does not
// run or is not connected are lost, so this is only for signs of life and the like.
func (b *Bus) Watch(provider *contract.Contract, subject string, handle func(event Event)) error {
	if err := b.mayFollow(provider, subject); err != nil {
		return err
	}
	_, err := b.connection.Subscribe(subject, func(message *nats.Msg) {
		event, err := parse(provider, subject, message.Data)
		if err != nil {
			b.refuse(subject, event, err)
			return
		}
		handle(event)
		b.measured.took(subject, event)
	})
	if err != nil {
		return fmt.Errorf("watch %s: %w", subject, err)
	}
	return nil
}

// mayFollow checks a subject against the contract, so that a mistake ends the start and not the
// connection.
func (b *Bus) mayFollow(provider *contract.Contract, subject string) error {
	return transport.Follow{Provider: provider, Subject: subject}.Check(b.base.Name.Component)
}

// refuse reports an event that does not match the contract. The event itself stays in the stream of
// its provider until its retention ends.
func (b *Bus) refuse(subject string, event Event, fault error) {
	b.measured.handled.Add(1, subject, refused)
	b.base.Log.Error("event refused", "subject", subject, "id", string(event.ID), "error", fault)
	b.note("refused on "+subject, fmt.Errorf("event %.40q: %w", string(event.ID), fault))
}

// following is one subject a unit follows.
type following struct {
	bus      *Bus
	provider *contract.Contract
	subject  string
	handle   Handler
	handled  []wire.ID
}

// run receives events until the unit ends.
func (f *following) run(ctx context.Context) error {
	for ctx.Err() == nil {
		err := f.receive(ctx)
		if ctx.Err() == nil {
			f.bus.note(f.subject, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(again):
		}
	}
	return nil
}

// receive handles events until the connection to them fails.
func (f *following) receive(ctx context.Context) error {
	open, cancel := context.WithTimeout(ctx, publishTime)
	defer cancel()
	consumer, err := f.bus.stream.Consumer(open, f.provider.Component(),
		transport.Durable(f.bus.base.Name.Component, f.subject))
	if err != nil {
		return fmt.Errorf("the events cannot be reached: %w", err)
	}
	messages, err := consumer.Messages(jetstream.PullMaxMessages(1))
	if err != nil {
		return fmt.Errorf("the events cannot be received: %w", err)
	}
	defer messages.Stop()
	f.bus.note(f.subject, nil)
	for {
		message, err := messages.Next(jetstream.NextContext(ctx))
		if err != nil {
			return fmt.Errorf("the events cannot be received: %w", err)
		}
		f.bus.note(f.subject, f.one(ctx, message))
	}
}

// one handles one event and tells the transport what became of it.
func (f *following) one(ctx context.Context, message jetstream.Msg) error {
	event, err := parse(f.provider, f.subject, message.Data())
	if err != nil {
		f.bus.refuse(f.subject, event, err)
		return message.TermWithReason("does not match the contract")
	}
	if slices.Contains(f.handled, event.ID) {
		f.bus.measured.handled.Add(1, f.subject, repeated)
	} else {
		limited, cancel := context.WithTimeout(ctx, handleTime)
		defer cancel()
		if err := f.handle(limited, event); err != nil {
			f.bus.measured.handled.Add(1, f.subject, failed)
			f.bus.base.Log.Warn("event not handled", "subject", f.subject, "id", string(event.ID), "error", err)
			return errors.Join(fmt.Errorf("event %s is not handled: %w", event.ID, err), message.NakWithDelay(again))
		}
		f.bus.measured.took(f.subject, event)
		f.handled = append(f.handled, event.ID)
		f.handled = f.handled[max(0, len(f.handled)-remembered):]
	}
	confirm, cancel := context.WithTimeout(ctx, publishTime)
	defer cancel()
	if err := message.DoubleAck(confirm); err != nil {
		return fmt.Errorf("event %s is handled but not confirmed: %w", event.ID, err)
	}
	return nil
}
