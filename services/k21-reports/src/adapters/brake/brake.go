// Package brake orders halts at K14 (K21 LLD 2, K14 LLD 3.2). K21 orders by rule, on its own account.
package brake

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// timeout bounds one order; K14 answers when the majority of its nodes has it.
const timeout = 3 * time.Second

// decided are the classes of answers that say no. After any other error nobody knows whether K14 has the
// order, or K14 cannot take one now.
var decided = []problem.Class{problem.Invalid, problem.Forbidden, problem.Conflict}

// K14 orders halts. It implements desk.Brake.
type K14 struct{ orders *client.Client }

// New returns the brake of an installation.
func New(kernel *trust.Kernel, settings *config.Reader) *K14 {
	provider := halt.Provider(settings.Address("K14_ADDRESS"))
	provider.Timeout = timeout
	return &K14{orders: kernel.Client(provider)}
}

// Halt implements desk.Brake.
func (k *K14) Halt(ctx context.Context, order desk.Order) (desk.Ordered, error) {
	var made struct {
		ID    wire.ID `json:"id"`
		State string  `json:"state"`
	}
	_, err := k.orders.Call(ctx, "orderHalt", client.Input{
		Header: http.Header{"Idempotency-Key": {string(order.Key)}},
		Body: map[string]any{
			"scope": order.Scope, "target": order.Target, "effect": halt.Stop, "reason": map[string]string{
				"code": "incident", "text": "Rule " + order.Rule + ", incident " + string(order.Incident),
			},
		},
	}, &made)
	if err != nil {
		return desk.Ordered{}, explain(err)
	}
	return desk.Ordered{Halt: made.ID, Over: made.State != string(halt.Active)}, nil
}

// explain says whether K14 has refused an order or has not answered it.
func explain(err error) error {
	own, known := problem.As(err)
	if !known {
		return err
	}
	received, answered := client.Received(err)
	if !answered {
		return &desk.NotTaken{Code: own.Code, Cause: err}
	}
	final := slices.ContainsFunc(decided, func(class problem.Class) bool {
		return strings.Contains(received.Code, "."+string(class)+".")
	})
	return &desk.NotTaken{Code: received.Code, Final: final, Cause: err}
}
