// Calls to models: who asks, for which data, and with which answer (K10 LLD 2).

package api

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// desk takes the calls to models.
type desk struct {
	engine *calls.Engine
	gate   server.Gate
}

// Calls returns the handlers that call models. A halt that the gate reports ends a call that is under
// way.
func Calls(engine *calls.Engine, gate server.Gate) server.Handlers {
	taker := &desk{engine, gate}
	return server.Handlers{"generate": taker.generate, "embed": taker.embed, "rerank": taker.rerank}
}

// plan chooses the models for a call of the person or agent behind it.
func (d *desk) plan(ctx context.Context, request *server.Request, call routing.Call) (*calls.Plan, error) {
	token := request.Call.Token
	call.Area, call.Person = token.Area, token.Subject
	canonical, err := wire.CanonicalJSON(request.Body)
	if err != nil {
		return nil, err
	}
	// The target that the step of an agent has to name (K10 LLD 3.3).
	target := fmt.Sprintf("k10:%s/%s/%s", call.Task, call.DataClass, cmp.Or(call.Hint, "default"))
	return d.engine.Plan(ctx, calls.Call{
		Call: call, Prompt: wire.SHA256(canonical), Step: steps.Of(request.Call, target),
		Until: time.Unix(token.Expires, 0),
	})
}
