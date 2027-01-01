// What K14 does without people: halts because a component of the trust kernel gives no sign of life,
// and the return of a halt from its observation because of an anomaly (K14 LLD 3.4 and 3.5).

package halts

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Signal says that the sign of life of a component is missing, or that it is back.
type Signal struct {
	// ID names the halt if the signal makes a new one.
	ID      wire.ID `json:"id"`
	Reason  Code    `json:"reason"`
	Effect  Effect  `json:"effect"`
	Missing bool    `json:"missing"`
	// Minutes is the length of the observation once the signal is back.
	Minutes int    `json:"minutes"`
	Origin  Origin `json:"origin"`
}

// Anomaly is a finding of K15 about one agent, tool, action type or component.
type Anomaly struct {
	// Found is the time of the finding.
	Found   wire.Timestamp `json:"found"`
	Scope   Scope          `json:"scope"`
	Subject string         `json:"subject"`
	Origin  Origin         `json:"origin"`
}

// signal halts the installation, or lets its halt end after an observation.
func (b *Book) signal(at wire.Timestamp, signal Signal) {
	cause, record := itself(signal.Origin), b.systemHalt(signal.Reason)
	switch {
	case signal.Missing && record == nil:
		halt := Halt{ID: signal.ID, Scope: System, Effect: signal.Effect, Reason: Reason{Code: signal.Reason}}
		record = b.add(at, halt, cause)
		b.activate(at, record, cause, nil)
	case signal.Missing && record.State == Observation:
		b.activate(at, record, cause, &Return{Cause: BySignal})
	case !signal.Missing && record != nil && record.State == Active:
		b.observe(at, record, signal.Minutes, ReleaseChange{Automatic: true}, cause)
		return
	default:
		return
	}
	b.disturb(at, signal.Origin, Return{Cause: ByHalt, Halt: record.ID}, func(other *Record) bool {
		return other.Scope == Installation
	})
}

// systemHalt returns the halt in force for a reason, or nil.
func (b *Book) systemHalt(reason Code) *Record {
	for _, record := range b.Records {
		if record.Scope == System && record.Reason.Code == reason && record.InForce() {
			return record
		}
	}
	return nil
}

// anomaly brings halts back whose observation it disturbs. A finding from before the observation says
// nothing about the release.
func (b *Book) anomaly(at wire.Timestamp, anomaly Anomaly) {
	why := Return{Cause: ByAnomaly, Dimension: anomaly.Scope, Subject: anomaly.Subject}
	b.disturb(at, anomaly.Origin, why, func(record *Record) bool {
		observed := time.Duration(record.Release.ObservationMinutes) * time.Minute
		if anomaly.Found.Before(record.ObservationUntil.Add(-observed)) {
			return false
		}
		return record.Scope == Installation ||
			(record.Scope == anomaly.Scope && record.Target == anomaly.Subject)
	})
}
