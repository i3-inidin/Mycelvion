// Operation consume: K11 uses a token up. When that is possible is in the package consuming.

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/consuming"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// Consumer uses tokens up; consuming.Consumer does.
type Consumer interface {
	Consume(ctx context.Context, call callctx.Call, id wire.ID, parameters wire.Hash) (ledger.Token, error)
}

// Consuming returns the handler of the operation consume. The clock is that of the ledger.
func Consuming(consumer Consumer, now func() time.Time) server.Handlers {
	return server.Handlers{"consume": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		var body struct {
			Parameters wire.Hash `json:"params"`
		}
		if err := decode(request, &body); err != nil {
			return nil, err
		}
		used, err := consumer.Consume(ctx, request.Call, wire.ID(request.Path["jti"]), body.Parameters)
		if err != nil {
			return nil, notUsed(err)
		}
		return server.JSON(http.StatusOK, describe(used, now())), nil
	}}
}

// notUsed returns the error of the contract for a token that cannot be used, and any other as it is.
func notUsed(err error) error {
	refused, known := errors.AsType[*consuming.RefusedError](err)
	if !known {
		return err
	}
	code := "conflict.token_state"
	if errors.Is(refused, ledger.ErrMismatch) {
		code = "conflict.mismatch"
	}
	return Catalogue.New(code, problem.WithCause(refused.Cause), problem.WithEvidence(refused.Evidence))
}
