// How people order halts and end them: K14 decides and acts, K01 adds the time by its clock and whether
// somebody knows what an order halts (K01 LLD part 4, 3.3).

package api

import (
	"context"
	"encoding/json/jsontext"
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// lookTime is how long K01 looks for what an order halts. The order does not wait for it, only its answer.
const lookTime = time.Second

// The answers to the question whether what an order halts is there (k01.api.v1, TargetCheck).
const (
	targetFound      = "found"
	targetNotFound   = "not_found"
	targetNotChecked = "not_checked"
)

// refusedByK14 has for errors of K14 what they mean for a person: that nobody can say what is halted, that
// nobody has decided whether they may do it, that K18 does not sign, or a conflict that they can do something
// about, each in another way.
var refusedByK14 = map[string]string{
	"halted.no_majority":    "halted.halt_state",
	"unavailable.deadline":  "halted.halt_state",
	"halted.provider":       "halted.undecided",
	"halted.evidence":       "halted.undecided",
	"halted.keys":           "halted.keys",
	"conflict.halt_state":   "conflict.halt_state",
	"conflict.halt_changed": "conflict.halt_changed",
	"conflict.same_person":  "conflict.same_person",
	"conflict.halt_limit":   "conflict.halt_limit",
	"conflict.idempotency":  "conflict.idempotency",
}

// haltList, haltScopes and haltView are the answers of k01.api.v1. Now is the time by the clock of K01; the one
// of the browser can be wrong.
type (
	haltList struct {
		Now   wire.Timestamp `json:"now"`
		Halts jsontext.Value `json:"halts"`
	}
	haltScopes struct {
		Now    wire.Timestamp `json:"now"`
		Scopes jsontext.Value `json:"scopes"`
	}
	haltView struct {
		Now    wire.Timestamp `json:"now"`
		Halt   jsontext.Value `json:"halt"`
		Target string         `json:"target_check,omitzero"`
	}
)

// haltsWay answers the operations with which people order halts and end them.
type haltsWay struct {
	// halts calls K14, agents K02 and registry K04, which know what can be halted.
	halts, agents, registry *client.Client
}

// handlers returns the handlers of these operations.
func (w *haltsWay) handlers() server.Handlers {
	return server.Handlers{
		"listHalts": w.answering(func(now wire.Timestamp, given jsontext.Value) any {
			return haltList{now, given}
		}),
		"listHaltScopes": w.answering(func(now wire.Timestamp, given jsontext.Value) any {
			return haltScopes{now, given}
		}),
		"getHalt": w.answering(oneHalt), "confirmHalt": w.answering(oneHalt), "releaseHalt": w.answering(oneHalt),
		"orderHalt": w.order,
	}
}

// oneHalt is the answer about a single halt.
func oneHalt(now wire.Timestamp, given jsontext.Value) any { return haltView{Now: now, Halt: given} }

// answering returns the handler of an operation that K14 answers under the same name.
func (w *haltsWay) answering(form func(wire.Timestamp, jsontext.Value) any) server.Handler {
	return func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		given, err := w.ask(ctx, request)
		if err != nil {
			return nil, err
		}
		return server.JSON(given.Status, form(wire.Now(), given.Raw)), nil
	}
}

// ask lets K14 answer a request.
func (w *haltsWay) ask(ctx context.Context, request *server.Request) (*server.Answer, error) {
	operation := request.Operation.ID
	given, err := way{calls: w.halts, component: "k14", operation: operation}.pass(ctx, request)
	if err != nil {
		return nil, ofHalts(operation, err)
	}
	return given, nil
}

// order answers orderHalt. Whether somebody knows the target never decides about the order, and never holds it
// back: K14 has it already while K01 looks.
func (w *haltsWay) order(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wish struct {
		Scope  halt.Scope `json:"scope"`
		Target string     `json:"target"`
	}
	if err := request.Decode(&wish); err != nil {
		return nil, err
	}
	looking, end := context.WithTimeout(ctx, lookTime)
	defer end()
	found := make(chan string, 1)
	go func() { found <- w.look(looking, request.Call, wish.Scope, wish.Target) }()
	given, err := w.ask(ctx, request)
	if err != nil {
		return nil, err
	}
	view := haltView{Now: wire.Now(), Halt: given.Raw}
	if wish.Target != "" {
		view.Target = <-found // not later than lookTime, whatever K14 has needed
	}
	return server.JSON(given.Status, view), nil
}

// look asks whoever answers for a target whether it is there, in the name of the person, under the name with
// which the components compare a halt (K14 LLD 2). They also say that it is not when the person may not see it.
// Nobody answers for the other scopes.
func (w *haltsWay) look(ctx context.Context, call callctx.Call, scope halt.Scope, target string) string {
	var err error
	switch scope {
	case halt.Area:
		if target == string(call.Token.Area) {
			return targetFound
		}
		return targetNotChecked
	case halt.Agent:
		_, err = w.agents.Call(ctx, "getAgent", client.Input{Path: map[string]string{"agent": target}}, nil)
	case halt.Tool:
		// The subject of the entry is the ID of the tool. That of the entry itself would stop nothing.
		var entries []struct{}
		query := url.Values{"kind": {"tool"}, "subject": {target}, "limit": {"1"}}
		_, err = w.registry.Call(ctx, "listEntries", client.Input{Query: query}, &entries)
		if err == nil && len(entries) == 0 {
			return targetNotFound
		}
	default:
		return targetNotChecked
	}
	received, answered := client.Received(err)
	switch {
	case err == nil:
		return targetFound
	case answered && received.HasReason("invalid.not_found"):
		return targetNotFound
	}
	return targetNotChecked
}

// ofHalts returns what a refusal of K14 means for the person, or the error as it is if that is the same as with
// every other component. What they can do next differs: when nobody has decided, nothing has changed; when K14
// has not answered or cannot say what is halted, nobody knows whether something has.
func ofHalts(operation string, err error) error {
	received, answered := client.Received(err)
	if !answered {
		own, isProblem := problem.As(err)
		if !isProblem || !own.HasReason("unavailable.deadline") {
			return err // the provider K14 has halted.halt_state for no answer (Components)
		}
		return Catalogue.New("halted.halt_state", problem.WithProvider("k14"), problem.WithCause(err))
	}
	component, reason, _ := strings.Cut(received.Code, ".")
	meaning, own := refusedByK14[reason]
	if component != "k14" || !own {
		return err
	}
	return Catalogue.New(meaning, problem.Via(component, operation, received),
		problem.WithDetail(received.Title), problem.WithRetryAfter(received.RetryAfter))
}
