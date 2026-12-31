// The work on the requests: one step after the other, and the confirmation at the end.

package privacy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// stepTime bounds a step of a duty. It ends before the database gives up the transaction.
	stepTime = 25 * time.Second
	// pause is the time between two rounds when no request comes, and after a failure.
	pause = 5 * time.Second
	// tidy is the time between two deletions of old requests.
	tidy = time.Hour
)

// errEarlier is the reason of requests that have waited since before the start of the unit.
var errEarlier = errors.New("the log of the last start says why")

// run works on the requests until the unit ends.
func (h *Holder) run(ctx context.Context) error {
	for ctx.Err() == nil {
		if err := h.round(ctx); ctx.Err() == nil {
			h.look(ctx, err)
		}
		select {
		case <-ctx.Done():
		case <-h.wake:
		case <-time.After(pause):
		}
	}
	return nil
}

// round goes on with everything that is due. After a failure the rest waits for the next round, which
// begins with it: the request that failed comes last.
func (h *Holder) round(ctx context.Context) error {
	if time.Since(h.tidied) > tidy {
		if err := h.exec(ctx, forget); err != nil {
			return err
		}
		h.tidied = time.Now()
	}
	for ctx.Err() == nil {
		var found row
		var more bool
		err := h.parts.Database.Read(ctx, func(tx pgx.Tx) (err error) {
			found, more, err = find(ctx, tx, due)
			return err
		})
		if err != nil || !more {
			return err
		}
		more, err = h.goOn(ctx, found)
		if err != nil {
			return errors.Join(err, h.postpone(ctx, found, err))
		}
		if !more {
			return nil
		}
	}
	return nil
}

// goOn takes a request one step further. It reports false when another instance of the unit does so.
func (h *Holder) goOn(ctx context.Context, found row) (bool, error) {
	ctx, cancel := account(ctx)
	defer cancel()
	if found.state == answered {
		return true, h.tell(ctx, found)
	}
	if found.Kind == Erasure {
		kept, err := h.holds.Keep(ctx, found.Subject)
		if err != nil {
			return false, err
		}
		if kept && found.repeats != nil {
			return true, h.keepLonger(ctx, found)
		}
		if kept {
			return true, h.confirm(ctx, found, confirmation{Result: resultRefused}, held)
		}
	}
	stepped, mine, err := h.step(ctx, found.Request)
	if err != nil || !mine || stepped.state == waiting {
		return mine, err
	}
	return true, h.tell(ctx, stepped)
}

// tell confirms what the component has done. A repetition that has found nothing changes nothing, so K17 does not
// hear of it.
func (h *Holder) tell(ctx context.Context, done row) error {
	if done.repeats != nil && done.said.Result == resultNothingHeld {
		return h.exec(ctx, reach, string(done.Request), done.asked, string(confirmed))
	}
	return h.confirm(ctx, done, done.said, confirmed)
}

// step has the component do its part, or some of it, in one transaction with what becomes of the
// request.
func (h *Holder) step(ctx context.Context, request wire.ID) (stepped row, mine bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, stepTime)
	defer cancel()
	err = h.parts.Database.Write(ctx, func(tx pgx.Tx) error {
		var err error
		if stepped, mine, err = find(ctx, tx, lock, string(request)); err != nil || !mine {
			return err
		}
		duty, err := h.duties.of(stepped.Kind)
		if err != nil {
			return err
		}
		answer, err := duty(ctx, tx, stepped.Task)
		if err != nil {
			return err
		}
		if stepped, err = stepped.after(answer, h.export); err != nil {
			return err
		}
		then := time.Now()
		if answer.then.After(then) {
			then = answer.then
		}
		return stepped.keep(ctx, tx, then)
	})
	return stepped, mine, err
}

// confirm tells K17 a result. The state after it counts only if K17 has not asked again meanwhile.
func (h *Holder) confirm(ctx context.Context, found row, said confirmation, then state) error {
	said.Round = found.round
	if found.repeats != nil {
		said.Repeated = wire.At(*found.repeats)
	}
	path := map[string]string{"request": string(found.Request)}
	_, err := h.parts.Calls.Call(ctx, "confirm", client.Input{Path: path, Body: said}, nil)
	if received, refused := client.Received(err); refused && received.Class == problem.Conflict {
		// K17 has a final result, a new round is on its way, or the request has ended. There is nothing to
		// add to this one.
		h.base.Log.Warn("confirmation not needed any more", "id", string(found.Request), "code", received.Code)
		then, err = confirmed, nil
	} else if err == nil {
		h.learned.Add(1, string(found.Kind), string(said.Result))
	}
	if err != nil {
		return err
	}
	return h.exec(ctx, reach, string(found.Request), found.asked, string(then))
}

// postpone lets a request wait after a failure.
func (h *Holder) postpone(ctx context.Context, found row, reason error) error {
	if !found.failed && ctx.Err() == nil {
		h.base.Log.Warn("data request waits", "id", string(found.Request), "kind", string(found.Kind), "error", reason)
	}
	return h.exec(ctx, delay, string(found.Request), pause.Seconds())
}

// exec runs one statement in a transaction of its own.
func (h *Holder) exec(ctx context.Context, statement string, arguments ...any) error {
	return h.parts.Database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, statement, arguments...)
		return err
	})
}

// look measures what K17 still waits for, and keeps for the health report whether something fails. The
// reason is that of the last round.
func (h *Holder) look(ctx context.Context, reason error) {
	var found backlog
	err := h.parts.Database.Read(ctx, func(tx pgx.Tx) error { return found.read(ctx, tx) })
	if err == nil {
		for _, each := range open {
			h.waits.Set(float64(found.waits[each]), string(each))
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reason = cmp.Or(reason, h.reason)
	switch {
	case err != nil:
		h.fault = err
	case found.failed == 0:
		h.fault, h.reason = nil, nil
	default:
		h.fault = fmt.Errorf("%d wait since %s: %w",
			found.failed, found.since.UTC().Format(time.RFC3339), cmp.Or(h.reason, errEarlier))
	}
}
