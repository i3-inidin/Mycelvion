// The part of an execution that nobody can call off any more: the action token is used up, the action is
// sent, and its outcome is stored (K11 LLD 4).

package execution

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// checksToken is the class of tools that check action token and receipt themselves (K11 LLD 2.1).
const checksToken = "A"

// Way is how to reach a tool.
type Way struct {
	// Adapter is the unit that reaches it, by the name in its certificate.
	Adapter string
	// Tool is the ID of the tool, and Version the declared one.
	Tool    string
	Version string
	// Endpoint is that of the guardian, if there is one. Guardian is its name.
	Endpoint string
	Guardian string
	// IdempotencyHeader and CorrelationField are where the tool takes the key and the correlation value.
	IdempotencyHeader string
	CorrelationField  string
}

// Shipment is one action as its adapter gets it.
type Shipment struct {
	Way       Way
	Execution wire.ID
	Action    string
	Mode      string
	Target    string
	// Resource is what the tool calls the target.
	Resource   string
	Parameters jsontext.Value
	// Token and Receipt name people and agents, so they are there only for who checks them: a guardian, or a
	// tool of class A.
	Token   string
	Receipt *jose.SignatureSet
	// Correlation is the ID of the action token. Key names the plan step, so it is the same for both attempts.
	Correlation wire.ID
	Key         string
}

// Outcome is what an adapter says about an action: Done, Failed, Blocked or Unresolved.
type Outcome struct {
	State     State
	Reference string
	Status    string
}

// wayTo returns the way to a tool, with what its manifest says and what the operator has configured.
func wayTo(tool installation.Tool, version string, manifest installation.Manifest) Way {
	way := Way{
		Adapter: tool.Adapter, Tool: tool.ID, Version: version, Endpoint: manifest.Endpoint,
		IdempotencyHeader: manifest.Outcome.IdempotencyHeader, CorrelationField: manifest.Outcome.CorrelationField,
	}
	if tool.Guardian != nil {
		way.Endpoint, way.Guardian = tool.Guardian.Endpoint, tool.Guardian.Name
	}
	return way
}

// planned returns what is known of the action before its token is used.
func (j *job) planned() Shipment {
	return Shipment{
		Way: j.way, Action: j.declared.Action, Mode: j.kind.Mode, Target: j.declared.Target,
		Resource: j.resource, Parameters: j.parameters.JSON(), Correlation: j.declared.Token.ID,
		Key: fmt.Sprintf("%s/%d", j.declared.Attempt.Plan, j.declared.Attempt.Step),
	}
}

// shipment returns what the adapter gets.
func (j *job) shipment() Shipment {
	sent := j.planned()
	sent.Execution = j.execution.ID
	if j.way.Guardian != "" || j.manifest.Class == checksToken {
		sent.Token, sent.Receipt = j.order.Token, &j.execution.Receipt.Signed
	}
	return sent
}

// carryOut sends an action whose beginning is stored, and stores what became of it. Whoever has asked may be
// gone by then.
func (e *Executor) carryOut(ctx context.Context, checked *job) (Execution, error) {
	left := checked.execution.Until.Sub(e.Now())
	storing, stop := onward(ctx, left)
	defer stop()
	sending, cancel := onward(ctx, left-settling)
	defer cancel()
	settled := checked.send(sending)
	settled.Ended = e.Now()
	stored, err := e.store(storing, settled)
	if err != nil {
		return Execution{}, err
	}
	return e.proven(storing, stored)
}

// send uses the action token up and hands the action over. Whatever happens is an outcome.
func (j *job) send(ctx context.Context) Execution {
	begun := j.execution
	if err := j.Tokens.Consume(ctx, begun.Declared.Token.ID, begun.Declared.Params); err != nil {
		j.warn(ctx, "an action was not sent, because its token could not be used", err)
		j.endToken(ctx, begun.Declared)
		return begun.unsent(declaration.NotExecuted)
	}
	if err := j.isNotHalted(ctx); err != nil {
		j.warn(ctx, "an action was not sent, because of a halt after its token was used", err)
		return begun.unsent(declaration.Halted)
	}
	said, err := j.Adapters.Perform(ctx, j.shipment())
	if err != nil {
		j.warn(ctx, "an action was not sent by its adapter", err)
		return begun.unsent(j.whyUnsent(err))
	}
	if said.State == Blocked && begun.Guardian != "" {
		j.awaitBlock(ctx)
	}
	return begun.became(said)
}

// whyUnsent returns the reason for an error of an adapter. The adapter and the guardian follow the halts of K14
// themselves. Other errors of their class, e.g. without the keys of K18, are no halt, and whoever reads the
// evidence would look for one that never was.
func (j *job) whyUnsent(err error) string {
	refused, found := problem.As(err)
	if !found {
		return declaration.NotExecuted
	}
	byGuardian := func(hop problem.Hop) bool { return hop.Component == j.way.Guardian && namesHalt(hop.Code) }
	if namesHalt(refused.Code) ||
		refused.HasReason("halted.provider") && slices.ContainsFunc(refused.Hops, byGuardian) {
		return declaration.Halted
	}
	return declaration.NotExecuted
}

// namesHalt reports whether a code stands for a halt, or for a state of the halts that nobody knows.
func namesHalt(code string) bool {
	_, reason, _ := strings.Cut(code, ".")
	return reason == "halted.halt" || reason == "halted.halt_state"
}

// warn notes what the outcome alone does not say.
func (j *job) warn(ctx context.Context, message string, err error) {
	j.Log.WarnContext(ctx, message, "run", j.declared.Run, "error", err)
}

// onward returns a context in which K11 goes on by itself for some time: without the token of the agent, and
// whether or not its caller still waits.
func onward(ctx context.Context, lasts time.Duration) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Token, call.Deadline = nil, time.Now().Add(lasts)
	return callctx.With(context.WithoutCancel(ctx), call)
}
