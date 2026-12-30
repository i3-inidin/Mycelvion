// Checks of actions against limits (K16 LLD 3.2; operation checkLimits).

package api

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// Limiter takes room for actions; postgres.Ledger does.
type Limiter interface {
	// Check answers the request with what judge returns, a repeat of it with the same answer. Without
	// an answer of judge nothing is taken.
	Check(
		ctx context.Context, request *server.Request, wish reservations.Reservation, action limits.Action,
		judge func(ctx context.Context, verdict limits.Verdict) (*server.Answer, error),
	) (*server.Answer, error)
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Limits returns the handlers of the operations on limits. The clock is that of the ledger.
func Limits(kept Limiter, proofs Proofs, now func() time.Time) server.Handlers {
	answers := &limitAnswers{kept, proofs, now}
	return server.Handlers{"checkLimits": answers.check}
}

// limitAnswers answers the operations on limits.
type limitAnswers struct {
	limiter Limiter
	proofs  Proofs
	now     func() time.Time
}

// values is one value of a limit key or a list of them (KeyValues in the contract).
type values []string

// UnmarshalJSON reads both forms.
func (v *values) UnmarshalJSON(text []byte) error {
	var one string
	if err := json.Unmarshal(text, &one); err == nil {
		*v = values{one}
		return nil
	}
	return json.Unmarshal(text, (*[]string)(v))
}

// judgement is the answer to a check.
type judgement struct {
	Result      string           `json:"result"`
	Reservation *reservation     `json:"reservation,omitzero"`
	Limits      []string         `json:"limits,omitempty"`
	Undefined   []string         `json:"undefined,omitempty"`
	Evidence    wire.EvidenceRef `json:"evidence"`
}

// check answers checkLimits.
func (a *limitAnswers) check(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Quantities map[string]int64      `json:"quantities"`
		Keys       map[limits.Key]values `json:"keys"`
	}
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	costs, now := attribution(request), a.now()
	action := limits.Action{
		Quantities: wanted.Quantities, Principal: costs.Principal, Agent: costs.Agent,
		Values: make(map[limits.Key][]string, len(wanted.Keys)),
	}
	for key, each := range wanted.Keys {
		action.Values[key] = each
	}
	wish := reservations.Reservation{
		ID: wire.NewID(), Component: component(request), Costs: costs, Run: request.Call.Run,
		State: reservations.Open, Created: now, Expires: now.Add(standardLease * time.Second),
	}
	answer, err := a.limiter.Check(ctx, request, wish, action,
		func(ctx context.Context, verdict limits.Verdict) (*server.Answer, error) {
			return a.judge(ctx, wish, action, verdict)
		})
	return answer, refusal(err)
}

// judge proves a verdict and answers with it. An administrator finds in the entry which limits deny,
// and which of them are still to be defined.
func (a *limitAnswers) judge(
	ctx context.Context, wish reservations.Reservation, action limits.Action, verdict limits.Verdict,
) (*server.Answer, error) {
	said := judgement{Result: "deny", Limits: verdict.Denying(), Undefined: verdict.Undefined}
	proof := map[string]any{"result": said.Result, "limits": said.Limits}
	if len(said.Undefined) > 0 {
		proof["undefined"] = said.Undefined
	}
	if verdict.Allows() {
		made := describe(wish, a.now())
		said = judgement{Result: "allow", Reservation: &made}
		proof = map[string]any{"result": said.Result, "limits": action.Names(), "reservation": wish.ID}
	}
	written, err := a.proofs.Write(ctx, evidence.Entry{Type: "k16.limit", Key: string(wish.ID), Fields: proof})
	if err != nil {
		return nil, err
	}
	said.Evidence = written
	return server.JSON(http.StatusOK, said), nil
}
