// Operations on declarations: what callers send, and what they get back. How K11 decides is in the package
// declaration.

package api

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Desk decides about declarations; declaration.Desk does.
type Desk interface {
	Declare(ctx context.Context, wish declaration.Wish) (declaration.Declaration, error)
	Find(ctx context.Context, id wire.ID, token *callctx.Token) (declaration.Declaration, error)
	Withdraw(ctx context.Context, id wire.ID, token *callctx.Token) error
}

// Halts knows what is halted; halt.Follower does.
type Halts interface {
	// CheckUse returns nil when no halt covers the call or anything it uses.
	CheckUse(call callctx.Call, uses ...halt.Use) *problem.Problem
}

// Declarations returns the handlers of the operations on declarations.
func Declarations(desk Desk, halts Halts) server.Handlers {
	return server.Handlers{
		"declare": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			wish, err := wishOf(request)
			if err != nil {
				return nil, err
			}
			if halted := halts.CheckUse(request.Call, usesOf(wish.Action, wish.Tool)...); halted != nil {
				return nil, halted
			}
			declared, err := desk.Declare(ctx, wish)
			if err != nil {
				return nil, refusal(err)
			}
			return server.JSON(http.StatusOK, describe(declared, request.Call)), nil
		},
		"getDeclaration": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			found, err := desk.Find(ctx, wire.ID(request.Path["declaration"]), request.Call.Token)
			if err != nil {
				return nil, refusal(err)
			}
			return server.JSON(http.StatusOK, describe(found, request.Call)), nil
		},
		"withdrawDeclaration": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			err := desk.Withdraw(ctx, wire.ID(request.Path["declaration"]), request.Call.Token)
			if err != nil {
				return nil, refusal(err)
			}
			return server.Empty(http.StatusNoContent), nil
		},
	}
}

// wishOf reads what somebody declares. The contract cannot say everything about a text such as a hash, so a
// body can match it and still make no sense. That is a fault of the caller.
func wishOf(request *server.Request) (declaration.Wish, error) {
	var body struct {
		Step       stepRef          `json:"plan_step"`
		RetryOf    wire.EvidenceRef `json:"retry_of"`
		Action     string           `json:"action"`
		Tool       string           `json:"tool"`
		Target     string           `json:"target"`
		Parameters jsontext.Value   `json:"parameters"`
		DataClass  string           `json:"data_class"`
		Memory     []wire.ID        `json:"memory_entries"`
	}
	if err := request.Decode(&body); err != nil {
		return declaration.Wish{}, Catalogue.New("invalid.request", problem.WithCause(err))
	}
	session, err := decision.SessionOf(request.Call, request.Header)
	if err != nil {
		return declaration.Wish{}, invalid("invalid.request", err)
	}
	content, err := contentOf(request)
	if err != nil {
		return declaration.Wish{}, err
	}
	return declaration.Wish{
		Call: request.Call, Session: session, Key: request.Header.Get("Idempotency-Key"),
		Content: content, Plan: body.Step.plan, Step: body.Step.number, RetryOf: body.RetryOf,
		Action: body.Action, Tool: body.Tool, Target: body.Target, Parameters: body.Parameters,
		DataClass: body.DataClass, Memory: body.Memory,
	}, nil
}

// contentOf returns the hash of what a request says. With the same key it has to say the same again.
func contentOf(request *server.Request) (wire.Hash, error) {
	content, err := wire.Canonical(map[string]any{
		"body": jsontext.Value(request.Body), "run": request.Call.Run, "purpose": request.Call.Purpose,
	})
	if err != nil {
		return "", Catalogue.New("invalid.request", problem.WithCause(err))
	}
	return wire.SHA256(content), nil
}

// stepRef names a step of a task plan: <plan>/<number>.
type stepRef struct {
	plan   wire.ID
	number int
}

// UnmarshalText reads the reference.
func (s *stepRef) UnmarshalText(text []byte) error {
	plan, number, _ := strings.Cut(string(text), "/")
	if err := s.plan.UnmarshalText([]byte(plan)); err != nil {
		return fmt.Errorf("plan of a step: %w", err)
	}
	var err error
	if s.number, err = strconv.Atoi(number); err != nil {
		return fmt.Errorf("number of a step: %w", err)
	}
	return nil
}

// usesOf returns what a halt can cover besides the call itself. A halt of a tool covers all its versions.
func usesOf(action, tool string) []halt.Use {
	id, _, _ := strings.Cut(tool, "@")
	return []halt.Use{{Scope: halt.ActionType, Target: action}, {Scope: halt.Tool, Target: id}}
}

// workflows is the component that declares the actions of workflows. It shows the people who answer for one why
// an action was denied. All others that declare do it for the program of an agent.
const workflows = "k07"

// isWorkflow reports whether a call comes from that component.
func isWorkflow(call callctx.Call) bool {
	component, _, _ := strings.Cut(call.Caller, "-")
	return component == workflows
}

// result is a declaration as those see it who have declared it.
type result struct {
	ID     wire.ID           `json:"id"`
	State  declaration.State `json:"state"`
	Result rulebook.Result   `json:"result,omitzero"`
	// Step, Reason and Rules are only for workflows. An agent that knew them could try its way around a rule.
	Step         declaration.Step   `json:"step,omitzero"`
	Reason       declaration.Reason `json:"reason,omitzero"`
	Rules        []string           `json:"rules,omitzero"`
	Referral     wire.ID            `json:"referral,omitzero"`
	Token        string             `json:"token,omitzero"`
	TokenExpires wire.Timestamp     `json:"token_expires,omitzero"`
	Execution    wire.ID            `json:"execution,omitzero"`
	Evidence     wire.EvidenceRef   `json:"evidence,omitzero"`
	StepEvidence wire.EvidenceRef   `json:"step_evidence,omitzero"`
}

// describe returns the answer about a declaration for who has asked.
func describe(about declaration.Declaration, call callctx.Call) result {
	told := result{
		ID: about.ID, State: about.State, Result: about.Decision.Result, Referral: about.Decision.Referral,
		Token: about.Token.Text, TokenExpires: wire.At(about.Token.Expires), Execution: about.Execution,
		Evidence: about.Decision.Evidence, StepEvidence: about.Decision.StepEvidence,
	}
	if isWorkflow(call) {
		told.Step, told.Reason, told.Rules = about.Decision.Step, about.Decision.Reason, about.Decision.Rules
	}
	return told
}
