// The repetition: erasures that the component has confirmed and that its database does not know any more, usually
// after a restore (K17 LLD 3.6). K17 names them, and they go the way of every other request.

package privacy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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
	// often is the time after which a running unit asks K17 again. A database can be put back to a moment so shortly
	// ago that its time is still the one that the unit knows. It is much shorter than overlap.
	often = time.Hour
	// soon is the time between two looks as long as something is missing. When K17 does not answer, each pause is
	// twice the one before, but never longer than most.
	soon = time.Second
	most = 30 * time.Second
	// rest is the time after which a repeated erasure asks again whether a legal hold still keeps the data. K17
	// does not send an event for it, because it has the confirmation from before.
	rest = time.Hour
	// keptNote is what K17 shows as long as a legal hold keeps what was erased before.
	keptNote = "A legal hold keeps whatever has come back with a backup after the erasure."
)

const (
	// begin writes the row before the first comparison, with a time that asks for everything. Without a row nobody
	// could see that the database was put back during the comparison.
	begin = "INSERT INTO privacy_complete (until) VALUES (timestamptz 'epoch') ON CONFLICT DO NOTHING"
	// completeUntil also says whether the time can be right. One that has not come yet was written while the clock of
	// the database was wrong, so it says nothing.
	completeUntil = "SELECT until, until <= clock_timestamp() + interval '1 minute' FROM privacy_complete"
	// moveOn finds nothing when the database was put back to an earlier time since the time was read. Otherwise the
	// time never goes back, except from one that has not come yet.
	moveOn = `UPDATE privacy_complete
SET until = CASE WHEN until <= clock_timestamp() + interval '1 minute' THEN greatest(until, clock_timestamp())
  ELSE clock_timestamp() END
WHERE until >= $1 RETURNING until`

	// again takes erasures up once more, unless the database knows that they were carried out: that is noted in the
	// transaction in which the data goes. One that is being repeated already goes on where it is. When a new round
	// is here already and the database knows no result of the one before, the new round erases again what came back.
	again = `INSERT INTO privacy_request (request, kind, subject, due, round, state, repeats, ended)
SELECT request::uuid, 'erasure', subject, due, round, 'repeating', now(), now()
FROM unnest($1::text[], $2::text[], $3::timestamptz[], $4::integer[]) AS erased (request, subject, due, round)
ON CONFLICT (request) DO UPDATE SET next = now(), asked = privacy_request.asked + 1,
  state = CASE WHEN privacy_request.round > excluded.round THEN 'waiting' ELSE 'repeating' END,
  round = greatest(privacy_request.round, excluded.round),
  begun = false, looked = false, confirmation = '{}', failed = NULL, repeats = now(),
  ended = CASE WHEN privacy_request.round > excluded.round THEN privacy_request.ended
    ELSE coalesce(privacy_request.ended, now()) END
WHERE privacy_request.round < excluded.round
  OR privacy_request.round = excluded.round AND privacy_request.state IN ('waiting', 'held')
  OR privacy_request.round > excluded.round AND privacy_request.state IN ('waiting', 'held')
    AND privacy_request.repeats IS NULL AND NOT privacy_request.begun
    AND privacy_request.confirmation->>'result' IS NULL`
	// left also counts what K17 has asked for in a new round before the component had repeated it. It does not count
	// what a legal hold keeps, or what the component looks at once more later.
	left = `SELECT count(*) FROM privacy_request
WHERE state IN ('waiting', 'repeating') AND repeats IS NOT NULL AND NOT looked`
	restUntil = `UPDATE privacy_request SET next = now() + make_interval(secs => $2), failed = NULL, looked = true
WHERE request = $1 AND state = 'repeating'`
)

// erased is an erasure as K17 names it.
type erased struct {
	Request wire.ID        `json:"request"`
	Subject wire.Pseudonym `json:"subject"`
	Due     wire.Timestamp `json:"due"`
	Round   int            `json:"round"`
}

// compare lets the erasures that the database lacks be repeated, as long as the unit runs.
func (h *Holder) compare(ctx context.Context) error {
	for told := false; ; {
		state := h.complete(ctx)
		if ctx.Err() != nil {
			return nil
		}
		h.lost.note(state)
		if told && state == nil {
			h.base.Log.Info("the database has every erasure that K17 has named")
		} else if !told && state != nil {
			h.base.Log.Warn("erasures can be missing in the database", "error", state)
		}
		told = state != nil
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(h.lost.pause(state)):
		}
	}
}

