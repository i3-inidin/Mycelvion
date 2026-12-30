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
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// Instance is this instance of the unit. It implements lifecycle.Instances.
type Instance struct {
	store   Store
	checker *lifecycle.Checker
	signer  lifecycle.Signer
	book    *Book
	notice  func(err error)

	id string
	// generation is that of the rules in the book, prepared the running preparation if it has loaded it.
	generation int64
	prepared   string
	// told is the last failure that somebody has heard of.
	told  string
	ended chan struct{}
}

// NewInstance returns an instance with an empty book. The notice hears of a failure when it begins or
// becomes another one, and nil when it is over.
func NewInstance(
	store Store, checker *lifecycle.Checker, signer lifecycle.Signer, book *Book, notice func(err error),
) *Instance {
	return &Instance{
		store: store, checker: checker, signer: signer, book: book, notice: notice,
		id: string(wire.NewID()), generation: -1, ended: make(chan struct{}),
	}
}

// ID names the instance, e.g. in the error of an activation that waits for it.
func (i *Instance) ID() string {
	return i.id
}

// Start loads the rules in force and joins the others. An instance that cannot load all of them does
// not join: nobody has to wait for it, and an old release goes on when a new one does not understand
// the rules of an area.
func (i *Instance) Start(ctx context.Context) error {
	if err := i.load(ctx, time.Now().Add(alone)); err != nil {
		return err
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
			i.tell(err)
		}
	}
}

// Leave tells the others not to wait for this instance any more. It is the last thing an instance does,
// and only the questions it has already received are still decided.
func (i *Instance) Leave(ctx context.Context) error {
	select {
	case <-i.ended:
		i.book.limit(time.Now().Add(brief))
		return i.store.Leave(ctx, i.id)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Prepare implements lifecycle.Instances. This instance is one of those it waits for.
func (i *Instance) Prepare(ctx context.Context, set string, number int) (string, error) {
	wanted := Preparation{ID: string(wire.NewID()), Set: set, Number: number}
	if err := i.store.Begin(ctx, wanted); err != nil {
		return "", err
	}
	if err := i.wait(ctx, wanted.ID); err != nil {
		return "", errors.Join(err, i.Release(ctx, wanted.ID))
	}
	return wanted.ID, nil
}

// Confirm implements lifecycle.Instances.
func (i *Instance) Confirm(ctx context.Context, preparation string) error {
	missing, err := i.store.Missing(ctx, preparation)
	if err == nil && len(missing) > 0 {
		err = fmt.Errorf("%w: %s", lifecycle.ErrInstances, strings.Join(missing, ", "))
	}
	return err
}

// Release implements lifecycle.Instances. When it fails, the preparation ends by itself after its Life.
func (i *Instance) Release(ctx context.Context, preparation string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	return i.store.End(ctx, preparation)
}

// Settle implements lifecycle.Instances. All instances had prepared the version, so one that does not
// say in time that it has taken it over has stopped by itself.
func (i *Instance) Settle(ctx context.Context) {
	for end := time.Now().Add(brief); time.Now().Before(end); {
		if behind, err := i.store.Behind(ctx); err == nil && !behind {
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
		i.book.limit(asked.Add(brief))
	}
	plan, err := i.store.Meet(ctx, stood)
	if err != nil {
		return beat, err
	}
	wanted, until := plan.Preparation, asked.Add(brief)
	if wanted.ID == "" || wanted.ID != i.prepared {
		i.prepared, until = "", asked.Add(alone)
	}
	var failures []error
	if plan.Generation == i.generation {
		i.book.confirm(until)
	} else {
		failures = append(failures, i.load(ctx, until))
	}
	if wanted.ID != i.prepared {
		failures = append(failures, i.try(ctx, wanted))
	}
	pause := beat
	switch {
	case i.generation != stood.Generation || i.prepared != "" && i.prepared != stood.Prepared:
		pause = 0 // The others wait to hear this.
	case wanted.ID != "":
		pause = rush
	}
	return pause, errors.Join(failures...)
}

// load takes over the rules in force and lets them count as current until then. An area whose rules
// cannot be read halts, and the others go on; the instance tries again until it has all of them.
func (i *Instance) load(ctx context.Context, until time.Time) error {
	versions, generation, err := i.store.InForce(ctx)
	if err != nil {
		i.book.fallBehind(err)
		return err
	}
	err = i.book.fill(versions, func(area []lifecycle.Version) (*policy.Combination, error) {
		return i.read(ctx, area)
	})
	i.book.confirm(until)
	if err == nil {
		i.generation = generation
	}
	return err
}

// read returns the rules of an area from the versions in force there. K03 has signed every one of them.
func (i *Instance) read(ctx context.Context, area []lifecycle.Version) (*policy.Combination, error) {
	for _, version := range area {
		statement, err := version.Statement()
		if err == nil {
			err = i.signer.Verify(ctx, statement, version.Signature)
		}
		if err != nil {
			return nil, fmt.Errorf("signature of version %d of %s: %w", version.Number, version.Set, err)
		}
	}
	return i.checker.Combine(area)
}

// try loads a version beside the rules in force, only to see that it can.
func (i *Instance) try(ctx context.Context, wanted Preparation) error {
	version, err := i.store.Find(ctx, wanted.Set, wanted.Number)
	if err != nil {
		return err
	}
	if version == nil {
		return fmt.Errorf("version %d of %s is not in the store", wanted.Number, wanted.Set)
	}
	others, err := i.store.Active(ctx, version.Area)
	if err != nil {
		return err
	}
	if _, err := i.checker.Combine(lifecycle.Replace(others, *version)); err != nil {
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
		i.notice(err)
	}
}
