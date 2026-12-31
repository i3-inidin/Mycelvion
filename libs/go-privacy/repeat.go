// The repetition: erasures that the component has confirmed and that its database does not know any more, usually
// after a restore (K17 LLD 3.6). K17 names them, and they go the way of every other request.

package privacy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// repetition is the name of the check, the notice and the part of the unit.
	repetition = "erasures from before a restore"
	// overlap goes back behind the time until which the database is complete, because K17 has another clock.
	overlap = 24 * time.Hour
	// watch is the time between two looks whether the database was put back while the unit runs.
	watch = time.Minute
	// soon is the time between two looks as long as something is missing.
	soon = time.Second
	// rest is the time after which a repeated erasure asks again whether a legal hold still keeps the data. K17
	// does not send an event for it, because it has the confirmation from before.
	rest = time.Hour
)

const (
	completeUntil = "SELECT until FROM privacy_complete"
	// moveOn never goes back, so a time before one that an instance has seen means that the database was put back.
	moveOn = `INSERT INTO privacy_complete (until) VALUES (now())
ON CONFLICT (single) DO UPDATE SET until = greatest(privacy_complete.until, now()) RETURNING until`

	// again takes an erasure up once more, unless the database knows that it was carried out: that is noted in the
	// transaction in which the data goes. One that is being repeated already goes on where it is.
	again = `INSERT INTO privacy_request (request, kind, subject, due, round, repeats, ended)
VALUES ($1, 'erasure', $2, $3, $4, now(), now())
ON CONFLICT (request) DO UPDATE SET state = 'waiting', next = now(), asked = privacy_request.asked + 1,
  round = excluded.round, begun = false, confirmation = '{}', failed = NULL, repeats = now(),
  ended = coalesce(privacy_request.ended, now())
WHERE privacy_request.round < excluded.round
  OR privacy_request.round = excluded.round AND privacy_request.repeats IS NULL
    AND privacy_request.state IN ('waiting', 'held')`
	// left does not count what a legal hold keeps, or what the component looks at once more later.
	left = `SELECT count(*) FROM privacy_request
WHERE repeats IS NOT NULL AND state = 'waiting' AND (failed IS NOT NULL OR next <= now())`
	restUntil = `UPDATE privacy_request
SET next = now() + make_interval(secs => $2), failed = NULL WHERE request = $1`
)

// errNotCompared is the state of a unit that has just started, or whose database was put back.
var errNotCompared = errors.New("the database is not yet compared with the erasures at K17")

// erased is an erasure as K17 names it.
type erased struct {
	Request wire.ID        `json:"request"`
	Subject wire.Pseudonym `json:"subject"`
	Due     wire.Timestamp `json:"due"`
	Round   int            `json:"round"`
}

// comparison knows whether the database has every erasure that the component has confirmed.
type comparison struct {
	// seen is the last time until which this instance knew the database to be complete.
	seen time.Time

	mu sync.Mutex
	// state says what is missing; nil means nothing.
	state error
}

// missing returns why an erased person can still be in the database, or nil.
func (c *comparison) missing() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// note keeps the state and returns the one before.
func (c *comparison) note(state error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.state
	c.state = state
	return before
}

// compare lets the erasures that the database lacks be repeated, as long as the unit runs.
func (h *Holder) compare(ctx context.Context) error {
	for {
		pause := watch
		state := h.complete(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if state != nil {
			pause = soon
		}
		if before := h.lost.note(state); before != nil && state == nil {
			h.base.Log.Info("the database has every erasure")
		} else if state != nil && (before == nil || errors.Is(before, errNotCompared)) {
			h.base.Log.Warn("erasures can be missing in the database", "error", state)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// complete compares the database with K17 at the start, and when it is older than this instance has seen it
// before. An error says what is still missing.
func (h *Holder) complete(ctx context.Context) error {
	var until time.Time
	err := h.parts.Database.Read(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, completeUntil).Scan(&until)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	open := h.lost.missing() == nil
	if h.lost.seen.IsZero() || until.Before(h.lost.seen) {
		h.lost.note(errNotCompared)
		h.lost.seen, open = time.Time{}, false
		if err := h.takeUp(ctx, until); err != nil {
			return err
		}
	}
	number := 0
	err = h.parts.Database.Write(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, moveOn).Scan(&h.lost.seen); err != nil || open {
			return err
		}
		return tx.QueryRow(ctx, left).Scan(&number)
	})
	if err == nil && number > 0 {
		err = fmt.Errorf("%d erasures have to be carried out again", number)
	}
	return err
}

// takeUp asks K17 what the component has confirmed since a time, and keeps what the database does not know. Without
// a time that is everything K17 still has.
func (h *Holder) takeUp(ctx context.Context, until time.Time) error {
	since, count := time.Unix(0, 0), int64(0)
	if !until.IsZero() {
		since = until.Add(-overlap)
	}
	query := url.Values{"since": {wire.At(since).String()}}
	for next := wire.ID(""); ; {
		var found []erased
		var err error
		if found, next, err = h.page(ctx, query); err != nil {
			return err
		}
		err = h.parts.Database.Write(ctx, func(tx pgx.Tx) error {
			for _, each := range found {
				done, err := tx.Exec(ctx, again, string(each.Request), string(each.Subject), each.Due.Time, each.Round)
				if err != nil {
					return err
				}
				count += done.RowsAffected()
			}
			return nil
		})
		if err != nil {
			return err
		}
		if next == "" {
			break
		}
		query.Set("after", string(next))
	}
	if count > 0 {
		h.base.Log.Warn("the database does not know erasures that were confirmed; they are repeated", "count", count)
		h.hurry()
	}
	return nil
}

// page returns erasures that the component has confirmed, and where the following page starts.
func (h *Holder) page(ctx context.Context, query url.Values) ([]erased, wire.ID, error) {
	ctx, cancel := account(ctx)
	defer cancel()
	var found struct {
		Erasures []erased `json:"erasures"`
		Next     wire.ID  `json:"next"`
	}
	_, err := h.parts.Calls.Call(ctx, "listErasures", client.Input{Query: query}, &found)
	return found.Erasures, found.Next, err
}

// keepLonger lets a repeated erasure wait for the end of a legal hold.
func (h *Holder) keepLonger(ctx context.Context, found row) error {
	h.base.Log.Warn("a legal hold keeps what came back with a backup", "id", string(found.Request))
	return h.exec(ctx, restUntil, string(found.Request), rest.Seconds())
}

// Complete returns a gate for the calls of the unit. As long as somebody can be in the database whom the component
// has erased, the unit is not ready, and the gate refuses every call; what the other gate says comes first. That one
// can be nil. Call it once in Build. The duties of the component must not wait for this gate, because they open it.
//
// K02 has no such gate: K17 needs the tokens of K02 first (I-23), so K02 repeats from the evidence chain.
func (h *Holder) Complete(first server.Gate) server.Gate {
	h.base.Health.Add(repetition, h.lost.missing)
	return gate{first, h}
}

// gate is closed until the database has every erasure.
type gate struct {
	first  server.Gate
	holder *Holder
}

// Check implements server.Gate.
func (g gate) Check(call callctx.Call) *problem.Problem {
	if g.first != nil {
		if closed := g.first.Check(call); closed != nil {
			return closed
		}
	}
	if missing := g.holder.lost.missing(); missing != nil {
		return g.holder.base.Catalogue.New("halted.provider", problem.WithCause(missing))
	}
	return nil
}