// complete compares the database with K17 at the start, when it is older than this instance has seen it before, and
// regularly. An error says what is missing or not known.
func (h *Holder) complete(ctx context.Context) error {
	found, err := h.marked(ctx)
	if err != nil {
		return err
	}
	if found.until.Before(h.lost.last) {
		h.lost.restart()
	}
	if !h.lost.due(found) {
		return h.move(ctx, found, nil, false)
	}
	named, err := h.named(ctx, found.since())
	if err != nil {
		return h.unanswered(err)
	}
	return h.move(ctx, found, named, true)
}

// unanswered returns the state when K17 cannot be asked. A unit that was compared before goes on with what it knows.
// The time stays where it is until K17 answers, so nothing is left out then.
func (h *Holder) unanswered(reason error) error {
	h.lost.failures++
	if !h.lost.answered() {
		return fmt.Errorf("%w: %w", errNotCompared, reason)
	}
	if h.lost.failures == 1 {
		h.base.Log.Warn("K17 does not say which erasures the component has confirmed", "error", reason)
	}
	return h.lost.missing()
}

// marked returns until when the database is complete.
func (h *Holder) marked(ctx context.Context) (found mark, err error) {
	err = h.parts.Database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, begin); err != nil {
			return err
		}
		return tx.QueryRow(ctx, completeUntil).Scan(&found.until, &found.plausible)
	})
	return found, err
}

// move keeps what the database does not know of the erasures that K17 has named, notes that it is complete until
// now, and returns what is still to be done. All of that is one transaction: a database that is put back before it
// is compared again, and one that is put back after it shows an earlier time. Another instance can have asked K17,
// so every instance counts for itself.
func (h *Holder) move(ctx context.Context, found mark, named []erased, asked bool) error {
	var made time.Time
	var lacks int64
	var number int
	err := h.parts.Database.Write(ctx, func(tx pgx.Tx) (err error) {
		if err := tx.QueryRow(ctx, moveOn, found.until).Scan(&made); err != nil {
			return err
		}
		if lacks, err = takeUp(ctx, tx, named); err != nil {
			return err
		}
		return tx.QueryRow(ctx, left).Scan(&number)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		h.lost.restart()
		return errNotCompared
	}
	if err != nil {
		return err
	}
	if lacks > 0 {
		h.base.Log.Warn("the database does not know erasures that were confirmed; they are repeated", "count", lacks)
	}
	if h.lost.reached(made, asked) || lacks > 0 {
		h.hurry()
	}
	if number > 0 {
		return fmt.Errorf("%d erasures have to be carried out again", number)
	}
	return nil
}

// named asks K17 what the component has confirmed since a time. Without a time that is everything K17 still has.
func (h *Holder) named(ctx context.Context, until time.Time) ([]erased, error) {
	since, all := time.Unix(0, 0), []erased(nil)
	if !until.IsZero() {
		since = until.Add(-overlap)
	}
	query := url.Values{"since": {wire.At(since).String()}}
	for {
		found, next, err := h.page(ctx, query)
		if err != nil {
			return nil, err
		}
		if all = append(all, found...); next == "" {
			return all, nil
		}
		query.Set("after", string(next))
	}
}

// takeUp keeps the erasures that the database does not know, and returns how many these are.
func takeUp(ctx context.Context, tx pgx.Tx, named []erased) (int64, error) {
	if len(named) == 0 {
		return 0, nil
	}
	var requests, subjects []string
	var limits []time.Time
	var rounds []int
	for _, each := range named {
		requests, subjects = append(requests, string(each.Request)), append(subjects, string(each.Subject))
		limits, rounds = append(limits, each.Due.Time), append(rounds, each.Round)
	}
	done, err := tx.Exec(ctx, again, requests, subjects, limits, rounds)
	return done.RowsAffected(), err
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

// keepLonger lets a repeated erasure wait for the end of a legal hold. K17 learns of it, because the person still
// reads there that their data is erased. The unit does not wait until K17 has learned it.
func (h *Holder) keepLonger(ctx context.Context, found row) error {
	h.base.Log.Warn("a legal hold keeps whatever came back with a backup", "id", string(found.Request))
	if err := h.exec(ctx, restUntil, string(found.Request), rest.Seconds()); err != nil {
		return err
	}
	_, err := h.tell(ctx, found, confirmation{Result: resultRefused, Note: keptNote})
	return err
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
