// How the rules of the configuration come into force when the unit starts.

package postgres

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

const (
	// Purpose is that of the calls K21 makes on its own account.
	Purpose = "system.incidents"
	// adoptionPause is the time between two attempts. Until one succeeds the rules of before count.
	adoptionPause = 5 * time.Second
	// adopting names the part in the health report.
	adopting = "rules of the configuration"
)

var errNotYet = errors.New("not compared yet")

// adoption is the way of the rules into force.
type adoption struct {
	records *Records
	wanted  []rules.Setting
	log     *slog.Logger

	mu sync.Mutex
	// missing says why the rules are not in force.
	missing error
}

// Enforce brings the rules of the configuration into force as soon as that can be proven. Until then
// those of before count, and the health report says so.
func (r *Records) Enforce(base *unit.Base, wanted []rules.Setting) {
	made := &adoption{records: r, wanted: wanted, log: base.Log, missing: errNotYet}
	base.Health.AddNotice(adopting, made.waiting)
	base.Go(adopting, made.run)
}

// run tries until the rules are in force.
func (a *adoption) run(ctx context.Context) error {
	for {
		err := a.attempt(ctx)
		a.mu.Lock()
		a.missing = err
		a.mu.Unlock()
		if err == nil {
			<-ctx.Done()
			return nil
		}
		a.log.Warn("rules of the configuration are not in force", "error", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(adoptionPause):
		}
	}
}

// attempt tries once.
func (a *adoption) attempt(ctx context.Context) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(Purpose))
	defer cancel()
	return a.records.Adopt(ctx, a.wanted)
}

// waiting returns why the rules are not in force, or nil.
func (a *adoption) waiting() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.missing
}
