// Operations on executions: an allowed action is carried out, and people and agents see what became of it. How
// K11 does it is in the package execution.

package api

import (
	"context"
	"encoding/json/jsontext"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// permitHeader is where an action token comes in.
const permitHeader = "Mycelvion-Action-Token"

// Executor carries out actions; execution.Executor does.
type Executor interface {
	Execute(ctx context.Context, order execution.Order) (execution.Execution, error)
	Find(ctx context.Context, id wire.ID, token *callctx.Token) (execution.Execution, error)
}

// Executions returns the handlers of the operations on executions.
func Executions(executor Executor) server.Handlers {
	return server.Handlers{
		"execute": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			order, err := orderOf(request)
			if err != nil {
				return nil, err
			}
			made, err := executor.Execute(ctx, order)
			if err != nil {
				return nil, refusal(err)
			}
			return server.JSON(http.StatusOK, outcomeOf(made, request.Call)), nil
		},
		"getExecution": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			found, err := executor.Find(ctx, wire.ID(request.Path["execution"]), request.Call.Token)
			if err != nil {
				return nil, refusal(err)
			}
			return server.JSON(http.StatusOK, outcomeOf(found, request.Call)), nil
		},
	}
}

// orderOf reads what somebody wants to be carried out.
func orderOf(request *server.Request) (execution.Order, error) {
	var body struct {
		Declaration wire.ID        `json:"declaration"`
		Parameters  jsontext.Value `json:"parameters"`
	}
	if err := request.Decode(&body); err != nil {
		return execution.Order{}, Catalogue.New("invalid.request", problem.WithCause(err))
	}
	content, err := contentOf(request)
	if err != nil {
		return execution.Order{}, err
	}
	return execution.Order{
		Call: request.Call, Key: request.Header.Get("Idempotency-Key"), Content: content,
		Declaration: body.Declaration, Parameters: body.Parameters, Token: request.Header.Get(permitHeader),
	}, nil
}

// outcome is an execution as others see it.
type outcome struct {
	ID          wire.ID         `json:"id"`
	Declaration wire.ID         `json:"declaration"`
	State       execution.State `json:"state"`
	Action      string          `json:"action"`
	Tool        string          `json:"tool"`
	Target      string          `json:"target"`
	// Parameters are only for a person, who may have to find out at the tool what became of the action.
	Parameters jsontext.Value         `json:"parameters,omitzero"`
	Started    wire.Timestamp         `json:"started"`
	Guarantee  installation.Guarantee `json:"guarantee"`
	ResolvedBy string                 `json:"resolved_by,omitzero"`
	// BlockReason is not for agents. One that knew it could try its way around a guardian.
	BlockReason string             `json:"block_reason,omitzero"`
	Receipt     *jose.SignatureSet `json:"receipt,omitzero"`
	Reference   string             `json:"target_ref,omitzero"`
	Evidence    wire.EvidenceRef   `json:"evidence,omitzero"`
}

// outcomeOf returns the answer about an execution for who has asked.
func outcomeOf(about execution.Execution, call callctx.Call) outcome {
	told := outcome{
		ID: about.ID, Declaration: about.Declared.ID, State: about.State, Action: about.Declared.Action,
		Tool: about.Declared.Tool, Target: about.Declared.Target, Started: wire.At(about.Started),
		Guarantee: about.Guarantee, ResolvedBy: about.ResolvedBy, Reference: about.Reference,
		Evidence: about.Evidence,
	}
	if about.Receipt.Hash != "" {
		told.Receipt = &about.Receipt.Signed
	}
	person := execution.IsPerson(call.Token)
	if person || isWorkflow(call) {
		told.BlockReason = about.BlockReason
	}
	if person && about.State == execution.Unresolved {
		told.Parameters = about.Parameters
	}
	return told
}
