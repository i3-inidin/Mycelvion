// Package reconcile compares the directory at regular intervals with what the customer's IDM lists, so
// that somebody who leaves there loses the platform although nobody has told K02 (K02 LLD 6.3).
package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	// Grace is how long the members of a group stay in it after it has disappeared at the IDM.
	Grace = 24 * time.Hour
	// pause is how often an instance asks whether a comparison is due.
	pause = 5 * time.Second
)

// Connection is the connection to an IDM: ID names it in the configuration, in logs and in the evidence
// chain, Issuer in the directory.
type Connection struct {
	ID, Issuer string
	// Interval is the time from one comparison to the next, and the most that one may take.
	Interval time.Duration
}

// Entry is what an IDM lists about one account.
type Entry struct {
	// Subject is the identifier that a sign-in brings as well; it is empty when the account has none.
	Subject string
	// Active is nil when the IDM does not say whether the person may still sign in there.
	Active *bool
	Names  directory.Names
	// Groups are all groups the person is in, nested ones included.
	Groups []string
}

// IDM is the directory of a customer's IDM.
type IDM interface {
	// People returns every account.
	People(ctx context.Context) ([]Entry, error)
	// HasPerson reports whether somebody still has an account there.
	HasPerson(ctx context.Context, subject string) (bool, error)
	// HasGroup reports whether a group is there.
	HasGroup(ctx context.Context, group string) (bool, error)
}

// Ledger keeps for all instances of the unit when an IDM is due, and what its last comparison brought.
type Ledger interface {
	// Claim gives a comparison that is due to one caller, and says how the last one ended.
	Claim(ctx context.Context, connection Connection) (mine bool, last Last, err error)
	// Present returns the subjects of the people of an issuer who have not left, with who has brought
	// them, and the time of the database.
	Present(ctx context.Context, issuer string) (map[string]directory.Source, time.Time, error)
	// Missing keeps which groups an IDM does not have, and returns those that it has not had for less
	// than the grace period.
	Missing(ctx context.Context, issuer string, groups []string, grace time.Duration) ([]string, error)
	// Settle waits for a while until the changes so far are in the evidence chain.
	Settle(ctx context.Context)
	// Finish keeps how the comparison ended that the caller has claimed. After one that failed, the next
	// is due soon.
	Finish(ctx context.Context, connection Connection, result Result) error
}

// Last is what the ledger has about the comparisons with an IDM.
type Last struct {
	// Compared is when the last one ended that did not fail; zero means that there was none yet.
	Compared time.Time
	// Failed says that the last one has failed.
	Failed bool
	// Notice is what an administrator has to know about the last one, or empty.
	Notice string
}

// Outcome is how the evidence chain calls the end of a comparison (type k02.reconcile).
type Outcome string

// The outcomes of a comparison.
const (
	Complete Outcome = "complete"
	// Partial says that some people were not compared.
	Partial Outcome = "partial"
	// Unreachable says that the IDM did not tell who is there.
	Unreachable Outcome = "unreachable"
)

// Result is how a comparison ended.
type Result struct {
	Outcome Outcome
	// Corrections counts the people whom it has changed.
	Corrections int
	// MissingGroup says that the IDM does not have a group that the configuration names.
	MissingGroup bool
	// Failed says that the comparison was broken off, mostly before it has changed anything.
	Failed bool
	// Recorded says that the result belongs into the evidence chain: of a series of failures only the
	// first one does.
	Recorded bool
	// Notice is what an administrator has to know, or empty.
	Notice string
}

// Reconciler compares the directory with one IDM.
type Reconciler struct {
	connection Connection
	idm        IDM
	directory  *directory.Directory
	ledger     Ledger
	log        *slog.Logger

	mu    sync.Mutex
	state error
}

// New returns a reconciler. Run makes it work.
func New(
	connection Connection, idm IDM, people *directory.Directory, ledger Ledger, log *slog.Logger,
) *Reconciler {
	return &Reconciler{
		connection: connection, idm: idm, directory: people, ledger: ledger,
		log: log.With("provider", connection.ID), state: errNotYet,
	}
}

// errNotYet is the state before the first comparison has ended.
var errNotYet = errors.New("the IDM has not been compared yet")

// Run compares whenever it is due and no other instance does it, until the context ends.
func (r *Reconciler) Run(ctx context.Context) error {
	for {
		mine, last, err := r.ledger.Claim(ctx, r.connection)
		r.note(last, err)
		if err == nil && mine {
			r.compare(ctx, last)
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// State returns nil when the last comparison has compared everybody, whichever instance made it, and
// else what an administrator has to know. It is a notice in the health report.
func (r *Reconciler) State() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// note keeps the state for the health report.
func (r *Reconciler) note(last Last, err error) {
	switch {
	case err != nil:
		err = fmt.Errorf("whether a comparison is due: %w", err)
	case last.Notice != "" && last.Compared.IsZero():
		err = errors.New(last.Notice)
	case last.Notice != "":
		err = fmt.Errorf("%s (last comparison: %s)", last.Notice, last.Compared.UTC().Format(time.RFC3339))
	case last.Compared.IsZero():
		err = errNotYet
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state = err
}

// compare makes one comparison, which is a run of its own, and keeps how it ended.
func (r *Reconciler) compare(ctx context.Context, last Last) {
	began := time.Now()
	ctx, end := callctx.With(ctx, callctx.NewCall(directory.Purpose))
	defer end()
	limited, cancel := context.WithTimeout(ctx, r.connection.Interval)
	result := newComparison(r).run(limited)
	cancel()
	if ctx.Err() != nil {
		return // The unit ends, and the ledger gives the comparison to another instance.
	}
	result.Recorded = !result.Failed || !last.Failed || result.Corrections > 0
	if result.Recorded {
		level := slog.LevelInfo
		if result.Notice != "" {
			level = slog.LevelWarn
		}
		r.log.Log(ctx, level, "compared the directory with the IDM", "outcome", string(result.Outcome),
			"count", result.Corrections, "reason", result.Notice, "ms", time.Since(began).Milliseconds())
	}
	if err := r.ledger.Finish(ctx, r.connection, result); err != nil {
		r.log.WarnContext(ctx, "the end of a comparison was not kept", "error", err)
	}
}
