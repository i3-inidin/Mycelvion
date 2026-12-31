// Tests of when the duties are done, and of what the health report says about them.

package upkeep_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/upkeep"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// duties counts what is done.
type duties struct {
	t *testing.T

	mu              sync.Mutex
	compared, ended int
	found           findings
}

// findings are what the duties come across: errors, or credentials that expire.
type findings struct {
	silent, unwilling error
	expiring          []secrets.Expiry
}

// find lets the duties come across something else from now on.
func (d *duties) find(found findings) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.found = found
}

// expect fails the test unless there were so many comparisons and ends of overlaps.
func (d *duties) expect(compared, ended int) {
	d.t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.compared != compared || d.ended != ended {
		d.t.Errorf("compared %d times and ended overlaps %d times, expected %d and %d",
			d.compared, d.ended, compared, ended)
	}
}

// Compare implements upkeep.Duties.
func (d *duties) Compare(ctx context.Context) error {
	if call, inRun := callctx.From(ctx); !inRun || call.Purpose != "system.secret-read" {
		d.t.Errorf("the comparison runs as %+v", call)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.compared++
	return d.found.silent
}

// EndOverlaps implements upkeep.Duties.
func (d *duties) EndOverlaps(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ended++
	return d.found.unwilling
}

// Expiring implements upkeep.Duties.
func (d *duties) Expiring(context.Context) ([]secrets.Expiry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.found.expiring, nil
}

// run lets the duties be done once a minute while a test goes on. Between two steps of the test nothing
// else runs.
func run(t *testing.T, done *duties, log *slog.Logger, test func(work *upkeep.Upkeep, wait func(time.Duration))) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		done.t = t
		ctx, cancel := context.WithCancel(t.Context())
		work, ended := upkeep.New(done, time.Minute, log), make(chan error, 1)
		if work.Current() == nil {
			t.Error("the secrets are known before the first comparison")
		}
		go func() { ended <- work.Run(ctx) }()
		synctest.Wait()
		test(work, func(span time.Duration) {
			time.Sleep(span)
			synctest.Wait()
		})
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}

func TestTheFirstComparisonIsTriedSoonAgain(t *testing.T) {
	var log strings.Builder
	silent := errors.New("no evidence")
	done := &duties{found: findings{silent: silent}}
	run(t, done, slog.New(slog.NewTextHandler(&log, nil)), func(work *upkeep.Upkeep, wait func(time.Duration)) {
		wait(5 * time.Second)
		done.expect(3, 0)
		if !errors.Is(work.Current(), silent) || !errors.Is(work.Fault(), silent) {
			t.Errorf("without a comparison: %v, %v", work.Current(), work.Fault())
		}
		done.find(findings{})
		wait(2 * time.Second)
		done.expect(4, 1)
		if work.Current() != nil || work.Fault() != nil {
			t.Errorf("after a comparison: %v, %v", work.Current(), work.Fault())
		}
		wait(time.Minute)
		done.expect(5, 2)
	})
	if strings.Count(log.String(), "no evidence") != 1 {
		t.Errorf("the log says:\n%s", log.String())
	}
}

func TestALaterFaultIsANotice(t *testing.T) {
	silent, unwilling := errors.New("no evidence"), errors.New("no database")
	done := &duties{found: findings{unwilling: unwilling}}
	run(t, done, slog.New(slog.DiscardHandler), func(work *upkeep.Upkeep, wait func(time.Duration)) {
		if work.Current() != nil || !errors.Is(work.Fault(), unwilling) {
			t.Errorf("after a comparison: %v, %v", work.Current(), work.Fault())
		}
		done.find(findings{silent: silent})
		wait(time.Minute)
		if work.Current() != nil || !errors.Is(work.Fault(), silent) {
			t.Errorf("after another round: %v, %v", work.Current(), work.Fault())
		}
	})
}

func TestTheReportNamesWhatExpires(t *testing.T) {
	done := &duties{}
	run(t, done, slog.New(slog.DiscardHandler), func(work *upkeep.Upkeep, wait func(time.Duration)) {
		if err := work.Expiring(); err != nil {
			t.Errorf("nothing expires: %v", err)
		}
		var expiring []secrets.Expiry
		for number := range 7 {
			expiring = append(expiring, secrets.Expiry{
				Secret: secrets.Secret{Owner: "k10-adapter", Name: fmt.Sprintf("n%d", number)},
				At:     time.Date(2027, 1, 1+number, 0, 0, 0, 0, time.UTC),
			})
		}
		done.find(findings{expiring: expiring})
		wait(time.Minute)
		const expected = "k10-adapter/n0 on 2027-01-01, k10-adapter/n1 on 2027-01-02, " +
			"k10-adapter/n2 on 2027-01-03, k10-adapter/n3 on 2027-01-04, k10-adapter/n4 on 2027-01-05, and 2 more"
		if err := work.Expiring(); err == nil || err.Error() != expected {
			t.Errorf("the report says %v", err)
		}
		done.find(findings{})
		wait(time.Minute)
		if err := work.Expiring(); err != nil {
			t.Errorf("the report still says %v", err)
		}
	})
}
