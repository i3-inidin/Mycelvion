// Package rings has K18 destroy the keys of a person for an erasure (K18 LLD 4.8).
package rings

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// Rings gives K18 the orders of data requests.
type Rings struct{ keys *keys.Service }

// New returns the rings behind the key service.
func New(service *keys.Service) *Rings { return &Rings{service} }

// Destroy has a ring of a person destroyed and writes down in the order what K18 has said. That there is
// no such ring, or that a legal hold keeps it, is an answer too. Checked is when K17 has looked for legal
// holds; K18 asks it again.
func (r *Rings) Destroy(ctx context.Context, person wire.Pseudonym, order *requests.Key, checked time.Time) error {
	ring := keys.Ring{Purpose: order.Purpose, Holder: person, Year: order.Year, Retention: order.Class}
	made, err := r.keys.DestroyRing(ctx, ring, keys.Destruction{
		Reason: "data_subject_erasure", Request: order.Process, Checked: checked,
	})
	if err == nil {
		order.Answer(requests.KeyState(made.State), requests.Certificate{
			ID: made.ID, Executed: made.Executed, BackupFreeFrom: made.BackupFreeFrom,
			Evidence: made.Evidence, Text: made.Text,
		}, checked)
		return nil
	}
	received, answered := client.Received(err)
	switch {
	case answered && received.HasReason("invalid.not_found"):
		order.Answer(requests.KeyMissing, requests.Certificate{}, checked)
	case answered && received.HasReason("conflict.legal_hold"):
		order.Answer(requests.KeyHeld, requests.Certificate{}, checked)
	default:
		return err
	}
	return nil
}
