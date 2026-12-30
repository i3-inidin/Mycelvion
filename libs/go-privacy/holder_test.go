// Tests of the start: a component that is no complete holder does not run.

package privacy_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
)

// A component that is not in the registry, has no duty for a kind of request, or does not give the
// export that the registry names does not start: K17 would wait for it for ever.
func TestAnIncompleteHolderDoesNotStart(t *testing.T) {
	installation := servicetest.New(t)
	duty := func(context.Context, pgx.Tx, privacy.Task) (privacy.Answer, error) { return privacy.NothingHeld(), nil }
	all := privacy.Duties{Access: duty, Erasure: duty, Rectification: duty, Objection: duty}
	lacking := all
	lacking.Objection = nil
	for name, tried := range map[string]struct {
		workload string
		duties   privacy.Duties
		reason   string
	}{
		"no holder": {"k14", all, "k14 is not in the registry"},
		"no duty":   {"k05", lacking, `no duty for "objection"`},
		"no export": {"k16", all, "names exportUsage of k16.budget.v1"},
	} {
		t.Run(name, func(t *testing.T) {
			settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
			build := func(_ context.Context, base *unit.Base) error {
				bus, err := events.Connect(base, nil)
				if err != nil {
					return err
				}
				provider := privacy.Provider("https://127.0.0.1:1")
				calls := client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, nil)
				_, err = privacy.Follow(base, privacy.Parts{Calls: calls, Bus: bus}, tried.duties)
				return err
			}
			_, err := unittest.Run(t, installation, tried.workload, settings, build)
			if err == nil || !strings.Contains(err.Error(), tried.reason) {
				t.Errorf("the start ends with %v", err)
			}
		})
	}
}
