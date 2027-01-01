// Destruction of rings (K18 LLD 4.8): what a ring has wrapped can never be opened again.

package keys

import (
	"context"
	"slices"
	"strconv"
	"strings"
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

// How far a destruction is. K18 goes on with it by itself; a repeat shows how far it is by then.
const (
	// Requested means that nobody can use the ring any more.
	Requested = "requested"
	// Executed means that the key store has destroyed it, and Complete that no backup has it either. Whether the
	// evidence chain has that, too, only the certificate says.
	Executed = "executed"
	Complete = "complete"
	// Failed means that the key store cannot destroy it.
	Failed = "failed"
)

// Certificate is the proof of K18 for a destruction.
type Certificate struct {
	ID    wire.ID `json:"id"`
	State string  `json:"state"`
	// Versions are those of the key of the ring that it is about. K18 can only name those that it knows.
	Versions []int64 `json:"versions"`
	// Executed is when the key store had destroyed the ring, and BackupFreeFrom from when on no backup has
	// it either. Both are zero before.
	Executed       wire.Timestamp `json:"executed"`
	BackupFreeFrom wire.Timestamp `json:"backup_free_from"`
	// Evidence is where the evidence chain has the destruction. It can come later than Executed. Until then a restore
	// of K18 can bring the ring back without anybody noticing, so only a certificate with it proves that data ends.
	Evidence wire.EvidenceRef `json:"evidence"`
	// Until is the last version of the ring for which the end of its data holds, also when K18 does not know
	// the ring or this version: a restore can have lost them.
	Until int64 `json:"until"`
	// Text is the certificate as K18 has sent it, for those who verify its signature later.
	Text string `json:"-"`
}

// Names reports whether the certificate is about the version of a key with which something is sealed. After a
// restore, K18 can have lost it. When data ends, the certificate is also about such a version, up to Until.
func (c Certificate) Names(key wire.KeyRef) bool {
	_, version, _ := strings.Cut(string(key), "@")
	number, err := strconv.ParseInt(version, 10, 64)
	return err == nil && (number <= c.Until || slices.Contains(c.Versions, number))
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
	output, err := s.calls.Call(ctx, "destroy", client.Input{Body: body}, &made)
	if err != nil {
		return Certificate{}, err
	}
	made.Text = string(output.Body)
	return made, nil
}
