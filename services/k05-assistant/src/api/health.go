// How the instance is, for K15.

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// Health returns the handler that says how the instance is. The reasons are in its health report. During a halt
// nobody gets here, because the question is refused like every other one.
func Health(report func() unit.Report) server.Handlers {
	return server.Handlers{"health": func(context.Context, *server.Request) (*server.Answer, error) {
		state := "ready"
		switch said := report(); {
		case !said.Ready:
			state = "halted"
		case len(said.Notices) > 0:
			state = "degraded"
		}
		return server.JSON(http.StatusOK, map[string]string{"state": state}), nil
	}}
}
