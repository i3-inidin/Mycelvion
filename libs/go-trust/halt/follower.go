// Package halt follows the halt state of K14 and decides from memory whether a call may start (K14
// LLD 3.1; contract k14.halt.v1). It takes the state from K14's stream and asks for it every two
// seconds while there is no stream. Without a current state for 30 seconds every call halts.
package halt

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	purpose = "system.halt-state"
	timeout = 2 * time.Second
	// silence is three missed keep-alives of the stream.
	silence   = 15 * time.Second
	pollPause = 2 * time.Second
	// maxAge is the time without a current state after which everything halts.
	maxAge = 30 * time.Second
)

//go:embed generated/k14.halt.v1.json
var haltContract []byte

// Contract is the interface of K14.
var Contract = contract.MustLoad(haltContract)

// Provider describes K14 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k14", Address: address, Contract: Contract, Failure: "halted.halt_state", Timeout: timeout,
	}
}

// Follower knows the current halt state. It is a server.Gate.
type Follower struct {
	calls     *client.Client
	catalogue *problem.Catalogue
	log       *slog.Logger
	actions   bool
	now       func() time.Time

	mu    sync.RWMutex
	state State
	// confirmed is when K14 last said that the state is current; zero before the first state.
	confirmed time.Time
}

// NewFollower returns a follower without a state: until Run has got the first one, every call halts.
// Actions says that the component takes part in actions (K11, K19, K20); halts that leave reading
// open stop it too.
func NewFollower(calls *client.Client, catalogue *problem.Catalogue, actions bool, log *slog.Logger) *Follower {
	return &Follower{calls: calls, catalogue: catalogue, actions: actions, log: log, now: time.Now}
}

// Run follows the state until the context ends.
func (f *Follower) Run(ctx context.Context) error {
	reported := false
	for ctx.Err() == nil {
		started := time.Now()
		run, end := callctx.With(ctx, callctx.NewCall(purpose))
		err := f.calls.Watch(run, "streamState", client.Input{}, silence, f.receive)
		// A stream that cannot be opened again is reported once, not every two seconds.
		lived := time.Since(started) > silence
		if ctx.Err() == nil && (lived || !reported) {
			f.log.Warn("halt state stream ended", "error", err)
		}
		reported = !lived
		if err := f.poll(run); err != nil && ctx.Err() == nil {
			f.log.Debug("halt state not received", "error", err)
		}
		end()
		select {
		case <-ctx.Done():
		case <-time.After(pollPause):
		}
	}
	return nil
}

// Check implements server.Gate.
func (f *Follower) Check(call callctx.Call) *problem.Problem {
	return f.CheckUse(call)
}

// CheckUse returns nil when no halt covers the call or anything it uses. A handler asks again with
// the tools, action types and keys as soon as it knows them.
func (f *Follower) CheckUse(call callctx.Call, uses ...Use) *problem.Problem {
	if err := f.Current(); err != nil {
		return f.catalogue.New("halted.halt_state", problem.WithCause(err))
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, each := range f.state.Halts {
		if each.applies(f.actions) && each.covers(call, uses) {
			return f.catalogue.New("halted.halt",
				problem.WithCause(fmt.Errorf("halt %s of scope %s, %s", each.ID, each.Scope, each.State)))
		}
	}
	return nil
}

// Current returns an error when there is no current state; it is a condition for readiness.
func (f *Follower) Current() error {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.confirmed.IsZero() {
		return errors.New("no halt state from k14 yet")
	}
	if age := f.now().Sub(f.confirmed); age >= maxAge {
		return fmt.Errorf("no current halt state from k14 for %s", age.Round(time.Second))
	}
	return nil
}

// InForce returns the halts that are in force, for a component that tells people about them. Without a current
// state it returns an error.
func (f *Follower) InForce() ([]Halt, error) {
	if err := f.Current(); err != nil {
		return nil, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Clone(f.state.Halts), nil
}

// poll asks for the state once.
func (f *Follower) poll(ctx context.Context) error {
	var state State
	if _, err := f.calls.Call(ctx, "getState", client.Input{}, &state); err != nil {
		return err
	}
	return f.accept(state)
}

// receive takes an event of the stream. An error ends the stream, and the state is asked for.
func (f *Follower) receive(name string, data []byte) error {
	switch name {
	case "state":
		var state State
		if err := json.Unmarshal(data, &state); err != nil {
			return fmt.Errorf("read halt state: %w", err)
		}
		return f.accept(state)
	case "keepalive":
		var alive struct {
			Version int64 `json:"version"`
		}
		if err := json.Unmarshal(data, &alive); err != nil {
			return fmt.Errorf("read keep-alive: %w", err)
		}
		return f.confirm(alive.Version)
	}
	return nil
}

// accept stores a state. A version older than the known one comes from a node that lags behind and
// could miss a halt, so it is no confirmation.
func (f *Follower) accept(state State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if state.Version < f.state.Version {
		return fmt.Errorf("k14 sent version %d after %d", state.Version, f.state.Version)
	}
	if f.confirmed.IsZero() || state.Version != f.state.Version {
		f.log.Info("halt state", "version", state.Version, "halts", len(state.Halts))
	}
	f.state, f.confirmed = state, f.now()
	return nil
}

// confirm records that a version is still current.
func (f *Follower) confirm(version int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.confirmed.IsZero() || version != f.state.Version {
		return fmt.Errorf("k14 is at version %d, known is %d", version, f.state.Version)
	}
	f.confirmed = f.now()
	return nil
}
