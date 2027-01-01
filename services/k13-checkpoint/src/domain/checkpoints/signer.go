// The signer: when it looks at the tree, and what the others hear of it.

package checkpoints

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

const (
	// pause is the time between two looks at the tree. A look that takes longer than limit has failed.
	// K14 forgets a halt that nobody repeats for 10 seconds, so both are shorter than that.
	pause, limit = 5 * time.Second, 8 * time.Second
	// purpose is that of the calls to the acceptor and to K18.
	purpose = "system.checkpoint"
)

// State says how the signing goes (Health.signing in k13.checkpoints.v1).
type State string

// The states of a signer. It is halted when the tree contradicts the last checkpoint or nobody knows whether K18 has
// signed that one, and delayed when somebody it needs did not answer.
const (
	Ready   State = "ready"
	Delayed State = "delayed"
	Halted  State = "halted"
)

// Reason says why a signer is halted (k13.halted in k13.events.v1).
type Reason string

// The reasons.
const (
	Consistency   Reason = "consistency"
	CheckpointKey Reason = "checkpoint_key"
)

// reasonOf returns why an error halts the signer, or nothing if it does not.
func reasonOf(err error) Reason {
	switch {
	case errors.Is(err, ErrContradiction):
		return Consistency
	case errors.Is(err, ErrUnconfirmed):
		return CheckpointKey
	default:
		return ""
	}
}

// Ports are what a signer works with.
type Ports struct {
	Log      Log
	Register Register
	Keys     Keys
	Publish  Publish
}

// Signer signs the trees of one installation.
type Signer struct {
	installation string
	ports        Ports
	log          *slog.Logger

	// known is what was kept outside of the installation and is not proven to be in the tree yet. proven is
	// the last checkpoint whose signatures this process has made or checked itself, and silent says that the
	// last event could not be sent. since is how new the keys of K18 have to be, and locked are those that it has
	// locked; both are zero except when a look begins again. Only Run uses them.
	known  []Known
	proven Signed
	silent bool
	since  time.Time
	locked []jose.LockedKey

	mu    sync.Mutex
	last  Signed
	state State
	// reason is why the signer is halted, or empty.
	reason Reason
	// fault is why the tree is not signed, and missing why the register is not complete.
	fault, missing error
}

// New returns a signer that looks at the tree as soon as it runs. It compares the tree also with the
// checkpoints that were kept outside of the installation; there may be none.
func New(installation string, ports Ports, known []Known, log *slog.Logger) *Signer {
	made := &Signer{
		installation: installation, ports: ports, known: slices.Clone(known), log: log,
		fault: errors.New("nobody has looked at the tree yet"),
	}
	if len(known) > 0 {
		made.missing = errUnread
	}
	return made
}

// Report returns how the signing goes and the last checkpoint; the size of its tree is zero as long as
// none is known.
func (s *Signer) Report() (State, Signed) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == "" {
		return Delayed, s.last
	}
	return s.state, s.last
}

// Fault returns why the tree is not signed, or nil.
func (s *Signer) Fault() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fault
}

// Run signs until the context ends.
func (s *Signer) Run(ctx context.Context) error {
	clock := time.NewTicker(pause)
	defer clock.Stop()
	for {
		s.look(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-clock.C:
		}
	}
}

// look does what is due. It tells K14 of a contradiction as soon as it finds one, and again with every
// look as long as it stands.
func (s *Signer) look(ctx context.Context) {
	call := callctx.NewCall(purpose)
	call.Deadline = time.Now().Add(limit)
	limited, cancel := callctx.With(ctx, call)
	defer cancel()
	if state, _ := s.Report(); state == Halted {
		s.sendHalt(limited)
	}
	err := s.sign(limited)
	if ctx.Err() != nil {
		return // the unit ends, and that is why the look failed
	}
	if s.settle(err) {
		s.sendHalt(limited)
	}
}

// settle keeps how a look went and reports whether it found a reason to halt that was not known. A known
// one stands until a look proves that it is over; one that got no answer proves nothing.
func (s *Signer) settle(err error) (found bool) {
	state, reason := Ready, reasonOf(err)
	switch {
	case reason != "":
		state = Halted
	case err != nil:
		state = Delayed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.state
	if before == Halted && state == Delayed {
		return false
	}
	found = reason != "" && reason != s.reason
	s.state, s.reason, s.fault = state, reason, err
	if state == before && !found {
		return false
	}
	switch state {
	case Halted:
		s.log.Error("the tree does not go on from the last checkpoint and is not signed", "reason", string(reason),
			"error", err)
	case Delayed:
		s.log.Warn("the tree cannot be signed", "error", err)
	default:
		s.log.Info("the tree is signed while it grows")
	}
	return found
}

// sendHalt tells K14 that nobody can rely on the evidence chain.
func (s *Signer) sendHalt(ctx context.Context) {
	s.mu.Lock()
	reason := s.reason
	s.mu.Unlock()
	s.send(ctx, "k13.halted", struct {
		Reason Reason `json:"reason"`
	}{reason})
}

// send publishes an event. One that gets lost is not sent again: the next one says more.
func (s *Signer) send(ctx context.Context, kind string, data any) {
	err := s.ports.Publish(ctx, kind, data)
	if err != nil && !s.silent {
		s.log.Error("an event cannot be sent", "kind", kind, "error", err)
	}
	s.silent = err != nil
}
