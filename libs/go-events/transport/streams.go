// Streams and consumers of an installation.

package transport

import (
	"context"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// AcknowledgeWithin is the time after which an event that is not confirmed comes again.
const AcknowledgeWithin = 30 * time.Second

// maxEvent is the largest event. Events carry identifiers and references, never content.
const maxEvent = 256 << 10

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

// Prepare creates or adapts the streams of the units that publish and the consumers of those that
// follow. The administrator calls it at every installation and update; it never removes anything.
func Prepare(ctx context.Context, server jetstream.JetStream, units []Unit, limits Limits) error {
	done := map[string]bool{}
	for _, each := range units {
		if each.Publishes != nil && !done[each.Publishes.Component()] {
			done[each.Publishes.Component()] = true
			if err := prepareStream(ctx, server, each.Publishes.Component(), limits); err != nil {
				return err
			}
		}
	}
	for _, each := range units {
		for _, one := range each.Follows {
			if err := one.Check(each.Workload); err != nil {
				return err
			}
			if !done[one.Provider.Component()] {
				done[one.Provider.Component()] = true
				if err := prepareStream(ctx, server, one.Provider.Component(), limits); err != nil {
					return err
				}
			}
			if err := prepareConsumer(ctx, server, each.Workload, one); err != nil {
				return err
			}
		}
	}
	return nil
}

// prepareStream creates the one stream of a component.
func prepareStream(ctx context.Context, server jetstream.JetStream, component string, limits Limits) error {
	_, err := server.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       component,
		Subjects:   []string{"mycelvion." + component + ".>"},
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.LimitsPolicy,
		Discard:    jetstream.DiscardOld,
		MaxAge:     limits.Retention,
		MaxBytes:   limits.Bytes,
		MaxMsgSize: maxEvent,
		Duplicates: limits.Repeats,
		Replicas:   limits.Replicas,
		DenyDelete: true,
	})
	if err != nil {
		return fmt.Errorf("stream %s: %w", component, err)
	}
	return nil
}

// prepareConsumer creates the consumer that keeps a unit's place. It hands out one event at a time,
// so that a unit handles them in order.
func prepareConsumer(ctx context.Context, server jetstream.JetStream, workload string, one Follow) error {
	name := Durable(workload, one.Subject)
	_, err := server.CreateOrUpdateConsumer(ctx, one.Provider.Component(), jetstream.ConsumerConfig{
		Durable:       name,
		FilterSubject: one.Subject,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       AcknowledgeWithin,
		MaxAckPending: 1,
		MaxDeliver:    -1,
	})
	if err != nil {
		return fmt.Errorf("consumer %s: %w", name, err)
	}
	return nil
}
