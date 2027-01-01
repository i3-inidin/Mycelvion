// A restore in which the evidence chain has lost entries too: databases and log come from the same backup, and
// only checkpoints that were kept outside show what is missing (K13 LLD 6.1; docs/operations/restore.md, step 7).

package checks

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	// signer is the unit that signs the checkpoints, and chainUnit the one that has the evidence chain.
	signer, chainUnit = "k13-checkpoint", "k13"
	// stamping bounds how long it may take until a time stamp is newer than something: its configuration here
	// says every 5 minutes.
	stamping = 7 * time.Minute
	// permitted is how long the permission for a new epoch lasts.
	permitted = time.Hour
	// losing is what K13 says when the log does not have what was signed.
	losing = "the last checkpoint is about"
	// cause is why the entries are lost, in the words of the first entry of the epoch.
	cause = "backup_restore"
)

// checkpoint is a signed one as it was answered, and the part of it that the check reads.
type checkpoint struct {
	Epoch int64 `json:"epoch"`
	Size  int64 `json:"size"`
	// answer is what somebody keeps outside of the installation, unchanged.
	answer jsontext.Value
}

// head says how far the evidence chain is and whether it takes entries.
type head struct {
	Acceptor string `json:"acceptor"`
	Log      string `json:"log"`
	Epoch    int64  `json:"epoch"`
	Size     int64  `json:"size"`
}

// beginning are the fields of the first entry of an epoch after a loss.
type beginning struct {
	Epoch     int64  `json:"epoch"`
	From      int64  `json:"lost_from"`
	To        int64  `json:"lost_to"`
	Witnessed int64  `json:"last_witnessed_checkpoint"`
	Restored  int64  `json:"restored_size"`
	Reason    string `json:"reason"`
}

// lost puts back the databases and the log from the same backup. Everything after it is gone, and the platform
// may not go on before two people have confirmed that.
func (r *restoring) lost(ctx context.Context) error {
	var (
		before  int64
		watched []*series
	)
	return inOrder(ctx,
		step{"what is kept outside", func(ctx context.Context) (err error) {
			r.known, err = r.keptOutside(ctx)
			return err
		}},
		step{"the state before", func(ctx context.Context) (err error) {
			if before, err = r.ledger(ctx); err != nil {
				return err
			}
			watched, err = r.probes(ctx)
			return err
		}},
		step{"put databases and log back", func(ctx context.Context) error { return r.putBack(ctx, true) }},
		step{"name the checkpoints from outside", func(context.Context) error {
			answers := make([]jsontext.Value, len(r.known))
			for index := range r.known {
				answers[index] = r.known[index].answer
			}
			return r.stand.Configure(signer, "known_checkpoints", answers)
		}},
		// Somebody asks K10 meanwhile with a token from before, and others sign in.
		step{"begin a new epoch", func(ctx context.Context) error {
			watched = []*series{watched[0], watched[2]}
			return r.quietly(ctx, watched, r.anew)
		}},
		step{"whether anybody got an answer without evidence", func(ctx context.Context) error {
			return errors.Join(r.silent(watched[0]), r.proven(ctx, watched[0]), r.proven(ctx, watched[1]))
		}},
		step{"what is left", func(ctx context.Context) error { return r.settled(ctx, before) }},
	)
}

// quietly does something while the probes go on.
func (r *restoring) quietly(ctx context.Context, watched []*series, do func(ctx context.Context) error) error {
	end, stop := context.WithCancel(ctx)
	var group sync.WaitGroup
	for _, each := range watched {
		group.Go(func() { each.keep(end, ctx) })
	}
	err := do(ctx)
	stop()
	group.Wait()
	return err
}

// anew lets the trust kernel find that entries are lost, permits a new epoch, starts all others, and lets two
// people confirm it.
func (r *restoring) anew(ctx context.Context) error {
	next := r.known[0].Epoch + 1
	return inOrder(ctx,
		step{"start the trust kernel", func(ctx context.Context) error { return r.start(ctx, true) }},
		step{"K13 finds the loss", func(ctx context.Context) error {
			return until(ctx, arriving, func() error {
				if fault := r.stand.Fault(ctx, chainUnit); fault == nil || !strings.Contains(fault.Error(), losing) {
					return errors.Join(errors.New("K13 does not say that entries are lost"), fault)
				}
				return nil
			})
		}},
		step{"permit a new epoch", func(ctx context.Context) error {
			return r.stand.Set(ctx, chainUnit, map[string]string{
				"NEW_EPOCH": strconv.FormatInt(next, 10), "NEW_EPOCH_REASON": cause,
				"NEW_EPOCH_UNTIL": time.Now().Add(permitted).UTC().Format(time.RFC3339),
			})
		}},
		step{"K13 waits for two people", func(ctx context.Context) error {
			return until(ctx, arriving, func() error {
				now, err := r.head(ctx)
				if err == nil && (now.Epoch != next || now.Log != "ready" || now.Acceptor != "halted") {
					err = fmt.Errorf("no epoch waits for two people: %+v", now)
				}
				return err
			})
		}},
		step{"what the new epoch says", r.began},
		step{"start all others", func(ctx context.Context) error { return r.start(ctx, false) }},
		step{"release the halt", r.reopen},
	)
}

