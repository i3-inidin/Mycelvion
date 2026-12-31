// One running instance: it follows what the instances have agreed on, and asks the others when somebody
// puts a version into force.

package rollout

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// Parts are what an instance works with. All of them are needed.
type Parts struct {
	Store   Store
	Proofs  Proofs
	Checker *lifecycle.Checker
	// Book is empty at first.
	Book *Book
	// Notice hears of a failure when it begins or becomes another one, and nil when it is over.
	Notice func(err error)
}

// Instance is this instance of the unit. It implements lifecycle.Instances.
type Instance struct {
	Parts

	id string
	// generation is that of the rules in the book, prepared the running preparation if it has loaded it.
	generation int64
	prepared   string
	// compared is when it last began to compare the store with the evidence chain.
	compared time.Time
	// told is the last failure that somebody has heard of.
	told  string
	ended chan struct{}
}

// NewInstance returns an instance that nobody knows yet.
func NewInstance(parts Parts) *Instance {
	return &Instance{Parts: parts, id: string(wire.NewID()), generation: none, ended: make(chan struct{})}
}

// ID names the instance, e.g. in the error of an activation that waits for it.
func (i *Instance) ID() string {
	return i.id
}

// Start loads the rules in force and joins the others. An area whose rules are not proven halts and hinders
// nobody. An instance that does not know that yet, or that cannot read proven rules, does not join: nobody has
// to wait for it, and an old release goes on when a new one does not understand the rules of an area.
func (i *Instance) Start(ctx context.Context) error {
	if err := i.load(ctx); err != nil {
		return err
	}
	if i.generation == none {
		return i.Book.Failures()
	}
	_, err := i.look(ctx)
	return err
}

// Run keeps the rules current until the unit ends.
func (i *Instance) Run(ctx context.Context) error {
	defer close(i.ended)
	pause := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
		var err error
		if pause, err = i.look(ctx); ctx.Err() == nil {
			i.tell(errors.Join(err, i.Book.Uncompared(), i.Book.Failures()))
		}
	}
}

// Leave tells the others not to wait for this instance any more. It is the last thing an instance does,
// and only the questions it has already received are still decided.
func (i *Instance) Leave(ctx context.Context) error {
	select {
	case <-i.ended:
		i.Book.limit(time.Now().Add(brief))
		return i.Store.Leave(ctx, i.id)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Prepare implements lifecycle.Instances. This instance is one of those it waits for.
func (i *Instance) Prepare(ctx context.Context, set string, number int) (string, error) {
	wanted := Preparation{ID: string(wire.NewID()), Set: set, Number: number}
	if err := i.Store.Begin(ctx, wanted); err != nil {
		return "", err
	}
	if err := i.wait(ctx, wanted.ID); err != nil {
		return "", errors.Join(err, i.Release(ctx, wanted.ID))
	}
	return wanted.ID, nil
}

// Confirm implements lifecycle.Instances.
func (i *Instance) Confirm(ctx context.Context, preparation string) error {
	missing, err := i.Store.Missing(ctx, preparation)
	if err == nil && len(missing) > 0 {
		err = fmt.Errorf("%w: %s", lifecycle.ErrInstances, strings.Join(missing, ", "))
	}
	return err
}

// Release implements lifecycle.Instances. When it fails, the preparation ends by itself after its Life.
func (i *Instance) Release(ctx context.Context, preparation string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	return i.Store.End(ctx, preparation)
}

// Settle implements lifecycle.Instances. All instances had prepared the version, so one that does not
// say in time that it has taken it over has stopped by itself.
func (i *Instance) Settle(ctx context.Context) {
	for end := time.Now().Add(brief); time.Now().Before(end); {
		if behind, err := i.Store.Behind(ctx); err == nil && !behind {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(rush):
		}
	}
}

// wait returns when every instance has loaded a version, or when this takes too long.
func (i *Instance) wait(ctx context.Context, preparation string) error {
	for end := time.Now().Add(patience); ; {
		err := i.Confirm(ctx, preparation)
		if !errors.Is(err, lifecycle.ErrInstances) || !time.Now().Before(end) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rush):
		}
	}
}

