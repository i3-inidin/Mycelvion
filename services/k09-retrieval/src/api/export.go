// What K17 gets for a person who wants to know everything about them (K09 LLD 3.7).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/adapters/requests"
)

// Exports returns the handler of exportRecords.
func Exports(from *requests.Desk) server.Handlers {
	return server.Handlers{
		"exportRecords": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			found, err := from.Export(ctx, request)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, found), nil
		},
	}
}