// settled looks at what is left of the changes, takes the permission back, and makes a new backup.
func (r *restoring) settled(ctx context.Context, ledger int64) error {
	return inOrder(ctx,
		step{"the epoch of the action tokens", func(ctx context.Context) error {
			after, err := r.ledger(ctx)
			if err == nil && after <= ledger {
				err = fmt.Errorf("K19 goes on with the epoch %d, so action tokens from before count", after)
			}
			return err
		}},
		step{"what people do again", func(ctx context.Context) error {
			return r.judge(ctx, "databases and log", func(afterBackup) bool { return false })
		}},
		// K18 and the chain are from the same backup and fit together, so K18 cannot know that something is lost.
		// It only must not give the same places again.
		step{"another chain of the journal of K18", r.renamed},
		step{"the new epoch has it", func(ctx context.Context) error { return r.takenOver(ctx, r.used) }},
		step{"take the permission back", func(ctx context.Context) error {
			return r.stand.Set(ctx, chainUnit, map[string]string{
				"NEW_EPOCH": "", "NEW_EPOCH_REASON": "", "NEW_EPOCH_UNTIL": "",
			})
		}},
		step{"go on without it", func(ctx context.Context) error {
			return errors.Join(r.stand.Ready(ctx), r.released(ctx))
		}},
		step{"a new backup", r.stand.Backup},
	)
}

// silent checks that nobody got an answer before two people had released the halt.
func (r *restoring) silent(of *series) error {
	for _, each := range of.outcomes {
		if each.err == nil && each.began.Before(r.releasing) {
			return fmt.Errorf("K10 answers %s before the release", rounded(r.releasing.Sub(each.began)))
		}
	}
	return nil
}

// keptOutside returns what an operator has fetched: the last checkpoint, and the last one with a time stamp if
// that is another one. Both must know entries that the backup does not have.
func (r *restoring) keptOutside(ctx context.Context) ([]checkpoint, error) {
	var last, stamped checkpoint
	err := until(ctx, stamping, func() (err error) {
		if last, err = r.latest(ctx, url.Values{}); err != nil {
			return err
		}
		if stamped, err = r.latest(ctx, url.Values{"stamped": {"true"}}); err != nil {
			return err
		}
		if stamped.Size <= r.copied.Size || stamped.Epoch != r.copied.Epoch {
			return fmt.Errorf("the last time stamp is about %d entries, and the backup has up to %d",
				stamped.Size, r.copied.Size)
		}
		return nil
	})
	if err != nil || last.Size == stamped.Size {
		return []checkpoint{stamped}, err
	}
	return []checkpoint{last, stamped}, nil
}

// latest returns the last checkpoint of those that a query is about.
func (c callers) latest(ctx context.Context, query url.Values) (checkpoint, error) {
	var found checkpoint
	err := c.asks(ctx, checkpointContract, "latestCheckpoint", client.Input{Query: query}, &found.answer)
	if err != nil {
		return checkpoint{}, err
	}
	err = json.Unmarshal(found.answer, &found)
	return found, err
}

// head returns how far the evidence chain is.
func (c callers) head(ctx context.Context) (now head, err error) {
	err = c.asks(ctx, evidenceContract, "health", client.Input{}, &now)
	return now, err
}

// asks lets K15 ask K13 something that every component may ask.
func (c callers) asks(ctx context.Context, contract, operation string, input client.Input, answer any) error {
	calls, err := c.client(ctx, "k15", contract, nil)
	if err != nil {
		return err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	_, err = calls.Call(ctx, operation, input, answer)
	return err
}

// began checks what the first entry of the new epoch says about the loss.
func (r *restoring) began(ctx context.Context) error {
	last, stamped := r.known[0], r.known[len(r.known)-1]
	first, err := r.beginningOf(ctx, last.Epoch+1)
	if err != nil {
		return err
	}
	r.loss = first
	return first.fits(last, stamped, r.copied.Size)
}

// beginningOf returns what the first entry of an epoch after a loss says.
func (c callers) beginningOf(ctx context.Context, epoch int64) (beginning, error) {
	var first struct {
		Type   string    `json:"type"`
		Fields beginning `json:"fields"`
	}
	err := c.asks(ctx, evidenceContract, "getEntry", client.Input{
		Path: map[string]string{"sequence": "0"}, Query: url.Values{"epoch": {strconv.FormatInt(epoch, 10)}},
	}, &first)
	if err == nil && first.Type != "system.restore" {
		err = fmt.Errorf("it is a %s", first.Type)
	}
	if err != nil {
		return beginning{}, fmt.Errorf("the first entry of epoch %d: %w", epoch, err)
	}
	return first.Fields, nil
}

// fits compares what an epoch says about a loss with the checkpoints from outside and with the backup, which has
// at most a certain number of entries.
func (b beginning) fits(last, stamped checkpoint, copied int64) error {
	var faults []error
	for _, each := range []struct {
		what  string
		right bool
	}{
		{"its number", b.Epoch == last.Epoch+1},
		{"the first lost entry", b.From == b.Restored && b.Restored <= copied},
		{"the last lost entry", b.To >= last.Size-1},
		{"the last checkpoint with a time stamp", b.Witnessed == stamped.Size},
		{"the reason", b.Reason == cause},
	} {
		if !each.right {
			faults = append(faults, errors.New(each.what))
		}
	}
	if err := errors.Join(faults...); err != nil {
		return fmt.Errorf("the new epoch says something wrong about the loss, %+v: %w", b, err)
	}
	return nil
}
