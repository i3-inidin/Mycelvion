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

// run works on the requests until the unit ends. It begins when K17 has said what the database lacks: a request that
// came back with a backup can be one that the component had confirmed.
func (h *Holder) run(ctx context.Context) error {
	for ctx.Err() == nil {
		var err error
		if h.lost.answered() {
			err = h.round(ctx)
		}
		if ctx.Err() == nil {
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
	if found.state == answered || found.state == repeated {
		return true, h.confirm(ctx, found, found.said, confirmed)
	}
	wanted, err := h.wanted(ctx, found.Request)
	if err != nil {
		return false, err
	}
	if !wanted {
		h.base.Log.Warn("a request that was refused is dropped", "id", string(found.Request))
		return true, h.exec(ctx, drop, string(found.Request))
	}
	if found.Kind == Erasure {
		kept, err := h.holds.Keep(ctx, found.Subject)
		if err != nil {
			return false, err
		}
		if kept && found.state == repeating {
			return true, h.keepLonger(ctx, found)
		}
		if kept {
			return true, h.confirm(ctx, found, confirmation{Result: resultRefused}, held)
		}
	}
	stepped, mine, err := h.step(ctx, found.Request)
	if err != nil || !mine || stepped.state != answered && stepped.state != repeated {
		return mine, err
	}
	return true, h.confirm(ctx, stepped, stepped.said, confirmed)
}

// wanted asks K17 whether the component may still act on a request. The database can have come back from a backup
// with a request that the controller has refused since, and the event of the refusal does not come again.
func (h *Holder) wanted(ctx context.Context, request wire.ID) (bool, error) {
	var found struct {
		Wanted bool `json:"wanted"`
	}
	path := map[string]string{"request": string(request)}
	_, err := h.parts.Calls.Call(ctx, "checkRequest", client.Input{Path: path}, &found)
	return found.Wanted, err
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
		return stepped.keep(ctx, tx, max(time.Until(answer.then), 0))
	})
	return stepped, mine, err
}

// confirm tells K17 a result. The state after it counts only if K17 has not asked again meanwhile.
func (h *Holder) confirm(ctx context.Context, found row, said confirmation, then state) error {
	taken, err := h.tell(ctx, found, said)
	if err != nil {
		return err
	}
	// Without a legal hold the data is gone, whatever K17 thinks. With one it is still here, and K17 has to ask
	// again, or to name the erasure.
	if !taken && said.Result != resultRefused {
		then = confirmed
	}
	return h.exec(ctx, reach, string(found.Request), found.asked, string(then))
}

// tell sends K17 a result, and says whether K17 has taken it. It does not when it has a final one, when a new
// round is on its way, or when the request has ended.
func (h *Holder) tell(ctx context.Context, found row, said confirmation) (taken bool, err error) {
	said.Round = found.round
	if found.repeats != nil {
		said.Repeated = wire.At(*found.repeats)
	}
	path := map[string]string{"request": string(found.Request)}
	_, err = h.parts.Calls.Call(ctx, "confirm", client.Input{Path: path, Body: said}, nil)
	if received, refused := client.Received(err); refused && received.Class == problem.Conflict {
		h.base.Log.Warn("confirmation not needed any more", "id", string(found.Request), "code", received.Code)
		return false, nil
	}
	if err == nil {
		h.learned.Add(1, string(found.Kind), string(said.Result))
	}
	return err == nil, err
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
