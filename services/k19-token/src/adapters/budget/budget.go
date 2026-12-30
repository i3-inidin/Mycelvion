// Package budget asks K16 for the reservation behind a decision (K19 LLD 3.1, step 4; contract
// k16.budget.v1).
package budget

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/issuing"
)

const (
	// timeout bounds one question. Without an answer there is no token.
	timeout = 2 * time.Second
	// open is the state of a reservation that can still be used.
	open = "open"
)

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

// Reservations implements issuing.Reservations.
type Reservations struct{ calls *client.Client }

// New returns the reservations of K16. The client is one for Provider.
func New(calls *client.Client) *Reservations { return &Reservations{calls} }

// Held implements issuing.Reservations. K16 knows from the token whose reservations it may talk about, and
// refuses that of somebody else like one that does not exist.
func (r *Reservations) Held(ctx context.Context, id wire.ID) (time.Time, error) {
	var found struct {
		State   string         `json:"state"`
		Expires wire.Timestamp `json:"expires"`
	}
	path := map[string]string{"reservation": string(id)}
	_, err := r.calls.Call(ctx, "getReservation", client.Input{Path: path}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("forbidden.reservation") {
		return time.Time{}, fmt.Errorf("%w: %w", issuing.ErrReservation, err)
	}
	if err != nil {
		return time.Time{}, err
	}
	if found.State != open {
		return time.Time{}, fmt.Errorf("%w: it is %s", issuing.ErrReservation, found.State)
	}
	return found.Expires.Time, nil
}
