// Nobody relies on a ledger that may have lost something (K19 LLD 6).

package api

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// Compared lets no operation answer before the ledger is compared with the evidence chain. Until then,
// current returns what is in the way.
func Compared(current func() error, handlers server.Handlers) server.Handlers {
	guarded := make(server.Handlers, len(handlers))
	for operation, handler := range handlers {
		guarded[operation] = func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			if err := current(); err != nil {
				return nil, notCompared(err)
			}
			return handler(ctx, request)
		}
	}
	return guarded
}

// notCompared returns the halt that K13 or the database is the reason for. Otherwise the comparison is
// still to come.
func notCompared(cause error) error {
	if failure := Catalogue.From(cause); failure.Class == problem.Halted {
		return failure
	}
	return Catalogue.New("halted.evidence", problem.WithCause(cause))
}
