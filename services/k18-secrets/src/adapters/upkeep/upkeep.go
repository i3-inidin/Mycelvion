// Package upkeep does what is due for the secrets as long as the unit runs, and says in the health report
// how that goes (K18 LLD part 3, 4.3).
package upkeep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	// purpose is that of everything K18 does with the secrets without a person.
	purpose = "system.secret-read"
	// firstPause is the time between two rounds until the first comparison has succeeded.
	firstPause = 2 * time.Second
	// named is how many credentials the health report names when more expire.
	named = 5
)

// errNone is the reason until the first comparison has succeeded.
var errNone = errors.New("the secrets are not compared with the evidence chain yet")

// Duties are what is due; secrets.Upkeep does them.
type Duties interface {
	Compare(ctx context.Context) error
	EndOverlaps(ctx context.Context) error
	Expiring(ctx context.Context) ([]secrets.Expiry, error)
}

// Upkeep does the duties again and again.
type Upkeep struct {
	duties Duties
	pause  time.Duration
	log    *slog.Logger

	mu sync.Mutex
	// compared is true as soon as one comparison has succeeded.
	compared bool
	// fault is what was wrong with the last round, expiring what the last one without a fault has found.
	fault    error
	expiring []secrets.Expiry
}

// New returns the upkeep before its first round. The pause is the time between two of them.
func New(duties Duties, pause time.Duration, log *slog.Logger) *Upkeep {
	return &Upkeep{duties: duties, pause: pause, log: log}
}

// Attach does the duties as long as the unit runs. The unit is ready after the first comparison. Later
// rounds that fail are a notice, because nobody gets or changes a value without the evidence chain
// anyway. So are credentials that expire: the unit works, but their holders soon do not.
func (u *Upkeep) Attach(base *unit.Base) {
	base.Health.Add("state of the secrets", u.Current)
	base.Health.AddNotice("upkeep of the secrets", u.Fault)
	base.Health.AddNotice("credentials that expire", u.Expiring)
	base.Go("upkeep of the secrets", u.Run)
}

// Current returns an error until it is known which versions the evidence chain calls destroyed.
func (u *Upkeep) Current() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.compared:
		return nil
	case u.fault != nil:
		return fmt.Errorf("%w: %w", errNone, u.fault)
	}
	return errNone
}

// Fault returns why the last round did not come to its end.
func (u *Upkeep) Fault() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.fault
}

// Expiring returns an error that names the credentials which expire soon or have expired.
func (u *Upkeep) Expiring() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.expiring) == 0 {
		return nil
	}
	var names []string
	for _, one := range u.expiring[:min(named, len(u.expiring))] {
		names = append(names, one.ID()+" on "+one.At.UTC().Format(time.DateOnly))
	}
	if more := len(u.expiring) - len(names); more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	return errors.New(strings.Join(names, ", "))
}

// Run does one round after the other until the context ends.
func (u *Upkeep) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		u.round(ctx)
		pause := u.pause
		if u.Current() != nil {
			pause = firstPause
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return nil
}

// round does every duty once. The first one that fails ends it.
func (u *Upkeep) round(ctx context.Context) {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	err := u.duties.Compare(ctx)
	if err == nil {
		u.know()
		err = u.duties.EndOverlaps(ctx)
	}
	var expiring []secrets.Expiry
	if err == nil {
		expiring, err = u.duties.Expiring(ctx)
	}
	if ctx.Err() == nil {
		u.note(expiring, err)
	}
}

// know lets the unit answer from now on.
func (u *Upkeep) know() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.compared = true
}

// note keeps the outcome of a round. Only the first failure in a row is worth a line in the log.
func (u *Upkeep) note(expiring []secrets.Expiry, fault error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if fault == nil {
		u.expiring = expiring
	} else if u.fault == nil {
		u.log.Warn("the upkeep of the secrets has not come to its end", "error", fault)
	}
	u.fault = fault
}
