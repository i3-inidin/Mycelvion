// What people do with an incident.

package incidents

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Handling is what a person wants to do with an incident: acknowledge or close it.
type Handling struct {
	State      State      `json:"state"`
	Resolution Resolution `json:"resolution"`
	Note       string     `json:"note"`
}

// Handle returns the incident after a person has handled it. It is false when the state of the incident
// does not allow it: only an open one can be acknowledged, and a closed one stays closed. Consequences go
// on: people release a halt at K14, and a revalidation ends at K04.
func (i Incident) Handle(wanted Handling, now time.Time) (Incident, Change, bool) {
	change := Change{What: WasAcknowledged}
	switch {
	case wanted.State == Acknowledged && i.State == Open:
		i.Acknowledged = wire.At(now)
	case wanted.State == Closed && i.State != Closed:
		i.Closed, i.Resolution = wire.At(now), wanted.Resolution
		change.What = WasClosed
	default:
		return i, Change{}, false
	}
	i.State, i.Note = wanted.State, wanted.Note
	return i, change, true
}
