// Tests with the engine itself, over the connection of a real installation.

package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/engine"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/engine/enginetest"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/run"
)

// namespace is where the engine keeps everything of K07.
const namespace = "mycelvion"

// patience is how long a test waits for the engine: longer than the time after which the engine gives up a
// call that has got lost.
const patience = 90 * time.Second

// line is what a run does when it advances.
type line func() (run.Next, error)

func ended() (run.Next, error) { return run.Next{Ended: true}, nil }

func fails() (run.Next, error) { return run.Next{}, errors.New("no database") }

// in returns a line after which the run waits.
func in(wait time.Duration) line {
	return func() (run.Next, error) { return run.Next{Until: time.Now().Add(wait)}, nil }
}

// player is a small unit whose runs do what its lines say, one after the other.
type player struct {
	*engine.Engine

	server *enginetest.Engine
	frame  *unit.Base
	lines  chan line
	calls  chan string
	leave  func()
}

// start connects a player with the engine.
func start(
	t *testing.T, installation *servicetest.Installation, server *enginetest.Engine, lines ...line,
) (*player, error) {
	t.Helper()
	made := &player{server: server, lines: make(chan line, 10), calls: make(chan string, 10)}
	for _, each := range lines {
		made.lines <- each
	}
	var err error
	made.leave, err = unittest.Run(t, installation, "k07", server.Settings,
		func(ctx context.Context, base *unit.Base) error {
			opened, err := engine.Connect(ctx, base)
			if err != nil {
				return err
			}
			opened.Work(base, made.advance)
			made.Engine, made.frame = opened, base
			return nil
		})
	return made, err
}

// advance is a run.Advance.
func (p *player) advance(ctx context.Context, id string) (run.Next, error) {
	select {
	case next := <-p.lines:
		p.calls <- id
		return next()
	case <-ctx.Done():
		return run.Next{}, ctx.Err()
	}
}

// wake tells the engine that there is news.
func (p *player) wake(t *testing.T, id string) {
	t.Helper()
	if err := p.Wake(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

// await waits until the run has advanced once more.
func (p *player) await(t *testing.T, id string) {
	t.Helper()
	begin := time.Now()
	select {
	case called := <-p.calls:
		if called != id {
			t.Fatalf("run %s advanced instead of %s", called, id)
		}
		t.Logf("the run went on after %v", time.Since(begin))
	case <-time.After(patience):
		t.Fatalf("the run does not go on\n%s", p.server.History(t.Context(), namespace, id))
	}
}

func TestRunGoesOn(t *testing.T) {
	installation := servicetest.New(t)
	played, err := start(t, installation, enginetest.Start(t, installation),
		fails, in(time.Second), in(time.Hour), ended)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewV7().String()
	played.wake(t, id)
	// First again after the fault, then after a second.
	for range 3 {
		played.await(t, id)
	}
	played.wake(t, id)
	played.await(t, id)

	// Somebody can be late with news for a run that is over: it is asked once more and ends again.
	played.server.End(t, namespace, id)
	played.lines <- ended
	played.wake(t, id)
	played.await(t, id)
}

// An instance that starts finds what another one has prepared, and goes on with its runs.
func TestAnotherInstanceGoesOn(t *testing.T) {
	installation := servicetest.New(t)
	server := enginetest.Start(t, installation)
	first, err := start(t, installation, server, in(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewV7().String()
	first.wake(t, id)
	first.await(t, id)
	first.leave()
	second, err := start(t, installation, server, ended)
	if err != nil {
		t.Fatal(err)
	}
	second.wake(t, id)
	second.await(t, id)
}

func TestRunGoesOnWhenTheEngineIsBack(t *testing.T) {
	installation := servicetest.New(t)
	server := enginetest.Start(t, installation)
	played, err := start(t, installation, server, in(5*time.Second), ended)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewV7().String()
	played.wake(t, id)
	played.await(t, id)
	if err := server.Stop(); err != nil {
		t.Fatal(err)
	}
	refused, known := problem.As(played.Wake(t.Context(), uuid.NewV7().String()))
	if !known || !refused.HasReason("unavailable.provider") {
		t.Errorf("without an engine nobody hears of news, but the answer is %v", refused)
	}
	notices := played.frame.Health.Report().Notices
	if !slices.ContainsFunc(notices, func(notice string) bool { return strings.HasPrefix(notice, "engine: ") }) {
		t.Errorf("the unit does not say that its engine is away: %v", notices)
	}
	if err := server.Continue(); err != nil {
		t.Fatal(err)
	}
	played.await(t, id)
}

// Whoever has another certificate is not the engine, although the program behind it is the same.
func TestOnlyTheEngineIsAsked(t *testing.T) {
	installation := servicetest.New(t)
	server := enginetest.Start(t, installation)
	server.Settings["K07_TEMPORAL_ADDRESS"] = installation.Program("k07-other", server.Address, "k07")
	server.Settings["START_WAIT"] = "2s"
	if _, err := start(t, installation, server); err == nil ||
		!strings.Contains(err.Error(), identity.ErrWrongPeer.Error()) {
		t.Errorf("the unit starts with another program: %v", err)
	}
}
