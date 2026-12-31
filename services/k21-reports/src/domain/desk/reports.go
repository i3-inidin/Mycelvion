// What people report about an agent, a tool or a component of the platform (K21 LLD 1).

package desk

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// Report is what a person says about the behaviour of an agent, a tool or a component of the platform.
type Report struct {
	// Part is "component" for the last one, which is no part that K14 could halt.
	Part        signals.Part `json:"subject_kind"`
	Name        string       `json:"subject"`
	Run         wire.ID      `json:"run"`
	Description string       `json:"description"`
}

// signal returns the report as a signal.
func (r Report) signal(by wire.Pseudonym, now time.Time) signals.Signal {
	made := signals.Signal{
		ID: wire.NewID(), Source: signals.Own, Kind: signals.Reported, Time: wire.At(now), Run: r.Run,
		Description: r.Description, Reporter: by, Evidence: []wire.EvidenceRef{},
	}
	switch r.Part {
	case signals.Agent:
		made.Agent = wire.Pseudonym(r.Name)
	case signals.Tool:
		made.Tool = r.Name
	default:
		made.Reference = r.Name
	}
	return made
}

// Filed is a signal that can be taken inside of a change, because it is known who answers for its incident.
type Filed struct {
	signal signals.Signal
	known  answers
}

// File prepares the report of a person: K02 or K04 is asked before the change begins who answers for the
// agent or the tool. If there is no such thing, nobody does; the person does not hear of that. Nobody but
// operations answers for a component.
func (i *Intake) File(ctx context.Context, by wire.Pseudonym, report Report) Filed {
	return i.file(ctx, report.signal(by, time.Now()).Readable())
}

// file asks who answers for what a signal is about.
func (i *Intake) file(ctx context.Context, signal signals.Signal) Filed {
	part, name := signal.Kind.About(signal.Subject)
	missing := about{part, name}
	return Filed{signal: signal, known: answers{missing: i.ask(ctx, missing)}}
}

// Report takes a report inside of the change of its reporter and returns its ID.
func (i *Intake) Report(ctx context.Context, book Book, filed Filed) (wire.ID, error) {
	incident, err := i.take(ctx, book, filed.signal, filed.known)
	if err != nil {
		return "", err
	}
	_, err = book.Prove(ctx, *incident, incidents.Change{What: incidents.WasReported})
	return filed.signal.ID, err
}

// ask asks who answers for something. When nobody can say it, the incident opens all the same and says
// so; Duties asks again.
func (i *Intake) ask(ctx context.Context, missing about) incidents.Answerable {
	found, err := i.directory.WhoAnswers(ctx, missing.part, missing.name)
	if err != nil {
		return incidents.Answerable{Unknown: true}
	}
	return found
}
