// The end of admissions whose last day is over (K04 LLD 3, step 5). The check says so at once; here it is
// written down, proven and announced.

package registry

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// pause is the time between two rounds.
	pause = 5 * time.Second
	// roundSize bounds the admissions that one look into the records finds.
	roundSize = 100
	// purpose is that of everything the registry does without a person.
	purpose = "system.admissions"
)

// Changes carries out changes that no request has asked for.
type Changes interface {
	// Change runs work as one change: everything of it takes effect, or nothing.
	Change(ctx context.Context, work func(book Book) error) error
}

// Expiry ends admissions when their time is over.
type Expiry struct {
	records Records
	changes Changes
	log     *slog.Logger

	mu     sync.Mutex
	reason error
}

// NewExpiry returns the step for the admissions in the records.
func NewExpiry(records Records, changes Changes, log *slog.Logger) *Expiry {
	return &Expiry{records: records, changes: changes, log: log}
}

// Run ends admissions as long as the unit runs. What fails comes again with the next round.
func (e *Expiry) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if err := e.round(ctx); ctx.Err() == nil {
			e.note(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return nil
}

// Waiting returns why admissions whose time is over are not written down, proven and announced; it is a
// notice for the health report.
func (e *Expiry) Waiting() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reason == nil {
		return nil
	}
	return fmt.Errorf("they wait: %w", e.reason)
}

// note keeps the result of a round, and logs the first failure.
func (e *Expiry) note(reason error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if reason != nil && e.reason == nil {
		e.log.Warn("admissions whose time is over wait", "error", reason)
	}
	e.reason = reason
}

// round ends every admission whose last day is over. A round is a run of its own.
func (e *Expiry) round(ctx context.Context) error {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	for {
		over, err := e.records.Overdue(ctx, DayOf(time.Now()), roundSize)
		if err != nil || len(over) == 0 {
			return err
		}
		for _, id := range over {
			if err := e.changes.Change(ctx, func(book Book) error { return expire(ctx, book, id) }); err != nil {
				return err
			}
		}
	}
}

// expire ends an admission, unless something else has ended it in the meantime.
func expire(ctx context.Context, book Book, id wire.ID) error {
	found, err := book.Admission(ctx, id)
	if err != nil || found == nil || found.State == found.State.at(time.Now(), found.Until) {
		return err
	}
	_, err = book.SaveAdmission(ctx, Event(Expired), found.becomes(Expired, "its last day is over"))
	return err
}
