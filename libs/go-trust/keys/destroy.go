// Destruction of rings (K18 LLD 4.8): what a ring has wrapped can never be opened again.

package keys

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Destruction says why a ring is destroyed.
type Destruction struct {
	// Reason is one of the contract, e.g. data_subject_erasure or retention_end.
	Reason string
	// Request is the process behind it, e.g. an erasure request of K17. A repeat for the same process
	// gives the same certificate.
	Request wire.ID
	// Checked is when K17 said that no legal hold covers the person (K17 LLD 3.1). K18 asks again.
	Checked time.Time
}

// Certificate is the proof of K18 for a destruction.
type Certificate struct {
	ID    wire.ID `json:"id"`
	State string  `json:"state"`
}

// DestroyRing destroys a ring. K18 refuses with a conflict as long as a legal hold covers its person.
func (s *Service) DestroyRing(ctx context.Context, ring Ring, order Destruction) (Certificate, error) {
	body := struct {
		Ring    string         `json:"ring"`
		Reason  string         `json:"reason"`
		Request wire.ID        `json:"request"`
		Checked wire.Timestamp `json:"hold_checked,omitzero"`
	}{Ring: ring.ID(), Reason: order.Reason, Request: order.Request}
	if !order.Checked.IsZero() {
		body.Checked = wire.At(order.Checked)
	}
	ctx, cancel := account(ctx, ring.Purpose)
	defer cancel()
	var made Certificate
	if _, err := s.calls.Call(ctx, "destroy", client.Input{Body: body}, &made); err != nil {
		return Certificate{}, err
	}
	return made, nil
}
