// The operation with which a holder reads its credential (K18 LLD part 3, 3).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// reading is the operation of the holders.
const reading = "readSecretValue"

// WhenKnown returns the handlers with a check before each of them: nobody gets an answer as long as K18
// cannot say which versions the evidence chain calls destroyed.
func WhenKnown(state func() error, handlers server.Handlers) server.Handlers {
	checked := server.Handlers{}
	for name, handler := range handlers {
		checked[name] = func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			if err := state(); err != nil {
				return nil, Catalogue.New("halted.provider", problem.WithCause(err))
			}
			return handler(ctx, request)
		}
	}
	return checked
}

// Holders returns the handler for the components that hold credentials.
func Holders(custody *secrets.Custody) server.Handlers {
	return server.Handlers{
		reading: func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			var body struct {
				Version int `json:"version"`
			}
			if len(request.Body) > 0 {
				if err := request.Decode(&body); err != nil {
					return nil, err
				}
			}
			value, err := custody.Read(ctx, request.Call.Caller, secretIn(request), body.Version)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, value), nil
		},
	}
}

// isHolder reports whether a workload may read secrets at all. Nobody could ever use one of another.
func isHolder(workload string) bool {
	operation, exists := Secrets.Operation(reading)
	return exists && operation.AllowsCaller(workload)
}

// secretIn returns the secret that the path of a request names.
func secretIn(request *server.Request) secrets.Secret {
	return secrets.Secret{Owner: request.Path["owner"], Name: request.Path["name"]}
}
