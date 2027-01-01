// The restore of an installation from a backup, step by step as an operator does it (docs/operations/restore.md;
// ADR-0032, E0-7).

package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

// arriving bounds how long it may take after the start of the trust kernel until people can sign in.
const arriving = 3 * time.Minute

// taking bounds how long the platform may refuse the release although two people have signed in. A unit can still miss
// what it has from another one that started after it.
const taking = time.Minute

// kernel are the units that start first after a restore, because the others need them (K18 LLD 6.2).
var kernel = []string{"k18", "k13", "k13-checkpoint", "k02", "k02-directory", "k02-reconciler", "k03"}

// erasures is the unit that knows who was erased. It starts before the others, which ask it at their start (K17
// LLD 3.6).
const erasures = "k17"

// restoring is an installation of which there is a backup.
type restoring struct {
	callers
	// changes happened after the backup.
	changes []afterBackup
	// copied is how far the evidence chain was right after the backup, which has no more than that.
	copied head
	// known are the checkpoints that somebody has kept outside, the last one first.
	known []checkpoint
	// used is the last use of a key that the check knows of, as the journal of K18 has it.
	used journalEntry
	// halt is the one that two people have ordered for the restore.
	halt wire.ID
	// started is when the last units were started again, releasing when two people began to release the halt, and
	// loss what the evidence chain says about the entries that it does not have any more.
	started, releasing time.Time
	loss               beginning
	table              strings.Builder
}

// Restore makes a backup, lets people change something, and puts the backup back two times. First only the
// databases, while the evidence chain is whole, so the platform has to repeat what people have done. Then the
// log as well, so nobody knows any more what they have done.
func Restore(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	r := &restoring{callers: callers{stand: stand, units: units, single: true}}
	if err := errors.Join(stand.Whole(ctx), r.released(ctx)); err != nil {
		return fmt.Errorf("the platform is not ready before: %w", err)
	}
	fmt.Fprintln(&r.table, "Nobody could use an action token here, because nothing in the stand gets one yet.")
	fmt.Fprintln(&r.table)
	r.table.WriteString("| Put back | What had happened after the backup | Afterwards |\n|---|---|---|\n")
	err := blamesCaller(r.run(ctx))
	fmt.Print(r.table.String())
	return errors.Join(err, summed("What is left after a restore", r.table.String()))
}

// step is one of those of a restore, in the words of a report.
type step struct {
	what string
	do   func(ctx context.Context) error
}

// inOrder takes one step after the other. The first one that fails ends it: what would come later says nothing
// about an installation that is only half restored.
func inOrder(ctx context.Context, steps ...step) error {
	for index, each := range steps {
		if err := each.do(ctx); err != nil {
			return fmt.Errorf("%s: %w\n(%d of these %d steps were not tried after it)", each.what, err,
				len(steps)-index-1, len(steps))
		}
	}
	return nil
}

// blamesCaller says whose error it is when no unit has answered with it. The stand calls as one component after
// another, and what goes wrong on its own side has the code of that component. Nobody is to look for the fault there.
func blamesCaller(err error) error {
	var declared *client.Declared
	_, answered := client.Received(err)
	own, isOwn := problem.As(err)
	if answered || !isOwn || errors.As(err, &declared) {
		return err
	}
	caller, _, _ := strings.Cut(own.Code, ".")
	return fmt.Errorf("%w\n(%s is an error of the stand, which has called as %s; no unit has answered with it)",
		err, own.Code, strings.ToUpper(caller))
}

// run goes through the whole check. If it breaks off, no other check of this installation runs any more.
func (r *restoring) run(ctx context.Context) error {
	finished, err := r.stand.Unfinished("a restore")
	if err != nil {
		return err
	}
	return inOrder(ctx,
		step{"what is in the backup", func(ctx context.Context) (err error) {
			r.changes, err = r.callers.changes(ctx)
			return err
		}},
		step{"the backup", r.stand.Backup},
		step{"how far the evidence chain is", func(ctx context.Context) (err error) {
			r.copied, err = r.head(ctx)
			return err
		}},
		step{"what happens after the backup", r.happen},
		step{"only the databases are put back", r.whole},
		step{"databases and log are put back", r.lost},
		step{"the state at the end", r.stand.Whole},
		step{"the end", func(context.Context) error { return finished() }},
	)
}

// happen lets everything happen that a restore must not undo.
func (r *restoring) happen(ctx context.Context) error {
	for _, each := range r.changes {
		if err := each.do(ctx); err != nil {
			return fmt.Errorf("%s: %w", each.name, err)
		}
		if err := isDone(each.done(ctx)); err != nil {
			return fmt.Errorf("%s: %w", each.name, err)
		}
	}
	return nil
}

