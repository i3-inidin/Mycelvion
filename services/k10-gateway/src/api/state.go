// The state of the instance for K15 (K10 LLD 3.3).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
)

// instance is the answer of the operation health. A provider that nobody has called is not in it.
type instance struct {
	State     string                  `json:"state"`
	Providers map[string]health.State `json:"providers"`
}

// State returns the handler that shows the circuit breakers. During a halt it is refused like every
// other operation, which says the same as a state of its own would.
func State(providers *health.Providers) server.Handlers {
	return server.Handlers{"health": func(context.Context, *server.Request) (*server.Answer, error) {
		shown := instance{"ready", providers.States()}
		for _, state := range shown.Providers {
			if state != health.Closed {
				shown.State = "degraded"
			}
		}
		return server.JSON(http.StatusOK, shown), nil
	}}
}
