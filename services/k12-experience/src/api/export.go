// What K17 fetches for a person who asks what is known about them (K12 LLD 3.6).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

// Exporter returns the next page of what there is about the person of a request; requests.Desk does.
type Exporter interface {
	Export(ctx context.Context, request *server.Request) (runs.Export, error)
}

// Exports returns the handler for access requests.
func Exports(exporter Exporter) server.Handlers {
	export := func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		made, err := exporter.Export(ctx, request)
		if err != nil {
			return nil, err
		}
		return server.JSON(http.StatusOK, made), nil
	}
	return server.Handlers{"exportRuns": export}
}
