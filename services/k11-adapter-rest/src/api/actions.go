// Decided actions for the gateway (k11.tool.v1).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

// Halts knows what is halted; halt.Follower does.
type Halts interface {
	// CheckUse returns nil when no halt covers the call or anything it uses.
	CheckUse(call callctx.Call, uses ...halt.Use) *problem.Problem
}

// Actions returns the operations of k11.tool.v1. The gateway has looked for halts too, but one can come while
// its request is on the way.
func Actions(carrier *actions.Carrier, halts Halts) server.Handlers {
	return server.Handlers{
		"performAction": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			var decided actions.Decided
			if err := request.Decode(&decided); err != nil {
				return nil, err
			}
			uses := append(usesOf(decided.Planned), halt.Use{Scope: halt.Token, Target: string(decided.Correlation)})
			if halted := halts.CheckUse(request.Call, uses...); halted != nil {
				return nil, halted
			}
			outcome, err := carrier.Perform(ctx, decided)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, outcome), nil
		},
		"checkTool": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			var planned actions.Planned
			if err := request.Decode(&planned); err != nil {
				return nil, err
			}
			if halted := halts.CheckUse(request.Call, usesOf(planned)...); halted != nil {
				return nil, halted
			}
			if err := carrier.Check(ctx, planned); err != nil {
				return nil, err
			}
			return server.Empty(http.StatusNoContent), nil
		},
	}
}

// usesOf returns what a halt can cover besides the call itself. A halt names a tool by its ID, without a
// version.
func usesOf(planned actions.Planned) []halt.Use {
	return []halt.Use{
		{Scope: halt.ActionType, Target: planned.Action}, {Scope: halt.Tool, Target: planned.Connection.Tool},
	}
}
