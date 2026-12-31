// Waiting for the change of a session, whichever instance of whichever unit makes it.

package postgres

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const revisionsOf = "SELECT id::text, revision FROM session WHERE id = ANY ($1::text[]::uuid[])"

// Watcher asks the database again and again for the revisions of all sessions for whose change
// somebody waits, with one query for all of them.
type Watcher struct {
	sessions *Sessions
	pause    time.Duration

	mu      sync.Mutex
	watched map[wire.ID]*watched
}

// watched is a session for whose change somebody waits.
type watched struct {
	waiting int
	// revision is the newest one that is known. When there is a newer one, next is closed.
	revision int64
	next     chan struct{}
}

// raise wakes everybody who waits, if a revision is later than the one that was known.
func (w *watched) raise(revision int64) {
	if revision <= w.revision {
		return
	}
	w.revision = revision
	close(w.next)
	w.next = make(chan struct{})
}

// NewWatcher returns a watcher with a pause between two queries. It sees nothing before Run.
func NewWatcher(sessions *Sessions, pause time.Duration) *Watcher {
	return &Watcher{sessions: sessions, pause: pause, watched: map[wire.ID]*watched{}}
}

// After returns true as soon as a session has a later revision than the given one, and false when the
// context ends before.
func (w *Watcher) After(ctx context.Context, id wire.ID, revision int64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	entry := w.watched[id]
	if entry == nil {
		entry = &watched{next: make(chan struct{})}
		w.watched[id] = entry
	}
	entry.waiting++
	defer func() {
		if entry.waiting--; entry.waiting == 0 {
			delete(w.watched, id)
		}
	}()
	entry.raise(revision)
	for entry.revision <= revision {
		next := entry.next
		w.mu.Unlock()
		select {
		case <-next:
		case <-ctx.Done():
		}
		w.mu.Lock()
		if ctx.Err() != nil {
			return false
		}
	}
	return true
}

// Run looks for changes as long as the unit runs. When the database does not answer, whoever waits
// goes on waiting, and then sees the error with the next question of their own.
func (w *Watcher) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if wanted := w.wanted(); len(wanted) > 0 {
			if found, err := w.revisions(ctx, wanted); err == nil {
				w.tell(found)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.pause):
		}
	}
	return nil
}

// wanted returns the sessions for which somebody waits.
func (w *Watcher) wanted() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	wanted := make([]string, 0, len(w.watched))
	for id := range w.watched {
		wanted = append(wanted, string(id))
	}
	return wanted
}

// revisions returns the revisions of sessions.
func (w *Watcher) revisions(ctx context.Context, wanted []string) (map[wire.ID]int64, error) {
	found := make(map[wire.ID]int64, len(wanted))
	err := w.sessions.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, revisionsOf, wanted)
		if err != nil {
			return err
		}
		var id wire.ID
		var revision int64
		_, err = pgx.ForEachRow(rows, []any{&id, &revision}, func() error {
			found[id] = revision
			return nil
		})
		return err
	})
	return found, err
}

// tell wakes everybody whose session has a later revision than the one that was known.
func (w *Watcher) tell(found map[wire.ID]int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, revision := range found {
		if entry := w.watched[id]; entry != nil {
			entry.raise(revision)
		}
	}
}
