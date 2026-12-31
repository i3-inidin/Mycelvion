// Package budget asks K16 whether an action still fits the limits of its area, and gives back what it holds
// for one that does not take place (K11 LLD 3.1; contract k16.budget.v1).
package budget

import (
	"context"
	_ "embed"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// timeout bounds one question. Without an answer nothing is allowed.
const timeout = 2 * time.Second

var (
	//go:embed generated/k16.budget.v1.json
	contractText []byte

	// Contract is the interface of K16.
	Contract = contract.MustLoad(contractText)
)

// Provider describes K16 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k16", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Limits are those of K16. It implements declaration.Limits.
type Limits struct {
	calls     *client.Client
	catalogue *problem.Catalogue
	log       *slog.Logger
}

// New returns the limits of K16. The client is one for Provider.
func New(calls *client.Client, catalogue *problem.Catalogue, log *slog.Logger) *Limits {
	return &Limits{calls: calls, catalogue: catalogue, log: log}
}

// keys are the values by which a limit can count, besides the person and the agent: K16 knows these from the
// token.
type keys struct {
	Recipients []string `json:"recipient,omitempty"`
	Domains    []string `json:"recipient_domain,omitempty"`
	Target     string   `json:"target"`
	Tool       string   `json:"tool"`
}

// Reserve implements declaration.Limits. When its answer gets lost, the room is taken until K16 ends the
// reservation by itself.
func (l *Limits) Reserve(ctx context.Context, needs declaration.Needs) (declaration.Room, error) {
	var answer struct {
		Result      string `json:"result"`
		Reservation struct {
			ID wire.ID `json:"id"`
		} `json:"reservation"`
		Limits []string `json:"limits"`
	}
	_, err := l.calls.Call(ctx, "checkLimits", client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body: struct {
			Quantities map[string]int64 `json:"quantities"`
			Keys       keys             `json:"keys"`
		}{needs.Quantities, keys{needs.Recipients, domains(needs.Recipients), needs.Target, needs.Tool}},
	}, &answer)
	switch {
	case err != nil:
		return declaration.Room{}, err
	case answer.Result != "allow":
		return declaration.Room{Short: answer.Limits}, nil
	case answer.Reservation.ID == "":
		return declaration.Room{}, l.catalogue.New("internal.bad_response",
			problem.WithCause(errors.New("k16 allows an action without a reservation")))
	}
	return declaration.Room{Reservation: answer.Reservation.ID}, nil
}

// domains returns the domains of addresses, each of them once.
func domains(addresses []string) []string {
	var found []string
	for _, address := range addresses {
		if at := strings.LastIndex(address, "@"); at >= 0 {
			found = append(found, address[at+1:])
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// Release implements declaration.Limits. K11 does it on its own account, because the token of the agent may
// be over by then.
func (l *Limits) Release(ctx context.Context, reservation wire.ID) {
	own, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	path := map[string]string{"reservation": string(reservation)}
	if _, err := l.calls.Call(own, "release", client.Input{Path: path}, nil); err != nil {
		call, _ := callctx.From(ctx)
		l.log.WarnContext(ctx, "a reservation stays until K16 ends it", "run", call.Run, "error", err)
	}
}