// whole puts back the databases, while the evidence chain has everything.
func (r *restoring) whole(ctx context.Context) error {
	var before int64
	return inOrder(ctx,
		step{"the epoch of the action tokens", func(ctx context.Context) (err error) {
			before, err = r.ledger(ctx)
			return err
		}},
		step{"the journal of K18", r.usesKey},
		step{"put the databases back", func(ctx context.Context) error { return r.putBack(ctx, false) }},
		step{"start the trust kernel", func(ctx context.Context) error { return r.start(ctx, true) }},
		step{"start all others", func(ctx context.Context) error { return r.start(ctx, false) }},
		step{"what is locked before the release", r.locked},
		step{"release the halt", r.reopen},
		step{"what K18 says about its journal", r.admitted},
		// Nobody in the stand gets an action token yet. Without one nothing is missing in the ledger, so K19 may
		// go on with its epoch, but never with an older one.
		step{"the epoch of the action tokens afterwards", func(ctx context.Context) error {
			after, err := r.ledger(ctx)
			if err == nil && after < before {
				err = fmt.Errorf("K19 goes on with the epoch %d and had %d before", after, before)
			}
			return err
		}},
		step{"what is left", func(ctx context.Context) error {
			return r.judge(ctx, "the databases", func(each afterBackup) bool { return each.repeated })
		}},
	)
}

// putBack lets two people halt the installation, ends every unit that works with a database, and puts the backup
// back.
func (r *restoring) putBack(ctx context.Context, withLog bool) error {
	who, err := r.officers(ctx)
	if err != nil {
		return err
	}
	if r.halt, err = who.halt(ctx); err != nil {
		return err
	}
	if err := r.stand.Pause(ctx, append(r.keepers(true), r.keepers(false)...)); err != nil {
		return err
	}
	return r.stand.PutBack(ctx, withLog)
}

// start starts the units that work with a database: those of the trust kernel, or all others.
func (r *restoring) start(ctx context.Context, first bool) error {
	units := r.keepers(first)
	if at := slices.IndexFunc(units, knowsErasures); at >= 0 {
		if err := r.stand.Resume(ctx, units[at:at+1]); err != nil {
			return err
		}
	}
	r.started = time.Now()
	return r.stand.Resume(ctx, slices.DeleteFunc(units, knowsErasures))
}

// knowsErasures reports whether a unit is the one that others ask what they have to erase again.
func knowsErasures(unit installation.Unit) bool { return unit.Workload == erasures }

// keepers returns the units that work with a database: those that start first, or all others.
func (r *restoring) keepers(first bool) []installation.Unit {
	var found []installation.Unit
	for _, unit := range r.units.Units {
		if unit.Keeper != "" && slices.Contains(kernel, unit.Workload) == first {
			found = append(found, unit)
		}
	}
	return found
}

// reopen lets two people release the installation. They sign in anew, because their sessions are lost. Before
// that nobody sees anything, nor can anybody change anything, whatever the databases have.
func (r *restoring) reopen(ctx context.Context) error {
	var who *officers
	err := until(ctx, arriving, func() (err error) {
		who, err = r.officers(ctx)
		return err
	})
	if err != nil {
		return fmt.Errorf("two people sign in before the release: %w", err)
	}
	for _, each := range r.changes {
		if !each.repeated || each.locked != nil {
			continue // K02 and the keys of K13 have to work during a halt.
		}
		if _, err := each.done(ctx); err == nil || !proper(err, false) {
			return fmt.Errorf("before the release somebody can see whether %s: %w", each.name,
				errors.Join(err, errors.New("the unit does not say that it halts")))
		}
	}
	who.waits = taking
	r.releasing = time.Now()
	if err := who.release(ctx, r.halt, nil); err != nil {
		return err
	}
	fmt.Printf("the platform takes the release %s after the last units were started and %s after somebody first asks "+
		"for it (limit %s)\n", rounded(who.taken.Sub(r.started)), rounded(who.taken.Sub(r.releasing)), rounded(taking))
	return r.stand.Ready(ctx)
}

// locked checks what a unit has to close although it goes on during the halt.
func (r *restoring) locked(ctx context.Context) error {
	for _, each := range r.changes {
		if each.locked == nil {
			continue
		}
		if err := each.locked(ctx); err != nil {
			return fmt.Errorf("%s: %w", each.name, err)
		}
	}
	return nil
}

// judge looks at what is left of the changes as soon as every unit is ready. Those that are to be left must be.
// The others must be gone, because the document says so, and people do them again.
func (r *restoring) judge(ctx context.Context, back string, stays func(afterBackup) bool) error {
	var faults []error
	for _, each := range r.changes {
		var (
			done, err = each.done(ctx)
			state     = "The platform has repeated it"
		)
		switch {
		case err != nil:
			state = "Nobody knows: " + reason(err)
		case each.atSource && !stays(each):
			state = "The source repeats it"
			err = until(ctx, learning, func() error { return isDone(each.done(ctx)) })
		case done != stays(each) && done:
			err, state = errors.New("it is in effect, although nothing repeats it"), "In effect"
		case done != stays(each):
			err, state = errors.New("it is undone, although the evidence chain has it"), "**Undone**"
		case !done:
			state = "Undone, so people do it again"
			err = errors.Join(each.do(ctx), isDone(each.done(ctx)))
		}
		fmt.Fprintf(&r.table, "| %s | %s | %s |\n", back, each.name, state)
		if err != nil {
			faults = append(faults, fmt.Errorf("%s: %w", each.name, err))
		}
	}
	return errors.Join(faults...)
}
