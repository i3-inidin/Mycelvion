// What a unit reports about its events.

package events

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

// The ends an event can have at a unit that follows it.
const (
	done     = "done"
	failed   = "failed"
	refused  = "refused"
	repeated = "repeated"
)

// measured counts events by their subject and by what became of them.
type measured struct {
	published telemetry.Counter
	handled   telemetry.Counter
	// delay is the time from an event until the unit has handled it.
	delay telemetry.Timer
}

// measure prepares the measurements of a unit.
func measure(reporter *telemetry.Reporter) measured {
	return measured{
		published: reporter.Counter("events.published", "{event}", telemetry.Subject, telemetry.Outcome),
		handled:   reporter.Counter("events.handled", "{event}", telemetry.Subject, telemetry.Outcome),
		delay:     reporter.Timer("events.delay", telemetry.Subject),
	}
}

// outcome names what became of an event.
func outcome(err error) string {
	if err != nil {
		return failed
	}
	return done
}

// took reports an event that the unit has handled now.
func (m measured) took(subject string, event Event) {
	m.handled.Add(1, subject, done)
	// The clock of the other unit can be ahead.
	m.delay.Record(max(0, time.Since(event.Time.Time)), subject)
}
