// What the unit says about its time stamps.

package api_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/api"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// world has the state of the time stamps, and an authority that gives none.
type world struct {
	stamps.Register
	state stamps.State
}

func (w world) State(context.Context) (stamps.State, error) { return w.state, nil }

func (w world) Stamp(context.Context, []byte) (stamps.Stamp, error) {
	return stamps.Stamp{}, stamps.ErrOutage
}

// health returns what a unit says about itself after one look at the time stamps.
func health(t *testing.T, state stamps.State) string {
	t.Helper()
	log, around := slog.New(slog.DiscardHandler), world{state: state}
	stamper := stamps.New(time.Hour, stamps.Ports{Register: around, Authority: around}, log)
	ended, end := context.WithCancel(t.Context())
	end() // a stamper looks once before it notices that
	if err := stamper.Run(ended); err != nil {
		t.Fatal(err)
	}
	unit := api.New(api.Parts{Signer: checkpoints.New("test", checkpoints.Ports{}, nil, log), Stamper: stamper})
	answer, err := unit.Provided().Handlers["health"](t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	operation, _ := api.Checkpoints.Operation("health")
	if err := operation.CheckResponse(http.StatusOK, answer.MediaType, text); err != nil {
		t.Error(err)
	}
	return string(text)
}

func TestHealthSaysSinceWhenTimeStampsAreMissing(t *testing.T) {
	at := wire.At(time.Date(2026, time.December, 31, 9, 0, 0, 0, time.UTC))
	state := stamps.State{Stamp: stamps.Stamp{Epoch: 1, Size: 7, Time: at, Received: at}}
	known := fmt.Sprintf(`{"signing":"delayed","last_timestamp":%q,"last_timestamp_epoch":1,`+
		`"last_timestamp_size":7`, at)
	if said := health(t, state); said != known+"}" {
		t.Errorf("no gap: %s", said)
	}
	state.Since, state.Gap = at, &stamps.Gap{From: at, Reason: stamps.Outage}
	if said := health(t, state); said != known+fmt.Sprintf(`,"timestamp_gap_since":%q}`, at) {
		t.Errorf("a gap: %s", said)
	}
}
