// What the watch knows is always that of its last look.

package drops_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/drops"
)

// stores answers with what a test wants.
type stores struct {
	found []drops.Drop
	err   error
}

func (s *stores) Dropped(context.Context, time.Time, time.Duration) ([]drops.Drop, error) {
	return s.found, s.err
}

func TestAStoreThatIsAwayLeavesNoOldNumbers(t *testing.T) {
	step := drops.Drop{Unit: "k09", Kind: drops.Step, Records: 2}
	line := drops.Drop{Unit: "k11", Kind: drops.Line, Records: 1}
	away := errors.New("k15-logs is away")
	source := &stores{}
	watch := drops.New(source, slog.New(slog.DiscardHandler))
	for _, one := range []stores{
		{found: []drops.Drop{line, step}}, {found: []drops.Drop{step}, err: away}, {err: away}, {},
	} {
		*source = one
		watch.Look(t.Context(), time.Now())
		if !slices.Equal(watch.Found(), one.found) || !errors.Is(watch.Fault(), one.err) {
			t.Errorf("the watch knows %+v and %v, not %+v and %v", watch.Found(), watch.Fault(), one.found, one.err)
		}
	}
}
