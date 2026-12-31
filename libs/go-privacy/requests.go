// The requests in the database of the component.

package privacy

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// state says what a request waits for; the migration explains the states.
type state string

const (
	waiting   state = "waiting"
	held      state = "held"
	answered  state = "answered"
	confirmed state = "confirmed"
	// repeating and repeated are waiting and answered for an erasure from before a restore that K17 has already.
	repeating state = "repeating"
	repeated  state = "repeated"
)

// open are the states in which K17 still waits, in the order in which they are measured.
var open = []state{waiting, held, answered}

// row is a request with what the component has done so far.
type row struct {
	Task

	state  state
	round  int
	asked  int
	begun  bool
	failed bool
	said   confirmation
	// repeats is when the component has learned that it has to erase again what came back with a backup; nil for
	// every other request. looked says that its first look is over.
	repeats *time.Time
	looked  bool
}

const columns = `request::text, kind, subject, due, state, round, asked, begun, failed IS NOT NULL, confirmation,
repeats, looked`

const (
	// accept keeps a request that K17 has sent. K17 sends one again when it misses the confirmation; then
	// a component that has acted only confirms again. In a new round it acts again: no legal hold keeps the
	// data any more, or something may have come since the confirmation. Then it also has to confirm what it only
	// had to repeat before.
	accept = `INSERT INTO privacy_request (request, kind, subject, due, round) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (request) DO UPDATE SET asked = privacy_request.asked + 1, next = now(),
  state = CASE WHEN excluded.round > privacy_request.round OR privacy_request.state = 'held' THEN 'waiting'
    WHEN privacy_request.state = 'confirmed' THEN 'answered' ELSE privacy_request.state END,
  round = greatest(excluded.round, privacy_request.round),
  begun = privacy_request.begun AND privacy_request.confirmation->>'result' IS DISTINCT FROM 'nothing_held'`
	end  = "UPDATE privacy_request SET ended = coalesce(ended, now()) WHERE request = $1"
	drop = "DELETE FROM privacy_request WHERE request = $1"

	due = "SELECT " + columns + ` FROM privacy_request
WHERE state IN ('waiting', 'answered', 'repeating', 'repeated') AND next <= now() ORDER BY next LIMIT 1`
	// lock finds nothing when another instance is working on the request, or when it is gone.
	lock = "SELECT " + columns + ` FROM privacy_request
WHERE request = $1 AND state IN ('waiting', 'repeating') FOR UPDATE SKIP LOCKED`
	// save lets the component go on after so many seconds, by the clock of the database as everywhere here.
	save = `UPDATE privacy_request
SET state = $2, next = now() + make_interval(secs => $3), begun = true, confirmation = $4, failed = NULL,
  looked = looked OR $3 > 0, repeats = CASE WHEN $2 <> 'confirmed' THEN repeats END WHERE request = $1`
	// reach ends a repetition too. What K17 asks afterwards is no part of it.
	reach = `UPDATE privacy_request SET state = $3, failed = NULL, repeats = NULL WHERE request = $1 AND asked = $2`
	delay = `UPDATE privacy_request
SET next = now() + make_interval(secs => $2), failed = coalesce(failed, now()) WHERE request = $1`

	// forget deletes what nobody asks for any more: K17 gets exports for seven days after the end. The
	// year is for requests whose end the component has not heard of.
	forget = `DELETE FROM privacy_request WHERE state = 'confirmed'
AND (ended < now() - interval '30 days' OR due < now() - interval '1 year')`
	count = `SELECT state, count(*), count(failed), coalesce(min(failed), now()) FROM privacy_request
WHERE state <> 'confirmed' GROUP BY state`
	exporting = `SELECT subject FROM privacy_request
WHERE request = $1 AND kind = 'access' AND state IN ('answered', 'confirmed')`
)

// find reads one request; there may be none.
func find(ctx context.Context, tx pgx.Tx, query string, arguments ...any) (row, bool, error) {
	var found row
	var request, subject, reached, kind string
	var limit time.Time
	var said []byte
	err := tx.QueryRow(ctx, query, arguments...).Scan(
		&request, &kind, &subject, &limit, &reached, &found.round, &found.asked, &found.begun, &found.failed, &said,
		&found.repeats, &found.looked)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, false, nil
	}
	if err != nil {
		return row{}, false, err
	}
	found.Task = Task{
		Request: wire.ID(request), Kind: Kind(kind), Subject: wire.Pseudonym(subject), Due: wire.At(limit),
	}
	found.state = state(reached)
	if err := json.Unmarshal(said, &found.said); err != nil {
		return row{}, false, fmt.Errorf("confirmation of request %s: %w", request, err)
	}
	return found, true, nil
}

// after returns the request after a step of the component. The export is the operation from which K17
// gets data of a person, or nil.
func (r row) after(answer Answer, export *contract.Operation) (row, error) {
	if answer.handsOver {
		if export == nil {
			return r, errors.New("the registry of the holders names no export of the component")
		}
		address, err := export.URL(map[string]string{"request": string(r.Request)}, nil)
		if err != nil {
			return r, err
		}
		answer.said.Export = address
	}
	said, err := r.said.with(r.Kind, r.begun, answer)
	if err != nil {
		return r, err
	}
	// A proof says that this step has erased something, also when it leaves the rest open. After its first look K17
	// can have learned of a legal hold.
	found := r.begun || r.looked || said.Result == resultDone || len(said.Evidence)+len(said.Certificates) > 0
	r.said, r.begun = said, true
	switch {
	case answer.goesOn:
		// The state stays: there is more to do.
	case r.state != repeating:
		r.state = answered
	case found:
		r.state = repeated
	default:
		// Nothing had come back, so K17 has nothing to learn, also not again what the component leaves open.
		r.state = confirmed
	}
	return r, nil
}

// keep writes the request after a step. The component goes on after the pause.
func (r row) keep(ctx context.Context, tx pgx.Tx, pause time.Duration) error {
	said, err := json.Marshal(r.said)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, save, string(r.Request), string(r.state), pause.Seconds(), said)
	return err
}

// backlog is what K17 still waits for.
type backlog struct {
	waits map[state]int
	// failed counts the requests that the component has tried in vain, the first one since.
	failed int
	since  time.Time
}

// read counts the requests by their states. A repetition is measured like a request in the same state.
func (b *backlog) read(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, count)
	if err != nil {
		return err
	}
	b.waits, b.since = map[state]int{}, time.Now()
	var reached string
	var number, failed int
	var since time.Time
	like := map[state]state{repeating: waiting, repeated: answered}
	_, err = pgx.ForEachRow(rows, []any{&reached, &number, &failed, &since}, func() error {
		b.waits[cmp.Or(like[state(reached)], state(reached))] += number
		b.failed += failed
		if failed > 0 && since.Before(b.since) {
			b.since = since
		}
		return nil
	})
	return err
}
