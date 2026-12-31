// What a connector reports about its synchronisation, and the state of the source that follows from it.

package knowledge

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// State is the state of a source.
type State string

// The states of a source.
const (
	// Configured: the connector has not reported yet.
	Configured State = "configured"
	// Syncing: the first full sync is not complete.
	Syncing State = "syncing"
	Ready   State = "ready"
	// Degraded: the connector has been silent for longer than rights may age.
	Degraded State = "degraded"
	Stopped  State = "stopped"
)

// Sync is what K09 keeps for a connector. The JSON names are those of k09.ingest.v1.
type Sync struct {
	DeltaToken   string         `json:"delta_token,omitzero"`
	LastFullSync wire.Timestamp `json:"last_full_sync,omitzero"`
	// CompleteUntil says until when K09 has every change of the source, sharing included.
	CompleteUntil wire.Timestamp `json:"complete_until,omitzero"`
	// LeftOut is how many items the connector could not deliver since it began the last full sync.
	LeftOut int `json:"left_out,omitzero"`
	// OpenContainers are the containers with access for guests or anonymous links.
	OpenContainers []string       `json:"open_containers,omitzero"`
	Subscriptions  []Subscription `json:"subscriptions,omitzero"`
	// Reported is when the connector reported this.
	Reported time.Time `json:"-"`
}

// Subscription is a subscription of change notifications at the source.
type Subscription struct {
	ID      string         `json:"id,omitzero"`
	Expires wire.Timestamp `json:"expires,omitzero"`
}

// StateAt returns the state of a source at a time. The limit is the age rights of the source may have.
func (s *Source) StateAt(now time.Time, sync Sync, limit time.Duration) State {
	switch {
	case s.Stopped:
		return Stopped
	case sync.Reported.IsZero():
		return Configured
	case now.Sub(sync.Reported) > limit:
		return Degraded
	case sync.LastFullSync.IsZero():
		return Syncing
	}
	return Ready
}

// Confirmed returns when the source last confirmed the rights of an item: when they were read, or later
// when the connector reported that K09 has every change (K09 LLD 3.2).
func (s Sync) Confirmed(read time.Time) time.Time {
	if s.CompleteUntil.After(read) {
		return s.CompleteUntil.Time
	}
	return read
}
