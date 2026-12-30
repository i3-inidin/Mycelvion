// Package heartbeat tells K14 whether the evidence chain takes entries (K13 LLD 3.2). K14 halts the
// installation when it hears nothing for 30 seconds, or when K13 says that it is halted.
package heartbeat

import (
	"context"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

const (
	// pause is the time between two heartbeats, look the time between two looks at the chain.
	pause, look = 5 * time.Second, time.Second
	// grace is how long the chain may be halted by its log before K14 hears of it. Whoever needs an
	// entry in that time gets no confirmation and halts by itself; the word to K14 stops everybody and
	// is followed by a phase of observation.
	grace = 5 * time.Second
)

// Chain is what the heartbeat is about.
type Chain interface {
	// Head returns the state of the tree; its leaf is empty as long as the size is unknown.
	Head() chain.Head
	// Halted returns why no entries are taken and since when, or nil.
	Halted() (halt *chain.Halt, since time.Time)
}

// Publish sends an event of k13.events.v1.
type Publish func(ctx context.Context, kind string, data any) error

// Heart sends the events.
type Heart struct {
	chain   Chain
	publish Publish
	log     *slog.Logger

	// told is the reason of the halt that K14 has heard of, or empty.
	told chain.Reason
	// next is when the next heartbeat is due.
	next time.Time
	// silent says that the last event could not be sent.
	silent bool
}

// New returns a heart that beats as soon as it runs.
func New(of Chain, publish Publish, log *slog.Logger) *Heart {
	return &Heart{chain: of, publish: publish, log: log}
}

// Run sends until the context ends.
func (h *Heart) Run(ctx context.Context) error {
	clock := time.NewTicker(look)
	defer clock.Stop()
	for {
		h.beat(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-clock.C:
		}
	}
}

// beat sends what is due: a change at once, otherwise a heartbeat after the pause. In the first
// seconds of a halt it sends nothing, and never that the chain is ready.
func (h *Heart) beat(ctx context.Context) {
	state, reason := "ready", chain.Reason("")
	if halt, since := h.chain.Halted(); halt != nil {
		if halt.Reason == chain.Log && time.Since(since) < grace {
			return
		}
		state, reason = "halted", halt.Reason
	}
	now := time.Now()
	if reason == h.told && now.Before(h.next) {
		return
	}
	if reason != h.told && reason != "" && !h.send(ctx, "k13.halted", struct {
		Reason chain.Reason `json:"reason"`
	}{reason}) {
		return
	}
	h.told = reason
	head := h.chain.Head()
	if head.Leaf == "" {
		return // a heartbeat needs the size; K14 has heard of the halt
	}
	if h.send(ctx, "k13.heartbeat", struct {
		Acceptor string `json:"acceptor"`
		Size     uint64 `json:"size"`
	}{state, head.Size}) {
		h.next = now.Add(pause)
	}
}

// send publishes an event and reports whether it is on its way. What could not be sent is not kept:
// the next look sends what is true then.
func (h *Heart) send(ctx context.Context, kind string, data any) bool {
	err := h.publish(ctx, kind, data)
	switch {
	case err != nil && !h.silent && ctx.Err() == nil:
		h.log.Error("no sign of life can be sent", "kind", kind, "error", err)
	case err == nil && h.silent:
		h.log.Info("signs of life are sent again")
	}
	h.silent = err != nil
	return err == nil
}
