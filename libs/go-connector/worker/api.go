// The operations of k09.connector.v1 that every connector has. The others belong to sources that can be
// asked live or that send notifications; without a handler they answer unavailable.not_built.

package worker

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// health is the answer about the state of a worker.
type health struct {
	State string `json:"state"`
	// Lag is nil before the first sync has come to its end.
	Lag       *int64         `json:"lag_seconds,omitzero"`
	LastDelta wire.Timestamp `json:"last_delta,omitzero"`
}

// handlers returns the handlers of k09.connector.v1.
func handlers(worker *syncs.Worker) server.Handlers {
	return server.Handlers{
		"startSync": func(_ context.Context, request *server.Request) (*server.Answer, error) {
			var wanted struct {
				Kind syncs.Kind `json:"kind"`
			}
			if err := request.Decode(&wanted); err != nil {
				return nil, err
			}
			if err := worker.Start(wanted.Kind); err != nil {
				return nil, err
			}
			return server.Empty(http.StatusAccepted), nil
		},
		"health": func(context.Context, *server.Request) (*server.Answer, error) {
			now := worker.Health()
			answer := health{State: now.State}
			if !now.Synced.IsZero() {
				answer.Lag = new(max(int64(time.Since(now.Synced).Seconds()), 0))
			}
			if !now.LastDelta.IsZero() {
				answer.LastDelta = wire.At(now.LastDelta)
			}
			return server.JSON(http.StatusOK, answer), nil
		},
	}
}
