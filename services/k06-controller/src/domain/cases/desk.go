// How a test begins, is looked at and is stopped.

package cases

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// noting is the time to write down that a test could not begin, also when K08 waits no longer.
	noting = 10 * time.Second

	// The codes of the errors that keep a test from beginning.
	noSandbox = "unavailable.sandbox"
	noProof   = "halted.evidence"
)

// Sessions keeps the sessions; postgres.Sessions does.
type Sessions interface {
	Start(ctx context.Context, start session.Start) (*session.Session, bool, error)
	Change(
		ctx context.Context, id wire.ID, change func(changed *session.Session) error, texts ...session.Text,
	) (*session.Session, error)
	ByID(ctx context.Context, id wire.ID) (*session.Session, error)
}

// Proofs writes into the evidence chain that a session begins, before it does; journal.Journal does.
type Proofs interface {
	Started(ctx context.Context, begins *session.Session) error
}

// Limits are what the operator decides about tests.
type Limits struct {
	// AtOnce is how many tests run at the same time. Sandboxes is how many sessions of every kind may run so
	// that one more test begins: tests wait behind all others.
	AtOnce    int
	Sandboxes int
	// Cost is the most that the model calls of one test may cost.
	Cost session.Cost
}

// Desk takes the tests of K08.
type Desk struct {
	Sessions Sessions
	// Rooms is nil as long as the installation has no runtime for sandboxes. Then there are no tests.
	Rooms  sandbox.Runtime
	Proofs Proofs
	Limits Limits
	Now    func() time.Time
}

// Fault is the error of a test that could not begin. Whoever repeats the request gets the same one.
type Fault struct {
	// Code is that of K06, without the component.
	Code  string
	cause error
}

// Error implements error.
func (f *Fault) Error() string {
	if f.cause == nil {
		return f.Code + ", as at the first request"
	}
	return f.Code + ": " + f.cause.Error()
}

// Unwrap returns the exact cause, which a repeat does not know.
func (f *Fault) Unwrap() error { return f.cause }

// Start begins the run of a case. The same key begins it once. The error wraps ErrNotBuilt or ErrOrder, or is
// session.ErrFull, session.ErrOtherRequest or a Fault.
func (d *Desk) Start(ctx context.Context, key string, order Order) (*session.Session, error) {
	if d.Rooms == nil {
		return nil, ErrNotBuilt
	}
	ticket := newTicket()
	start, refusal, err := d.prepare(ctx, order)
	if err != nil {
		return nil, err
	}
	isolation, lacking := d.assured(ctx)
	start.Order.Key = key
	start.Room.Ticket, start.Room.Isolation = wire.SHA256([]byte(ticket)), isolation
	kept, isNew, err := d.Sessions.Start(ctx, start)
	switch {
	case err != nil:
		return nil, err
	case kept.Fault != "":
		return nil, &Fault{Code: kept.Fault}
	case !isNew:
		return kept, nil
	case refusal != nil:
		return d.reject(ctx, kept, refusal)
	case lacking != nil:
		return nil, d.fail(ctx, kept, noSandbox, lacking)
	}
	return d.begin(ctx, kept, ticket)
}

// assured returns how the sandboxes for tests are apart from their host, or why there is none.
func (d *Desk) assured(ctx context.Context) (string, error) {
	assurance, err := d.Rooms.Assures(ctx, sandbox.ForTest)
	if err != nil {
		return "", fmt.Errorf("%w: %w", sandbox.ErrNone, err)
	}
	return assurance.Isolation, assurance.Check()
}

// begin proves a new test and gives it a sandbox (K06 LLD 2.3).
func (d *Desk) begin(ctx context.Context, made *session.Session, ticket string) (*session.Session, error) {
	if err := d.Proofs.Started(ctx, made); err != nil {
		return nil, d.fail(ctx, made, noProof, err)
	}
	claim := sandbox.Claim{Name: made.Room.Place, Class: sandbox.ForTest, Session: made.ID, Ticket: ticket}
	if err := d.Rooms.Claim(ctx, claim); err != nil {
		return nil, d.fail(ctx, made, noSandbox, fmt.Errorf("%w: %w", sandbox.ErrNone, err))
	}
	return d.claimed(ctx, made)
}

// claimed notes that the sandbox of a test is there, also when K08 waits no longer, and returns the test as it is
// now: a halt or a stop may have ended it before there was a sandbox to delete.
func (d *Desk) claimed(ctx context.Context, made *session.Session) (*session.Session, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noting)
	defer cancel()
	return d.Sessions.Change(ctx, made.ID, func(changed *session.Session) error {
		changed.Claimed(d.Now())
		return nil
	})
}

// reject keeps a test whose input the agent must not have. Any other session would not start; here K08 has to
// see it.
func (d *Desk) reject(ctx context.Context, made *session.Session, refusal *marks.Refusal) (
	*session.Session, error,
) {
	return d.Sessions.Change(ctx, made.ID, func(changed *session.Session) error {
		changed.Reject(refusal, d.Now())
		return nil
	})
}

// fail notes why a test did not begin, and returns the error for K08. When nobody can note it, the test ends by
// itself because its sandbox does not come.
func (d *Desk) fail(ctx context.Context, made *session.Session, code string, cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noting)
	defer cancel()
	_, err := d.Sessions.Change(ctx, made.ID, func(changed *session.Session) error {
		changed.Fail(code, d.Now())
		return nil
	})
	return &Fault{Code: code, cause: errors.Join(cause, err)}
}

// Get returns a test. Every other session is session.ErrUnknown.
func (d *Desk) Get(ctx context.Context, id wire.ID) (*session.Session, error) {
	found, err := d.Sessions.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Case == nil {
		return nil, session.ErrUnknown
	}
	return found, nil
}

// Stop ends a test that nobody needs any more, after the call that is under way.
func (d *Desk) Stop(ctx context.Context, id wire.ID) error {
	_, err := d.Sessions.Change(ctx, id, func(changed *session.Session) error {
		if changed.Case == nil {
			return session.ErrUnknown
		}
		changed.Leave(session.Stopped, d.Now())
		return nil
	})
	return err
}

// newTicket returns what opens a session once: 256 random bits.
func newTicket() string {
	random := make([]byte, 32)
	_, _ = rand.Read(random) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(random)
}
