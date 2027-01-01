// Streams and consumers of an installation.

package transport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const (
	// AcknowledgeWithin is the time after which an event that is not confirmed comes again.
	AcknowledgeWithin = 30 * time.Second
	// maxEvent is the largest event. Events carry identifiers and references, never content.
	maxEvent = 256 << 10
	// unlimited is how the server names a limit that is not set.
	unlimited = -1
	// waiting is how many requests for the next event may wait at one consumer: the server's own default,
	// named here so that a comparison with the server finds no difference.
	waiting = 512
)

// Limits are the operator's settings for every stream.
type Limits struct {
	// Retention is how long events stay; the default of ADR-0036 is seven days.
	Retention time.Duration
	// Bytes bounds one stream on disk; the oldest events go first.
	Bytes int64
	// Repeats is the time within which a repeated event is recognised by its identifier.
	Repeats time.Duration
	// Replicas is 1 for one server and 3 for a cluster.
	Replicas int
}

// Defaults returns the limits for one server.
func Defaults() Limits {
	return Limits{Retention: 7 * 24 * time.Hour, Bytes: 1 << 30, Repeats: time.Hour, Replicas: 1}
}

// preparation is one call of Prepare.
type preparation struct {
	server jetstream.JetStream
	limits Limits
	// seen are the components whose streams are done.
	seen  map[string]bool
	items []Item
}

// Prepare makes the streams of the units that publish and the consumers of those that follow, where they
// are missing. What is there already stays as it is: Prepare compares it and says what differs, because
// other limits can delete events. It also names what no unit needs; that is different, too. The administrator
// calls it at every installation and update. After an error the items say how far it came.
func Prepare(ctx context.Context, server jetstream.JetStream, units []Unit, limits Limits) ([]Item, error) {
	work := &preparation{server: server, limits: limits, seen: map[string]bool{}}
	err := work.all(ctx, units)
	if err != nil {
		// The server does not answer a request without a right; it only reports it to the connection.
		err = errors.Join(err, server.Conn().LastError())
	}
	return work.items, err
}

// all prepares what the units need.
func (p *preparation) all(ctx context.Context, units []Unit) error {
	for _, each := range units {
		if each.Publishes == nil {
			continue
		}
		if err := p.stream(ctx, each.Publishes.Component()); err != nil {
			return err
		}
	}
	for _, each := range units {
		for _, one := range each.Follows {
			if err := one.Check(each.Workload); err != nil {
				return err
			}
			if err := p.stream(ctx, one.Provider.Component()); err != nil {
				return err
			}
			if err := p.consumer(ctx, each.Workload, one); err != nil {
				return err
			}
		}
	}
	return p.unneeded(ctx)
}

// stream prepares the one stream of a component.
func (p *preparation) stream(ctx context.Context, component string) error {
	if p.seen[component] {
		return nil
	}
	p.seen[component] = true
	name, wanted := streamName(component), streamOf(component, p.limits)
	found, err := p.server.Stream(ctx, component)
	switch {
	case err == nil:
		p.compared(name, streamDifferences(found.CachedInfo().Config, wanted))
		return nil
	case errors.Is(err, jetstream.ErrStreamNotFound):
		_, err = p.server.CreateStream(ctx, wanted)
	}
	return p.made(name, err)
}

// consumer prepares the consumer that keeps a unit's place.
func (p *preparation) consumer(ctx context.Context, workload string, one Follow) error {
	component, wanted := one.Provider.Component(), consumerOf(workload, one.Subject)
	name := consumerName(wanted.Durable, component)
	found, err := p.server.Consumer(ctx, component, wanted.Durable)
	switch {
	case err == nil:
		p.compared(name, consumerDifferences(found.CachedInfo().Config, wanted))
		return nil
	case errors.Is(err, jetstream.ErrConsumerNotFound):
		_, err = p.server.CreateConsumer(ctx, component, wanted)
	}
	return p.made(name, err)
}

// made records what is new, or returns why it could not be made.
func (p *preparation) made(name string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	p.items = append(p.items, Item{Name: name, State: Made})
	return nil
}

// compared records what was there already.
func (p *preparation) compared(name string, differences []string) {
	state := Right
	if len(differences) > 0 {
		state = Different
	}
	p.items = append(p.items, Item{Name: name, State: state, Differences: differences})
}

// streamOf returns the settings of the stream of a component.
func streamOf(component string, limits Limits) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:              component,
		Subjects:          []string{"mycelvion." + component + ".>"},
		Storage:           jetstream.FileStorage,
		Retention:         jetstream.LimitsPolicy,
		Discard:           jetstream.DiscardOld,
		MaxAge:            limits.Retention,
		MaxBytes:          limits.Bytes,
		MaxMsgSize:        maxEvent,
		MaxMsgs:           unlimited,
		MaxMsgsPerSubject: unlimited,
		MaxConsumers:      unlimited,
		Duplicates:        limits.Repeats,
		Replicas:          limits.Replicas,
		DenyDelete:        true,
	}
}

// consumerOf returns the settings of a unit's consumer. It hands out one event at a time, so that the unit
// handles them in order.
func consumerOf(workload, subject string) jetstream.ConsumerConfig {
	name := Durable(workload, subject)
	return jetstream.ConsumerConfig{
		Name:          name, // the server returns both names, so a comparison needs both
		Durable:       name,
		FilterSubject: subject,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       AcknowledgeWithin,
		MaxAckPending: 1,
		MaxDeliver:    unlimited,
		MaxWaiting:    waiting,
	}
}