// look meets the others and does what the plan asks for. It returns how long the next look can wait.
func (i *Instance) look(ctx context.Context) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	asked, stood := time.Now(), Standing{Instance: i.id, Generation: i.generation, Prepared: i.prepared}
	if stood.Prepared != "" {
		// With this report the rules can change, also when its answer never arrives.
		i.Book.limit(asked.Add(brief))
	}
	plan, err := i.Store.Meet(ctx, stood)
	if err != nil {
		return beat, err
	}
	wanted, until := plan.Preparation, asked.Add(brief)
	if wanted.ID == "" || wanted.ID != i.prepared {
		i.prepared, until = "", asked.Add(alone)
	}
	i.follow(ctx, plan.Generation, until)
	if wanted.ID != i.prepared {
		err = i.try(ctx, wanted)
	}
	pause := beat
	switch {
	case i.generation != stood.Generation || i.prepared != "" && i.prepared != stood.Prepared:
		pause = 0 // The others wait to hear this.
	case wanted.ID != "":
		pause = rush
	}
	return pause, err
}

// follow lets the rules in the book count until then, after it has loaded those of another generation. From
// time to time it loads the same ones again, only to compare them with the evidence chain: when nobody knows
// the result, the rules from the last time go on, and they already do so while it waits for K13 or K18.
func (i *Instance) follow(ctx context.Context, generation int64, until time.Time) {
	if generation != i.generation {
		if err := i.load(ctx); err != nil {
			i.Book.fallBehind(err)
			return
		}
		i.Book.confirm(until)
		return
	}
	i.Book.confirm(until)
	if i.isDue() {
		_ = i.load(ctx) // The book has noted the failure.
	}
}

// isDue reports whether the store has to be compared with the evidence chain again. An instance that is prepared
// leaves that for later, because it can take longer than its rules count then. But a preparation ends within its
// Life. One that lasts longer in the store must not keep anybody from comparing.
func (i *Instance) isDue() bool {
	age := time.Since(i.compared)
	return age >= patrol+Life || i.prepared == "" && age >= patrol
}

// load takes over the rules in force, as far as the evidence chain knows them and K03 has signed them. An area
// where that is not so halts, on every instance in the same way, and the others go on. So does an area whose
// rules this instance cannot read, or about which it has no answer; then it counts as behind and tries again
// until it has all of them.
func (i *Instance) load(ctx context.Context) error {
	i.compared = time.Now()
	var versions []lifecycle.Version
	var generation int64
	disputed, err := i.Proofs.Compare(ctx, func(ctx context.Context) ([]lifecycle.Version, error) {
		var err error
		versions, generation, err = i.Store.InForce(ctx)
		return versions, err
	})
	i.Book.miss(err)
	if err != nil {
		return err
	}
	i.generation = none
	read := func(area []lifecycle.Version) page {
		sets, err := i.Checker.With(area)
		if err != nil {
			return page{failure: err}
		}
		var overruled []error
		for _, version := range area {
			overruled = append(overruled, i.Checker.Overruled(version))
		}
		return page{sets: sets, overruled: errors.Join(overruled...)}
	}
	if i.Book.fill(versions, disputed, read) {
		i.generation = generation
	}
	return nil
}

// try loads a version beside the rules in force, only to see that it can. A set that contradicts the evidence
// chain does not hinder it, because its area has to be put right one set after the other.
func (i *Instance) try(ctx context.Context, wanted Preparation) error {
	version, err := i.Store.Find(ctx, wanted.Set, wanted.Number)
	if err != nil {
		return err
	}
	if version == nil {
		return fmt.Errorf("version %d of %s is not in the store", wanted.Number, wanted.Set)
	}
	others, _, err := i.Proofs.Proven(ctx, version.Area, i.Store.Active)
	if err != nil {
		return err
	}
	if _, err := i.Checker.With(lifecycle.Replace(others, *version)); err != nil {
		return err
	}
	i.prepared = wanted.ID
	return nil
}

// tell passes on a failure when it is not the one from the last look.
func (i *Instance) tell(err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	if text != i.told {
		i.told = text
		i.Notice(err)
	}
}
