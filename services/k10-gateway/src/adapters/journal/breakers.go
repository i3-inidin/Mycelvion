// The circuit breakers of this instance, as the other components hear of them (K10 LLD 3.3).

package journal

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
)

// pause is how long K10 waits before it tells again what the event transport did not take.
const pause = 5 * time.Second

// Breakers tells the others about circuit breakers. Only the last state of each one counts, so nothing
// has to wait in a queue: what was in between is over.
type Breakers struct {
	bus *events.Bus
	log *slog.Logger
	// news says that there is something to tell.
	news chan struct{}

	mu sync.Mutex
	// untold has the last state of every provider that the others do not know yet.
	untold map[string]health.State
}

// NewBreakers returns what tells about circuit breakers over the event transport.
func NewBreakers(bus *events.Bus, log *slog.Logger) *Breakers {
	return &Breakers{bus: bus, log: log, news: make(chan struct{}, 1), untold: map[string]health.State{}}
}

// Changed notes a new state. It never waits.
func (b *Breakers) Changed(provider string, state health.State) {
	b.mu.Lock()
	b.untold[provider] = state
	b.mu.Unlock()
	b.wake()
}

// wake lets Run look for something to tell.
func (b *Breakers) wake() {
	select {
	case b.news <- struct{}{}:
	default: // it is going to look anyway
	}
}

// Run tells what is new as long as the unit runs.
func (b *Breakers) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-b.news:
		}
		if err := b.tell(ctx); err != nil && ctx.Err() == nil {
			b.log.Warn("state of the providers not told", "error", err)
			time.AfterFunc(pause, b.wake)
		}
	}
}

// tell publishes the states that the others do not know yet.
func (b *Breakers) tell(ctx context.Context) error {
	b.mu.Lock()
	untold := maps.Clone(b.untold)
	b.mu.Unlock()
	for provider, state := range untold {
		event, err := b.bus.New(wire.NewID(), "k10.provider.state", map[string]any{
			"provider": provider, "state": state,
		})
		if err != nil {
			return err
		}
		if err := b.bus.Publish(ctx, event); err != nil {
			return err
		}
		b.told(provider, state)
	}
	return nil
}

// told forgets a state that the others know, unless there is a newer one.
func (b *Breakers) told(provider string, state health.State) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.untold[provider] == state {
		delete(b.untold, provider)
	}
}
